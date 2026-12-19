package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/lancewilhelm/ddby/internal/mcpserver"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/lancewilhelm/ddby"
	"github.com/lancewilhelm/ddby/internal/config"
	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/httpapi"
	"github.com/lancewilhelm/ddby/internal/integrations"
	"github.com/lancewilhelm/ddby/internal/ledger"
	"github.com/lancewilhelm/ddby/internal/simplefin"
	"github.com/lancewilhelm/ddby/internal/tastytrade"
	"golang.org/x/term"
)

// version can be overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	cfg := config.Load()

	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mcp", "backup":
			if err := runLocal(cfg); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			return
		case "claim":
			if err := runClaim(cfg); err != nil {
				fmt.Fprintln(os.Stderr, err.Error())
				os.Exit(1)
			}
			return
		case "version", "--version", "-version":
			fmt.Println(version)
			return
		case "serve":
			// Fall through to starting the server.
		case "-h", "--help", "help":
			printUsage()
			return
		default:
			fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", os.Args[1])
			printUsage()
			os.Exit(2)
		}
	}

	if err := runServer(cfg); err != nil {
		slog.Error("server error", "error", err)
		os.Exit(1)
	}
}

func printUsage() {
	fmt.Println(`Usage: ddby [command]

Commands:
  serve     Start the DDBY web server (default)
  claim     Claim a SimpleFIN setup token and save the access URL
  backup    Write a verified SQLite backup
  mcp       Run read-only MCP over stdio
  version   Print the DDBY version`)
}

func runClaim(cfg config.Config) error {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	token := strings.TrimSpace(os.Getenv("SIMPLEFIN_SETUP_TOKEN"))
	if token == "" {
		var err error
		token, err = promptForToken()
		if err != nil {
			return err
		}
	}

	if err := simplefin.ClaimToken(ctx, simplefin.NewHTTPClient(), token, cfg.SimpleFINAccessFile); err != nil {
		return err
	}
	fmt.Printf("SimpleFIN access saved to %s. You can now start DDBY.\n", cfg.SimpleFINAccessFile)
	return nil
}

func promptForToken() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) || !term.IsTerminal(int(os.Stdout.Fd())) {
		return "", errors.New("Run this command in a terminal, or set SIMPLEFIN_SETUP_TOKEN in the environment.")
	}
	fmt.Print("Paste your SimpleFIN setup token (input is hidden), then press Enter: ")
	raw, err := term.ReadPassword(fd)
	fmt.Println()
	if err != nil {
		return "", errors.New("Setup cancelled.")
	}
	return string(raw), nil
}

func runServer(cfg config.Config) error {
	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	sqlDB, resolvedPath, err := db.Open(ctx, cfg.DatabasePath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		if closeErr := sqlDB.Close(); closeErr != nil {
			logger.Warn("failed to close database", "error", closeErr)
		}
	}()

	if err := ledger.InitializeNetWorthHistory(ctx, sqlDB); err != nil {
		return fmt.Errorf("initialize net worth history: %w", err)
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err = ledger.MatchTransfers(ctx, tx); err != nil {
		tx.Rollback()
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	webFS, err := fs.Sub(ddby.WebFS, "dist")
	if err != nil {
		return fmt.Errorf("open embedded web assets: %w", err)
	}

	mcpToken := strings.TrimSpace(os.Getenv("MCP_TOKEN"))
	if mcpToken != "" && len(mcpToken) < 32 {
		return errors.New("MCP_TOKEN needs at least 32 characters")
	}
	var interval time.Duration
	if raw := os.Getenv("SYNC_INTERVAL"); raw != "" {
		interval, err = time.ParseDuration(raw)
		if err != nil || interval < time.Hour {
			return errors.New("SYNC_INTERVAL must be at least 1h")
		}
	}
	if _, err := sqlDB.ExecContext(ctx, "UPDATE sync_runs SET status='interrupted',finished=? WHERE status='running'", time.Now().Unix()); err != nil {
		return err
	}
	handler := httpapi.New(httpapi.Options{
		AIFile:    filepath.Join(filepath.Dir(cfg.SimpleFINAccessFile), "ai-settings.json"),
		TastyFile: filepath.Join(filepath.Dir(cfg.SimpleFINAccessFile), "tastytrade-access"),
		Tasty:     tastytrade.Client{Secret: strings.TrimSpace(os.Getenv("TASTYTRADE_CLIENT_SECRET")), RefreshToken: strings.TrimSpace(os.Getenv("TASTYTRADE_REFRESH_TOKEN"))},
		AI:        integrations.AIConfig(), Interval: interval,
		MCP:        mcpserver.HTTP(mcpserver.New(sqlDB, version)),
		MCPFile:    filepath.Join(filepath.Dir(cfg.SimpleFINAccessFile), "mcp-token"),
		MCPToken:   mcpToken,
		DB:         sqlDB,
		WebFS:      webFS,
		AccessFile: cfg.SimpleFINAccessFile,
		AccessURL: func() (string, error) {
			return simplefin.AccessURL(cfg.SimpleFINAccessURL, cfg.SimpleFINAccessFile)
		},
		HTTPClient:     simplefin.NewHTTPClient(),
		TrustedOrigins: cfg.TrustedOrigins,
		Logger:         logger,
	})
	defer handler.Close()

	if frequency := os.Getenv("DDBY_BRIEFING"); frequency != "" {
		channels := integrations.Channels()
		if (frequency != "weekly" && frequency != "monthly") || len(channels) == 0 {
			return errors.New("configure weekly or monthly DDBY_BRIEFING and a destination")
		}
		go integrations.Notify(ctx, sqlDB, channels, frequency == "monthly")
	}
	if interval > 0 {
		go handler.Schedule(ctx, interval)
	}
	if dir := os.Getenv("DAILY_BACKUP_DIR"); dir != "" {
		go func() {
			ticker := time.NewTicker(time.Hour)
			defer ticker.Stop()
			for {
				if err := db.Daily(ctx, sqlDB, dir, time.Now()); err != nil {
					logger.Error("daily backup failed", "error", err)
				}
				select {
				case <-ctx.Done():
					return
				case <-ticker.C:
				}
			}
		}()
	}
	srv := &http.Server{
		Addr:              cfg.ListenAddr(),
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		logger.Info("DDBY server listening",
			"version", version,
			"addr", cfg.ListenAddr(),
			"url", fmt.Sprintf("http://%s", cfg.ListenAddr()),
			"db", resolvedPath,
		)
		if serveErr := srv.ListenAndServe(); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			errCh <- serveErr
		}
		close(errCh)
	}()

	select {
	case serveErr := <-errCh:
		stop()
		return serveErr
	case <-ctx.Done():
		logger.Info("shutting down DDBY server")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}

func runLocal(cfg config.Config) error {
	ctx := context.Background()
	d, err := db.ReadOnly(ctx, cfg.DatabasePath)
	if err != nil {
		return err
	}
	defer d.Close()
	if os.Args[1] == "mcp" {
		return mcpserver.New(d, version).Run(ctx, &mcp.StdioTransport{})
	}
	path := filepath.Join(filepath.Dir(cfg.DatabasePath), "backups", "manual-"+time.Now().UTC().Format("20060102T150405Z")+".sqlite")
	if len(os.Args) > 2 {
		path = os.Args[2]
	}
	if err := db.Backup(ctx, d, path); err != nil {
		return err
	}
	fmt.Println(path)
	return nil
}
