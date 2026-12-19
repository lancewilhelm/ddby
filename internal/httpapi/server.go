package httpapi

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"

	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/lancewilhelm/ddby/internal/integrations"
	"github.com/lancewilhelm/ddby/internal/ledger"
	"github.com/lancewilhelm/ddby/internal/simplefin"
	"github.com/lancewilhelm/ddby/internal/tastytrade"
)

const maxJSONBodyBytes = 4096

// Options configures the DDBY HTTP handler.
type Options struct {
	AIFile         string
	TastyFile      string
	Tasty          tastytrade.Client
	AI             integrations.AI
	Interval       time.Duration
	MCP            http.Handler
	MCPFile        string
	MCPToken       string
	DB             *sql.DB
	WebFS          fs.FS
	AccessFile     string
	AccessURL      func() (string, error)
	HTTPClient     simplefin.HTTPDoer
	TrustedOrigins []string
	Logger         *slog.Logger
}

// Server serves the DDBY API and embedded Vue SPA.
type Server struct {
	aiMu           sync.Mutex
	planLocks      [256]sync.Mutex
	aiFile         string
	tastyFile      string
	tasty          tastytrade.Client
	ai             integrations.AI
	interval       time.Duration
	mcp            http.Handler
	mcpFile        string
	mcpToken       string
	db             *sql.DB
	webFS          fs.FS
	accessFile     string
	accessURL      func() (string, error)
	httpClient     simplefin.HTTPDoer
	trustedOrigins map[string]struct{}
	logger         *slog.Logger
	syncing        atomic.Bool
	jobCtx         context.Context
	jobCancel      context.CancelFunc
	suggestMu      sync.Mutex
	suggestSeq     int64
	suggestJob     *suggestJob
	handler        http.Handler
}

// New constructs a configured HTTP handler for DDBY.
func New(opts Options) *Server {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = simplefin.NewHTTPClient()
	}
	accessFn := opts.AccessURL
	if accessFn == nil {
		accessFn = func() (string, error) { return "", nil }
	}
	trusted := make(map[string]struct{}, len(opts.TrustedOrigins))
	for _, origin := range opts.TrustedOrigins {
		if norm := normalizeOrigin(origin); norm != "" {
			trusted[norm] = struct{}{}
		}
	}

	jobCtx, jobCancel := context.WithCancel(context.Background())
	s := &Server{aiFile: opts.AIFile, tastyFile: opts.TastyFile, tasty: opts.Tasty, ai: opts.AI, interval: opts.Interval,
		mcp:            opts.MCP,
		mcpFile:        opts.MCPFile,
		mcpToken:       opts.MCPToken,
		db:             opts.DB,
		webFS:          opts.WebFS,
		accessFile:     opts.AccessFile,
		accessURL:      accessFn,
		httpClient:     httpClient,
		trustedOrigins: trusted,
		logger:         logger,
		jobCtx:         jobCtx,
		jobCancel:      jobCancel,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/settings/chatgpt/{action}", s.wrapAPI(s.planAction))
	mux.HandleFunc("GET /api/settings", s.wrapAPI(s.settings))
	mux.HandleFunc("PUT /api/settings/ai", s.wrapAPI(s.saveModel))
	mux.HandleFunc("DELETE /api/settings/ai", s.wrapAPI(s.saveModel))
	s.tastyRoutes(mux)
	s.reports(mux)
	s.planning(mux)
	s.cardRoutes(mux)
	s.subscriptionRoutes(mux)
	mux.HandleFunc("/mcp", s.wrapAPI(s.serveMCP))
	mux.HandleFunc("POST /api/settings/agents", s.wrapAPI(s.saveAgentAccess))
	mux.HandleFunc("DELETE /api/settings/agents", s.wrapAPI(s.saveAgentAccess))
	mux.HandleFunc("GET /api/activity", s.wrapAPI(s.activity))
	mux.HandleFunc("GET /api/health", s.wrapAPI(s.handleHealth))
	mux.HandleFunc("GET /api/overview", s.wrapAPI(s.handleOverview))
	mux.HandleFunc("GET /api/net-worth-history", s.wrapAPI(s.handleNetWorthHistory))
	mux.HandleFunc("POST /api/manual-accounts", s.wrapAPI(s.handleCreateManualAccount))
	mux.HandleFunc("PUT /api/manual-accounts", s.wrapAPI(s.handleUpdateManualAccount))
	mux.HandleFunc("DELETE /api/manual-accounts", s.wrapAPI(s.handleDeleteManualAccount))
	mux.HandleFunc("PUT /api/account-settings", s.wrapAPI(s.handleAccountSettings))
	mux.HandleFunc("GET /api/transactions", s.wrapAPI(s.handleTransactions))
	mux.HandleFunc("POST /api/simplefin/setup", s.wrapAPI(s.handleSetup))
	mux.HandleFunc("POST /api/sync", s.wrapAPI(s.handleImport("sync")))
	mux.HandleFunc("POST /api/history", s.wrapAPI(s.handleImport("history")))
	mux.Handle("/", NewSPAHandler(opts.WebFS))

	s.handler = mux
	return s
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.handler.ServeHTTP(w, r)
}

// Close cancels background server jobs and waits for them to stop.
func (s *Server) Close() {
	s.jobCancel()
	s.suggestMu.Lock()
	job := s.suggestJob
	s.suggestMu.Unlock()
	if job != nil && job.doneCh != nil {
		<-job.doneCh
	}
}

func (s *Server) wrapAPI(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")

		// Trust the LAN (any host), but block cross-origin browser requests from external sites.
		if !s.isAllowedOrigin(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "Cross-origin requests are not allowed."})
			return
		}
		next(w, r)
	}
}

func (s *Server) isAllowedOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			return false
		}
		if _, ok := s.trustedOrigins[normalizeOrigin(origin)]; ok {
			return true
		}
		if hostsMatch(parsed.Host, r.Host, parsed.Scheme) {
			return true
		}
		if fwdHost := firstCSV(r.Header.Get("X-Forwarded-Host")); fwdHost != "" {
			if hostsMatch(parsed.Host, fwdHost, parsed.Scheme) {
				return true
			}
		}
		return false
	}

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		if strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
			return false
		}
	}
	return true
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	accounts, err := ledger.ListAccounts(ctx, s.db)
	if err != nil {
		s.writeInternalError(w, "list accounts", err)
		return
	}
	imports, err := ledger.ListImports(ctx, s.db)
	if err != nil {
		s.writeInternalError(w, "list imports", err)
		return
	}
	count, err := ledger.CountTransactions(ctx, s.db)
	if err != nil {
		s.writeInternalError(w, "count transactions", err)
		return
	}
	var snapshot int64
	if err := s.db.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM net_worth_snapshots").Scan(&snapshot); err != nil {
		s.writeInternalError(w, "get latest snapshot", err)
		return
	}
	var next *simplefin.HistoryRange
	if len(imports) > 0 {
		window := simplefin.NextHistory(imports[len(imports)-1].Start, time.Now().Unix())
		next = &window
	}
	accessVal, err := s.accessURL()
	if err != nil {
		s.writeInternalError(w, "read simplefin access", err)
		return
	}
	broker, brokerErr := s.tasty.WithFile(s.tastyFile)
	writeJSON(w, http.StatusOK, map[string]any{
		"tastytradeConfigError": brokerErr != nil,
		"revision":              snapshot,
		"tastytrade":            brokerErr == nil && broker.Configured(),
		"configured":            accessVal != "",
		"accounts":              accounts,
		"imports":               imports,
		"nextHistory":           next,
		"transactionCount":      count,
		"netWorth":              ledger.CalculateNetWorth(accounts),
	})
}

func (s *Server) handleNetWorthHistory(w http.ResponseWriter, r *http.Request) {
	snapshots, err := ledger.ListNetWorthHistory(r.Context(), s.db)
	if err != nil {
		s.writeInternalError(w, "list net worth history", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": snapshots})
}

func (s *Server) handleCreateManualAccount(w http.ResponseWriter, r *http.Request) {
	var input ledger.ManualAccountInput
	if !decodeJSONBody(w, r, &input) {
		return
	}
	key, err := ledger.CreateManualAccount(r.Context(), s.db, input, 0)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"key": key})
}

func (s *Server) handleUpdateManualAccount(w http.ResponseWriter, r *http.Request) {
	var input ledger.ManualAccountInput
	if !decodeJSONBody(w, r, &input) {
		return
	}
	if err := ledger.UpdateManualAccount(r.Context(), s.db, input, 0); err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleDeleteManualAccount(w http.ResponseWriter, r *http.Request) {
	var body struct {
		AccountKey string `json:"accountKey"`
	}
	if !decodeJSONBody(w, r, &body) {
		return
	}
	if err := ledger.DeleteManualAccount(r.Context(), s.db, body.AccountKey); err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAccountSettings(w http.ResponseWriter, r *http.Request) {
	var input ledger.AccountSettingsInput
	if !decodeJSONBody(w, r, &input) {
		return
	}
	isManual, err := ledger.IsManualAccount(r.Context(), s.db, input.AccountKey)
	if err != nil {
		s.writeInternalError(w, "check manual account", err)
		return
	}
	if isManual {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Edit manual accounts using the manual account form."})
		return
	}
	if err := ledger.SaveAccountSettings(r.Context(), s.db, input); err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleTransactions(w http.ResponseWriter, r *http.Request) {
	f, err := s.transactionFilter(r)
	if err != nil {
		s.writeInternalError(w, "list flagged transactions", err)
		return
	}
	rows, count, clampedOffset, err := ledger.ListTransactions(r.Context(), s.db, f)
	if err != nil {
		s.writeInternalError(w, "list transactions", err)
		return
	}
	names, err := ledger.CategoryNames(r.Context(), s.db)
	if err != nil {
		s.writeInternalError(w, "list category names", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"transactions": rows,
		"categories":   names,
		"count":        count,
		"offset":       clampedOffset,
	})
}

func (s *Server) handleImport(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var retry int64
		if action == "history" && r.URL.Query().Has("retry") {
			id, err := strconv.ParseInt(r.URL.Query().Get("retry"), 10, 64)
			if err != nil || id <= 0 {
				writeJSON(w, 400, map[string]string{"error": "Choose a partial import to retry."})
				return
			}
			retry = id
		}
		warnings, status, err := s.runImportRequest(r.Context(), action, retry)
		if err != nil {
			writeJSON(w, status, map[string]string{"error": err.Error()})
			return
		}
		if warnings == nil {
			warnings = make([]string, 0)
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "warnings": warnings})
	}
}

func (s *Server) writeDomainError(w http.ResponseWriter, err error) {
	var notFound *ledger.NotFoundError
	if errors.As(err, &notFound) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": notFound.Message})
		return
	}
	var validation *ledger.ValidationError
	if errors.As(err, &validation) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": validation.Message})
		return
	}
	s.writeInternalError(w, "request failed", err)
}

func (s *Server) writeInternalError(w http.ResponseWriter, msg string, err error) {
	s.logger.Error(msg, "error", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Internal server error."})
}

func decodeJSONBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	return decodeLimitedBody(w, r, dst, maxJSONBodyBytes)
}

func decodeLimitedBody(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return true
		}
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "Request body is too large."})
			return false
		}
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON request body."})
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, `{"error":"Internal server error."}`, http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func normalizeOrigin(raw string) string {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return strings.ToLower(u.Scheme) + "://" + canonicalHost(u.Host, u.Scheme)
}

func hostsMatch(originHost, reqHost, scheme string) bool {
	if reqHost == "" {
		return false
	}
	return strings.EqualFold(canonicalHost(originHost, scheme), canonicalHost(reqHost, scheme))
}

func canonicalHost(host, scheme string) string {
	u, err := url.Parse(scheme + "://" + host)
	if err != nil {
		return strings.ToLower(host)
	}
	hostname := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" || (strings.EqualFold(scheme, "http") && port == "80") || (strings.EqualFold(scheme, "https") && port == "443") {
		if strings.Contains(hostname, ":") {
			return "[" + hostname + "]"
		}
		return hostname
	}
	if strings.Contains(hostname, ":") {
		return "[" + hostname + "]:" + port
	}
	return hostname + ":" + port
}

func firstCSV(v string) string {
	if idx := strings.IndexByte(v, ','); idx >= 0 {
		v = v[:idx]
	}
	return strings.TrimSpace(v)
}
