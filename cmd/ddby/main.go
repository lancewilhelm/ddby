package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/lancewilhelm/ddby"
	"github.com/lancewilhelm/ddby/internal/config"
	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/httpapi"
	"github.com/lancewilhelm/ddby/internal/ledger"
	"github.com/lancewilhelm/ddby/internal/simplefin"
	"golang.org/x/term"
)

// version can be overridden at build time via -ldflags "-X main.version=...".
var version = "dev"

func main() {
	cfg := config.Load()

	if len(os.Args) > 1 {
		switch os.Args[1] {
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

	webFS, err := fs.Sub(ddby.WebFS, "dist")
	if err != nil {
		return fmt.Errorf("open embedded web assets: %w", err)
	}

	handler := httpapi.New(httpapi.Options{
		DB:    sqlDB,
		WebFS: webFS,
		AccessURL: func() (string, error) {
			return simplefin.AccessURL(cfg.SimpleFINAccessURL, cfg.SimpleFINAccessFile)
		},
		HTTPClient:     simplefin.NewHTTPClient(),
		TrustedOrigins: cfg.TrustedOrigins,
		Logger:         logger,
	})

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
