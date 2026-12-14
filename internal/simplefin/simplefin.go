package simplefin

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

const (
	daySeconds      int64 = 86400
	pendingLookback int64 = 14 * daySeconds
	maxChunkDays    int64 = 85
	overlapDays     int64 = 5
	fetchTimeout          = 5 * time.Minute
	claimTimeout          = 30 * time.Second
	maxRedirects          = 10
)

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

// HTTPDoer abstracts http.Client for testing.
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// NewHTTPClient returns an HTTP client that prefers IPv4 (with IPv6 fallback)
// and leaves redirect validation to the caller.
func NewHTTPClient() *http.Client {
	dialer := &net.Dialer{
		Timeout:   30 * time.Second,
		KeepAlive: 30 * time.Second,
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if network == "tcp" {
			// Prefer IPv4 when available; fall back to normal dual-stack dialing.
			conn, err := dialer.DialContext(ctx, "tcp4", addr)
			if err == nil {
				return conn, nil
			}
		}
		return dialer.DialContext(ctx, network, addr)
	}
	return &http.Client{
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// AccessURL resolves the SimpleFIN access URL from the environment or file.
// Returns an empty string without error when the file does not exist.
func AccessURL(envURL, accessFile string) (string, error) {
	if v := strings.TrimSpace(envURL); v != "" {
		return v, nil
	}
	if accessFile == "" {
		accessFile = ".local/simplefin-access"
	}
	data, err := os.ReadFile(accessFile)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return strings.TrimSpace(string(data)), nil
}

// ValidateAccessURL checks that raw is an HTTPS URL containing credentials
// without a query string or fragment.
func ValidateAccessURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, errors.New("The SimpleFIN access URL is invalid.")
	}
	if u.Scheme != "https" || u.User == nil {
		return nil, errors.New("The SimpleFIN access URL must be an HTTPS URL with credentials and no query or fragment.")
	}
	password, hasPassword := u.User.Password()
	if u.User.Username() == "" || !hasPassword || password == "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(raw, "?#") {
		return nil, errors.New("The SimpleFIN access URL must be an HTTPS URL with credentials and no query or fragment.")
	}
	return u, nil
}

// MonthBefore returns the Unix timestamp one calendar month before seconds in UTC,
// clamping the day of month to the last day of the target month.
func MonthBefore(seconds int64) int64 {
	t := time.Unix(seconds, 0).UTC()
	day := t.Day()
	firstOfPrev := time.Date(t.Year(), t.Month()-1, 1, t.Hour(), t.Minute(), t.Second(), 0, time.UTC)
	lastDay := time.Date(firstOfPrev.Year(), firstOfPrev.Month()+1, 0, 0, 0, 0, 0, time.UTC).Day()
	if day > lastDay {
		day = lastDay
	}
	return time.Date(firstOfPrev.Year(), firstOfPrev.Month(), day, t.Hour(), t.Minute(), t.Second(), 0, time.UTC).Unix()
}

// FetchOptions configures a SimpleFIN /accounts request.
type FetchOptions struct {
	Pending bool
}

// Connection describes a SimpleFIN v2 bank connection entry.
type Connection struct {
	ConnID  string `json:"conn_id"`
	Name    string `json:"name"`
	OrgName string `json:"org_name"`
}

// Org describes a SimpleFIN account organization.
type Org struct {
	Domain  string `json:"domain"`
	Name    string `json:"name"`
	SfinURL string `json:"sfin-url"`
}

// RawTransaction mirrors a SimpleFIN transaction payload for strict validation.
type RawTransaction struct {
	ID           *string  `json:"id"`
	Posted       *float64 `json:"posted"`
	TransactedAt *float64 `json:"transacted_at"`
	Amount       *string  `json:"amount"`
	Description  *string  `json:"description"`
	Pending      bool     `json:"pending"`
}

// RawAccount mirrors a SimpleFIN account payload for strict validation.
type RawAccount struct {
	ID               *string          `json:"id"`
	ConnID           string           `json:"conn_id"`
	Name             *string          `json:"name"`
	Currency         *string          `json:"currency"`
	Balance          *string          `json:"balance"`
	AvailableBalance *string          `json:"available-balance"`
	BalanceDate      *float64         `json:"balance-date"`
	Org              *Org             `json:"org"`
	Transactions     []RawTransaction `json:"transactions"`
}

// AccountSet is the parsed SimpleFIN /accounts response.
type AccountSet struct {
	Errors      []json.RawMessage `json:"errors"`
	ErrList     []json.RawMessage `json:"errlist"`
	Connections []Connection      `json:"connections"`
	Accounts    []RawAccount      `json:"accounts"`
	Warnings    []string          `json:"-"`
}

// FetchAccounts fetches accounts and transactions from SimpleFIN for [start, end).
func FetchAccounts(ctx context.Context, client HTTPDoer, accessValue string, start, end int64, opts FetchOptions) (*AccountSet, error) {
	u, err := ValidateAccessURL(accessValue)
	if err != nil {
		return nil, err
	}
	password, _ := u.User.Password()
	credentials := u.User.Username() + ":" + password
	authHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte(credentials))

	baseURL := *u
	baseURL.User = nil
	baseURL.Path = strings.TrimRight(baseURL.Path, "/") + "/accounts"
	query := baseURL.Query()
	query.Set("start-date", fmt.Sprintf("%d", start))
	query.Set("end-date", fmt.Sprintf("%d", end))
	if opts.Pending {
		query.Set("pending", "1")
	}
	baseURL.RawQuery = query.Encode()

	if client == nil {
		client = NewHTTPClient()
	}

	reqCtx, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	requestURL := &baseURL
	var resp *http.Response
	for redirects := 0; ; redirects++ {
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, requestURL.String(), nil)
		if err != nil {
			return nil, errors.New("Could not reach SimpleFIN. Check your connection and try again.")
		}
		req.Header.Set("Authorization", authHeader)

		resp, err = client.Do(req)
		if errors.Is(err, ErrBudget) {
			return nil, err
		}
		if err != nil {
			if errors.Is(err, context.DeadlineExceeded) || errors.Is(reqCtx.Err(), context.DeadlineExceeded) {
				return nil, errors.New("SimpleFIN did not respond within 5 minutes. Try syncing again later.")
			}
			return nil, errors.New("Could not reach SimpleFIN. Check your connection and try again.")
		}

		if !isRedirectStatus(resp.StatusCode) {
			break
		}

		location := resp.Header.Get("Location")
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()

		if location == "" || redirects >= maxRedirects {
			return nil, errors.New("SimpleFIN returned an unsafe or unsupported redirect.")
		}
		locURL, parseErr := url.Parse(location)
		if parseErr != nil {
			return nil, errors.New("SimpleFIN returned an invalid redirect.")
		}
		nextURL := requestURL.ResolveReference(locURL)
		if nextURL.Scheme != "https" || !sameOrigin(nextURL, &baseURL) || nextURL.User != nil {
			return nil, errors.New("SimpleFIN returned an unsafe or unsupported redirect.")
		}
		requestURL = nextURL
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusForbidden {
		return nil, errors.New("SimpleFIN rejected the access URL. It may have been revoked; check your connection in SimpleFIN Bridge.")
	}
	if resp.StatusCode == 524 {
		return nil, errors.New("SimpleFIN timed out while preparing your data (HTTP 524). Check your bank connections in SimpleFIN Bridge, then try again later.")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, fmt.Errorf("SimpleFIN returned an error (HTTP %d).", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, errors.New("SimpleFIN returned an invalid response.")
	}

	// Verify accounts is explicitly a JSON array.
	var rawObj map[string]json.RawMessage
	if err := json.Unmarshal(body, &rawObj); err != nil || rawObj == nil {
		return nil, errors.New("SimpleFIN returned an invalid response.")
	}
	rawAccounts, hasAccounts := rawObj["accounts"]
	if !hasAccounts || len(bytes.TrimSpace(rawAccounts)) == 0 || bytes.TrimSpace(rawAccounts)[0] != '[' {
		return nil, errors.New("SimpleFIN returned an invalid account list.")
	}

	var data AccountSet
	if err := json.Unmarshal(body, &data); err != nil {
		return nil, errors.New("SimpleFIN returned an invalid response.")
	}

	warnings := ProviderWarnings(&data)
	// SimpleFIN still returns healthy accounts when some connections fail.
	// Only a response with nothing usable is fatal.
	if len(warnings) > 0 && len(data.Accounts) == 0 {
		return nil, fmt.Errorf("SimpleFIN reported: %s", strings.Join(warnings, "; "))
	}
	data.Warnings = warnings
	return &data, nil
}

// ProviderWarnings extracts sanitized user-facing warning strings from SimpleFIN
// errors and errlist entries.
func ProviderWarnings(data *AccountSet) []string {
	connections := make(map[string]Connection, len(data.Connections))
	for _, conn := range data.Connections {
		if conn.ConnID != "" {
			connections[conn.ConnID] = conn
		}
	}

	combined := make([]json.RawMessage, 0, len(data.Errors)+len(data.ErrList))
	combined = append(combined, data.Errors...)
	combined = append(combined, data.ErrList...)

	warnings := make([]string, 0, len(combined))
	for _, raw := range combined {
		var text string
		var connID string

		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			text = s
		} else {
			var obj struct {
				Msg         string `json:"msg"`
				Message     string `json:"message"`
				Description string `json:"description"`
				ConnID      string `json:"conn_id"`
			}
			if err := json.Unmarshal(raw, &obj); err == nil {
				connID = obj.ConnID
				switch {
				case obj.Msg != "":
					text = obj.Msg
				case obj.Message != "":
					text = obj.Message
				case obj.Description != "":
					text = obj.Description
				default:
					text = string(raw)
				}
			} else {
				text = string(raw)
			}
		}

		message := strings.TrimSpace(htmlTagRe.ReplaceAllString(text, ""))
		message = truncateRunes(message, 400)

		if connID != "" {
			if conn, ok := connections[connID]; ok {
				name := conn.OrgName
				if name == "" {
					name = conn.Name
				}
				if name != "" && !strings.Contains(message, name) {
					message = name + ": " + message
				}
			}
		}
		warnings = append(warnings, message)
	}
	return warnings
}

// SaveOptions controls how SaveImport persists a fetched AccountSet.
type SaveOptions struct {
	Now            int64
	RecordRange    bool
	ReplacePending bool
}

// SaveImport persists accounts, transactions, optional import coverage, and a net worth snapshot
// inside a single SQLite transaction.
func SaveImport(ctx context.Context, sqlDB *sql.DB, data *AccountSet, start, end int64, kind string, opts SaveOptions) error {
	now := opts.Now
	if now == 0 {
		now = time.Now().Unix()
	}

	connections := make(map[string]Connection, len(data.Connections))
	for _, conn := range data.Connections {
		if conn.ConnID != "" {
			connections[conn.ConnID] = conn
		}
	}

	tx, err := sqlDB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	// Posted rows survive overlap imports. New inserts get a higher rowid,
	// even when pending copies are cleared and replaced.
	var before int64
	if err := tx.QueryRowContext(ctx, "SELECT coalesce(max(rowid),0) FROM transactions WHERE pending=0").Scan(&before); err != nil {
		return err
	}
	accountStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO accounts (key, name, institution, currency, balance, available_balance, balance_date)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(key) DO UPDATE SET
			name = excluded.name,
			institution = excluded.institution,
			currency = excluded.currency,
			balance = CASE WHEN excluded.balance_date >= balance_date THEN excluded.balance ELSE balance END,
			available_balance = CASE WHEN excluded.balance_date >= balance_date THEN excluded.available_balance ELSE available_balance END,
			balance_date = MAX(balance_date, excluded.balance_date)
	`)
	if err != nil {
		return err
	}
	defer func() { _ = accountStmt.Close() }()

	// A pending copy never overwrites a transaction that has already posted.
	txStmt, err := tx.PrepareContext(ctx, `
		INSERT INTO transactions (account_key, id, posted, transacted_at, amount, description, pending)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(account_key, id) DO UPDATE SET
			posted = excluded.posted,
			transacted_at = excluded.transacted_at,
			amount = excluded.amount,
			description = excluded.description,
			pending = excluded.pending
		WHERE excluded.pending = 0 OR transactions.pending = 1
	`)
	if err != nil {
		return err
	}
	defer func() { _ = txStmt.Close() }()

	clearPendingStmt, err := tx.PrepareContext(ctx, "DELETE FROM transactions WHERE account_key = ? AND pending = 1")
	if err != nil {
		return err
	}
	defer func() { _ = clearPendingStmt.Close() }()

	for _, account := range data.Accounts {
		if account.ID == nil || account.Name == nil || account.Currency == nil || account.Balance == nil || !isFiniteFloat(account.BalanceDate) {
			return errors.New("SimpleFIN returned an invalid account.")
		}
		key, err := accountKey(account)
		if err != nil {
			return err
		}
		institution := resolveInstitution(account, connections)
		var avail any
		if account.AvailableBalance != nil {
			avail = *account.AvailableBalance
		}
		if _, err := accountStmt.ExecContext(ctx, key, *account.Name, institution, *account.Currency, *account.Balance, avail, int64(*account.BalanceDate)); err != nil {
			return err
		}
		if kind == "sync" {
			if _, err := tx.ExecContext(ctx, "INSERT OR REPLACE INTO account_refresh VALUES (?,?)", key, now); err != nil {
				return err
			}
		}
		if opts.ReplacePending {
			if _, err := clearPendingStmt.ExecContext(ctx, key); err != nil {
				return err
			}
		}

		for _, t := range account.Transactions {
			if t.Pending && !opts.ReplacePending {
				continue
			}
			if t.ID == nil || t.Description == nil || t.Amount == nil || !isFiniteFloat(t.Posted) || (!t.Pending && *t.Posted <= 0) {
				return errors.New("SimpleFIN returned an invalid transaction.")
			}

			var transactedAt any
			var transactedVal int64
			hasPositiveTransacted := false
			if isFiniteFloat(t.TransactedAt) {
				v := int64(*t.TransactedAt)
				transactedAt = v
				if v > 0 {
					transactedVal = v
					hasPositiveTransacted = true
				}
			}

			postedVal := int64(*t.Posted)
			// Pending transactions may have posted=0; date them by when they happened.
			date := postedVal
			if date <= 0 {
				if hasPositiveTransacted {
					date = transactedVal
				} else {
					date = now
				}
			}

			pendingInt := 0
			if t.Pending {
				pendingInt = 1
			}
			if _, err := txStmt.ExecContext(ctx, key, *t.ID, date, transactedAt, *t.Amount, *t.Description, pendingInt); err != nil {
				return err
			}
		}
	}

	// A warning still gives us a history boundary, but never advances the
	// successful sync checkpoint. Keep only the widest repeated sync request.
	if len(data.Warnings) > 0 {
		if _, err := tx.ExecContext(ctx, `DELETE FROM partial_imports WHERE kind=? AND start>=? AND end<?`, kind, start, end); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO partial_imports(start,end,kind,completed_at) VALUES(?,?,?,?)
   ON CONFLICT(start,end) DO UPDATE SET completed_at=excluded.completed_at`, start, end, kind, now); err != nil {
			return err
		}
	} else if opts.RecordRange {
		if _, err := tx.ExecContext(ctx, "DELETE FROM partial_imports WHERE start>=? AND end<=?", start, end); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx,
			"INSERT INTO imports (start, end, kind, completed_at) VALUES (?, ?, ?, ?)",
			start, end, kind, now,
		); err != nil {
			return err
		}
	}

	if err := ledger.MatchTransfers(ctx, tx); err != nil {
		return err
	}
	if err := ledger.CategorizeNew(ctx, tx, before); err != nil {
		return err
	}
	reason := "history_import"
	if kind == "sync" {
		reason = "sync"
	}
	if _, err := ledger.RecordNetWorthSnapshot(ctx, tx, reason, time.Now().UnixMilli()); err != nil {
		return err
	}

	return tx.Commit()
}

// ImportRange fetches and saves [start, end) in chunks under SimpleFIN Bridge's 90-day limit.
func ImportRange(ctx context.Context, sqlDB *sql.DB, client HTTPDoer, accessValue string, start, end int64, kind string, now int64) ([]string, error) {
	seen := make(map[string]struct{})
	warnings := make([]string, 0)

	cursor := start
	for cursor < end {
		chunkEnd := cursor + maxChunkDays*daySeconds
		if chunkEnd > end {
			chunkEnd = end
		}
		// Only a sync's final chunk reaches the present, so it alone requests and reconciles pending rows.
		pending := kind == "sync" && chunkEnd == end
		data, err := FetchAccounts(ctx, client, accessValue, cursor, chunkEnd, FetchOptions{Pending: pending})
		if err != nil {
			return nil, err
		}
		for _, w := range data.Warnings {
			if _, dup := seen[w]; !dup {
				seen[w] = struct{}{}
				warnings = append(warnings, w)
			}
		}
		if err := SaveImport(ctx, sqlDB, data, cursor, chunkEnd, kind, SaveOptions{
			Now:            now,
			RecordRange:    len(warnings) == 0,
			ReplacePending: pending,
		}); err != nil {
			return nil, err
		}
		cursor = chunkEnd
	}
	return warnings, nil
}

// SyncLatest syncs from the last recorded import (with overlap and pending lookback) up to now.
func SyncLatest(ctx context.Context, sqlDB *sql.DB, client HTTPDoer, accessValue string, now int64) ([]string, error) {
	if now == 0 {
		now = time.Now().Unix()
	}
	var latest sql.NullInt64
	if err := sqlDB.QueryRowContext(ctx, "SELECT MAX(end) FROM imports WHERE kind='sync'").Scan(&latest); err != nil {
		return nil, err
	}
	var start int64
	if !latest.Valid {
		start = MonthBefore(now)
	} else {
		start = latest.Int64 - overlapDays*daySeconds
		lookbackStart := now - pendingLookback
		if lookbackStart < start {
			start = lookbackStart
		}
	}
	// Keep the first incomplete window reachable even as the lookback moves.
	var missing sql.NullInt64
	if err := sqlDB.QueryRowContext(ctx, "SELECT MIN(start) FROM partial_imports WHERE kind='sync'").Scan(&missing); err != nil {
		return nil, err
	}
	if missing.Valid && missing.Int64 < start {
		start = missing.Int64
	}
	return ImportRange(ctx, sqlDB, client, accessValue, start, now+1, "sync", now)
}

type HistoryRange struct {
	Start int64 `json:"start"`
	End   int64 `json:"end"`
}

// NextHistory is shared by the dashboard preview and the provider request.
func NextHistory(oldest, now int64) HistoryRange {
	return HistoryRange{Start: MonthBefore(oldest), End: min(oldest+overlapDays*daySeconds, now+1)}
}

// RetryPartial replays only a stored range. It must not replace pending rows
// or move the regular sync checkpoint past an earlier gap.
func RetryPartial(ctx context.Context, sqlDB *sql.DB, client HTTPDoer, accessValue string, id int64) ([]string, error) {
	var start, end int64
	err := sqlDB.QueryRowContext(ctx, "SELECT start,end FROM partial_imports WHERE id=?", id).Scan(&start, &end)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrRangeGone
	}
	if err != nil {
		return nil, err
	}
	return ImportRange(ctx, sqlDB, client, accessValue, start, end, "retry", time.Now().Unix())
}

var ErrRangeGone = errors.New("This partial import is no longer available. Refresh the dashboard.")

// ImportOlder imports one additional month before the oldest recorded import.
func ImportOlder(ctx context.Context, sqlDB *sql.DB, client HTTPDoer, accessValue string, now int64) ([]string, error) {
	if now == 0 {
		now = time.Now().Unix()
	}
	var oldest sql.NullInt64
	if err := sqlDB.QueryRowContext(ctx, "SELECT MIN(start) FROM (SELECT start FROM imports UNION ALL SELECT start FROM partial_imports)").Scan(&oldest); err != nil {
		return nil, err
	}
	if !oldest.Valid {
		return nil, errors.New("Sync your accounts before importing older history.")
	}
	next := NextHistory(oldest.Int64, now)
	return ImportRange(ctx, sqlDB, client, accessValue, next.Start, next.End, "history", now)
}

var (
	ErrInvalidToken = errors.New("Copy the complete setup token from SimpleFIN Bridge and try again.")
	ErrConfigured   = errors.New("SimpleFIN access file already exists. Move it aside before claiming a new token.")
	ErrStorage      = errors.New("DDBY cannot create the access file. Check the data directory permissions before trying again.")
	ErrClaim        = errors.New("SimpleFIN could not confirm the connection. Check SimpleFIN Bridge and generate a new token if needed.")
	ErrSave         = errors.New("The token was claimed but could not be saved. Check available storage and create a new setup token.")
)

// ClaimToken allows the local CLI to use other SimpleFIN providers.
func ClaimToken(ctx context.Context, client HTTPDoer, setupToken, accessFile string) error {
	return claimToken(ctx, client, setupToken, accessFile, false)
}

// ClaimBridgeToken restricts network destinations for browser-supplied tokens.
func ClaimBridgeToken(ctx context.Context, client HTTPDoer, setupToken, accessFile string) error {
	return claimToken(ctx, client, setupToken, accessFile, true)
}

func bridgeHost(u *url.URL) bool {
	return u.Host == "bridge.simplefin.org" || u.Host == "beta-bridge.simplefin.org"
}

func claimToken(ctx context.Context, client HTTPDoer, setupToken, accessFile string, bridgeOnly bool) error {
	decoded, err := decodeBase64Flexible(strings.TrimSpace(setupToken))
	if err != nil {
		return ErrInvalidToken
	}
	claimURL, err := url.Parse(strings.TrimSpace(string(decoded)))
	if err != nil || claimURL.Scheme != "https" || claimURL.Host == "" || claimURL.User != nil {
		return ErrInvalidToken
	}
	if bridgeOnly {
		code, ok := strings.CutPrefix(claimURL.Path, "/simplefin/claim/")
		if !bridgeHost(claimURL) || !ok || code == "" || code == "." || code == ".." || strings.ContainsAny(code, "/\\") || claimURL.RawQuery != "" || claimURL.Fragment != "" {
			return ErrInvalidToken
		}
	}
	if accessFile == "" {
		accessFile = ".local/simplefin-access"
	}
	if err := os.MkdirAll(filepath.Dir(accessFile), 0700); err != nil {
		return ErrStorage
	}

	// Reserve the destination before consuming a single-use token, including
	// when a CLI setup races with a browser request. Remove failed reservations.
	f, err := os.OpenFile(accessFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if errors.Is(err, os.ErrExist) {
		return ErrConfigured
	}
	if err != nil {
		return ErrStorage
	}
	saved := false
	defer func() {
		if !saved {
			_ = f.Close()
			_ = os.Remove(accessFile)
		}
	}()

	if client == nil {
		client = NewHTTPClient()
	}
	reqCtx, cancel := context.WithTimeout(ctx, claimTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, claimURL.String(), nil)
	if err != nil {
		return ErrInvalidToken
	}
	resp, err := client.Do(req)
	// Transport errors can include the secret claim URL.
	if err != nil {
		return ErrClaim
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return ErrClaim
	}
	const limit = 16 * 1024
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit {
		return ErrClaim
	}
	accessValue := strings.TrimSpace(string(body))
	access, err := ValidateAccessURL(accessValue)
	if err != nil || bridgeOnly && !bridgeHost(access) {
		return ErrClaim
	}
	if _, err = io.WriteString(f, accessValue+"\n"); err != nil {
		return ErrSave
	}
	if err = f.Close(); err != nil {
		return ErrSave
	}
	saved = true
	return nil
}

func accountKey(account RawAccount) (string, error) {
	// v1 account IDs are unique within their organization; v2 IDs within a connection.
	prefix := account.ConnID
	if prefix == "" && account.Org != nil {
		if account.Org.SfinURL != "" {
			prefix = account.Org.SfinURL
		} else if account.Org.Domain != "" {
			prefix = account.Org.Domain
		}
	}
	if prefix == "" {
		prefix = "unknown"
	}

	// Match JavaScript's JSON.stringify([prefix, id]) without HTML escaping.
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode([]string{prefix, *account.ID}); err != nil {
		return "", err
	}
	return strings.TrimSuffix(buf.String(), "\n"), nil
}

func resolveInstitution(account RawAccount, connections map[string]Connection) string {
	if conn, ok := connections[account.ConnID]; ok {
		if conn.OrgName != "" {
			return conn.OrgName
		}
		if conn.Name != "" {
			return conn.Name
		}
	}
	if account.Org != nil {
		if account.Org.Name != "" {
			return account.Org.Name
		}
		if account.Org.Domain != "" {
			return account.Org.Domain
		}
	}
	return "Connected account"
}

func isRedirectStatus(code int) bool {
	switch code {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		return true
	default:
		return false
	}
}

func sameOrigin(a, b *url.URL) bool {
	if !strings.EqualFold(a.Scheme, b.Scheme) {
		return false
	}
	return strings.EqualFold(a.Hostname(), b.Hostname()) && effectivePort(a) == effectivePort(b)
}

func effectivePort(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	if strings.EqualFold(u.Scheme, "https") {
		return "443"
	}
	return "80"
}

func isFiniteFloat(v *float64) bool {
	return v != nil && !math.IsNaN(*v) && !math.IsInf(*v, 0)
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	count := 0
	for i := range s {
		if count == max {
			return s[:i]
		}
		count++
	}
	return s
}

func decodeBase64Flexible(s string) ([]byte, error) {
	cleaned := strings.Map(func(r rune) rune {
		if r == '\n' || r == '\r' || r == ' ' || r == '\t' {
			return -1
		}
		return r
	}, s)
	if b, err := base64.StdEncoding.DecodeString(cleaned); err == nil {
		return b, nil
	}
	return base64.RawStdEncoding.DecodeString(strings.TrimRight(cleaned, "="))
}

var ErrBudget = errors.New("DDBY has reached the SimpleFIN request limit for the last 24 hours.")
