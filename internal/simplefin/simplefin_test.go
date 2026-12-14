package simplefin_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/simplefin"
	_ "modernc.org/sqlite"
)

const testAccessURL = "https://user:secret@example.com/simplefin"

var testNow = time.Date(2026, 11, 16, 0, 0, 0, 0, time.UTC).Unix()

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) Do(req *http.Request) (*http.Response, error) {
	return f(req)
}

func jsonResponse(status int, payload any) *http.Response {
	var body []byte
	switch v := payload.(type) {
	case string:
		body = []byte(v)
	default:
		body, _ = json.Marshal(v)
	}
	return &http.Response{
		StatusCode: status,
		Header:     make(http.Header),
		Body:       io.NopCloser(bytes.NewReader(body)),
	}
}

func openMemDB(t *testing.T) *sql.DB {
	t.Helper()
	sqlDB, _, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open memory db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	return sqlDB
}

func strPtr(s string) *string    { return &s }
func f64Ptr(v float64) *float64  { return &v }
func i64F64Ptr(v int64) *float64 { f := float64(v); return &f }

func fixturePayload() map[string]any {
	return map[string]any{
		"errors": []any{},
		"accounts": []map[string]any{{
			"id":           "checking",
			"name":         "Checking",
			"org":          map[string]any{"domain": "example.bank"},
			"currency":     "USD",
			"balance":      "123.45",
			"balance-date": testNow,
			"transactions": []map[string]any{{
				"id":          "t1",
				"posted":      testNow - 100,
				"amount":      "-12.34",
				"description": "Coffee",
			}},
		}},
	}
}

func TestInitialSyncRepeatSyncAndPreviousMonth(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	type recordedReq struct {
		url  *url.URL
		auth string
	}
	var requests []recordedReq
	client := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		requests = append(requests, recordedReq{url: req.URL, auth: req.Header.Get("Authorization")})
		return jsonResponse(200, fixturePayload()), nil
	})

	if _, err := simplefin.SyncLatest(ctx, sqlDB, client, testAccessURL, testNow); err != nil {
		t.Fatal(err)
	}

	var start, end int64
	if err := sqlDB.QueryRow("SELECT start, end FROM imports").Scan(&start, &end); err != nil {
		t.Fatal(err)
	}
	if start != simplefin.MonthBefore(testNow) || end != testNow+1 {
		t.Fatalf("import range = [%d, %d], want [%d, %d]", start, end, simplefin.MonthBefore(testNow), testNow+1)
	}
	if requests[0].url.User != nil {
		t.Fatalf("request URL should not contain credentials: %s", requests[0].url)
	}
	wantAuth := "Basic " + base64.StdEncoding.EncodeToString([]byte("user:secret"))
	if requests[0].auth != wantAuth {
		t.Fatalf("Authorization = %q, want %q", requests[0].auth, wantAuth)
	}

	if _, err := simplefin.ImportOlder(ctx, sqlDB, client, testAccessURL, testNow); err != nil {
		t.Fatal(err)
	}
	rows, err := sqlDB.Query("SELECT start, end FROM imports ORDER BY start")
	if err != nil {
		t.Fatal(err)
	}
	var ranges [][2]int64
	for rows.Next() {
		var s, e int64
		_ = rows.Scan(&s, &e)
		ranges = append(ranges, [2]int64{s, e})
	}
	_ = rows.Close()
	if len(ranges) != 2 || ranges[0][1] != ranges[1][0]+5*86400 || ranges[0][0] != simplefin.MonthBefore(simplefin.MonthBefore(testNow)) {
		t.Fatalf("unexpected import ranges: %+v", ranges)
	}

	if _, err := simplefin.SyncLatest(ctx, sqlDB, client, testAccessURL, testNow+86400); err != nil {
		t.Fatal(err)
	}
	var txCount, accCount int
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount)
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM accounts").Scan(&accCount)
	if txCount != 1 || accCount != 1 {
		t.Fatalf("counts = tx:%d acc:%d, want 1/1", txCount, accCount)
	}
}

func TestLongCatchUpChunksStayUnderBridgeLimit(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()
	okClient := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, fixturePayload()), nil
	})
	if _, err := simplefin.SyncLatest(ctx, sqlDB, okClient, testAccessURL, testNow); err != nil {
		t.Fatal(err)
	}

	var windows [][2]int64
	windowClient := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		s, _ := strconv.ParseInt(req.URL.Query().Get("start-date"), 10, 64)
		e, _ := strconv.ParseInt(req.URL.Query().Get("end-date"), 10, 64)
		windows = append(windows, [2]int64{s, e})
		return jsonResponse(200, fixturePayload()), nil
	})
	if _, err := simplefin.SyncLatest(ctx, sqlDB, windowClient, testAccessURL, testNow+240*86400); err != nil {
		t.Fatal(err)
	}
	if len(windows) <= 1 {
		t.Fatalf("expected multiple chunks, got %d", len(windows))
	}
	for i, w := range windows {
		if w[1]-w[0] > 90*86400 {
			t.Fatalf("chunk %d exceeds 90 days: %d", i, w[1]-w[0])
		}
		if i > 0 && w[0] != windows[i-1][1] {
			t.Fatalf("chunk %d not contiguous with previous: %v vs %v", i, w, windows[i-1])
		}
	}
}

func TestProviderErrorsWithNoAccountsAndMalformedDataDoNotRecordImport(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	errClient1 := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, map[string]any{"errors": []string{"<b>Reconnect</b>"}, "accounts": []any{}}), nil
	})
	if _, err := simplefin.SyncLatest(ctx, sqlDB, errClient1, testAccessURL, testNow); err == nil || !strings.Contains(err.Error(), "Reconnect") {
		t.Fatalf("expected Reconnect error, got %v", err)
	}
	var imports int
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM imports").Scan(&imports)
	if imports != 0 {
		t.Fatalf("imports = %d, want 0", imports)
	}

	errClient2 := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, map[string]any{
			"errlist":  []map[string]any{{"code": "con.auth", "msg": "Reconnect bank"}},
			"accounts": []any{},
		}), nil
	})
	if _, err := simplefin.SyncLatest(ctx, sqlDB, errClient2, testAccessURL, testNow); err == nil || !strings.Contains(err.Error(), "Reconnect bank") {
		t.Fatalf("expected Reconnect bank error, got %v", err)
	}

	bad := &simplefin.AccountSet{
		Accounts: []simplefin.RawAccount{{
			ID:           strPtr("checking"),
			Name:         strPtr("Checking"),
			Org:          &simplefin.Org{Domain: "example.bank"},
			Currency:     strPtr("USD"),
			Balance:      strPtr("123.45"),
			BalanceDate:  i64F64Ptr(testNow),
			Transactions: []simplefin.RawTransaction{{ID: strPtr("bad")}},
		}},
	}
	if err := simplefin.SaveImport(ctx, sqlDB, bad, 1, 2, "history", simplefin.SaveOptions{RecordRange: true}); err == nil || !strings.Contains(err.Error(), "invalid transaction") {
		t.Fatalf("expected invalid transaction error, got %v", err)
	}
	var accCount int
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM accounts").Scan(&accCount)
	if accCount != 0 {
		t.Fatalf("accounts = %d, want 0", accCount)
	}
}

func TestPartialProviderErrorsSaveHealthyAccountsAndPreserveSyncCheckpoint(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	okClient := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, fixturePayload()), nil
	})
	if _, err := simplefin.SyncLatest(ctx, sqlDB, okClient, testAccessURL, testNow); err != nil {
		t.Fatal(err)
	}

	partial := fixturePayload()
	acc := partial["accounts"].([]map[string]any)[0]
	acc["balance"] = "200.00"
	acc["balance-date"] = testNow + 86400
	acc["transactions"] = append(acc["transactions"].([]map[string]any), map[string]any{
		"id": "t2", "posted": testNow + 3600, "amount": "-5.00", "description": "Lunch",
	})
	partial["connections"] = []map[string]any{{"conn_id": "c2", "name": "Other Bank"}}
	partial["errlist"] = []map[string]any{{"code": "con.auth", "msg": "Reauthentication required", "conn_id": "c2"}}

	var snapshotsBefore int
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM net_worth_snapshots").Scan(&snapshotsBefore)

	warnings, err := simplefin.SyncLatest(ctx, sqlDB, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, partial), nil
	}), testAccessURL, testNow+86400)
	if err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || warnings[0] != "Other Bank: Reauthentication required" {
		t.Fatalf("warnings = %v", warnings)
	}

	var balance string
	var txCount, snapshotsAfter int
	var maxEnd int64
	_ = sqlDB.QueryRow("SELECT balance FROM accounts").Scan(&balance)
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount)
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM net_worth_snapshots").Scan(&snapshotsAfter)
	_ = sqlDB.QueryRow("SELECT MAX(end) FROM imports").Scan(&maxEnd)
	if balance != "200.00" || txCount != 2 || snapshotsAfter != snapshotsBefore+1 || maxEnd != testNow+1 {
		t.Fatalf("state = balance:%s tx:%d snaps:%d/%d maxEnd:%d", balance, txCount, snapshotsAfter, snapshotsBefore, maxEnd)
	}

	// Next clean sync covers the entire partial window and updates MAX(end).
	var starts []int64
	cleanWarnings, err := simplefin.SyncLatest(ctx, sqlDB, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		s, _ := strconv.ParseInt(req.URL.Query().Get("start-date"), 10, 64)
		starts = append(starts, s)
		return jsonResponse(200, fixturePayload()), nil
	}), testAccessURL, testNow+2*86400)
	if err != nil {
		t.Fatal(err)
	}
	if len(cleanWarnings) != 0 {
		t.Fatalf("expected no warnings, got %v", cleanWarnings)
	}
	if starts[0] != testNow+86400-14*86400 {
		t.Fatalf("start = %d, want %d", starts[0], testNow+86400-14*86400)
	}
	_ = sqlDB.QueryRow("SELECT MAX(end) FROM imports").Scan(&maxEnd)
	if maxEnd != testNow+2*86400+1 {
		t.Fatalf("maxEnd = %d, want %d", maxEnd, testNow+2*86400+1)
	}
}

func TestPartialChunkPreventsRecordingLaterChunks(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	okClient := roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, fixturePayload()), nil
	})
	if _, err := simplefin.SyncLatest(ctx, sqlDB, okClient, testAccessURL, testNow); err != nil {
		t.Fatal(err)
	}

	calls := 0
	warnings, err := simplefin.SyncLatest(ctx, sqlDB, roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		data := fixturePayload()
		if calls == 1 {
			data["errors"] = []string{"Reconnect"}
		}
		return jsonResponse(200, data), nil
	}), testAccessURL, testNow+240*86400)
	if err != nil {
		t.Fatal(err)
	}
	if calls <= 1 || len(warnings) != 1 || warnings[0] != "Reconnect" {
		t.Fatalf("calls=%d warnings=%v", calls, warnings)
	}
	var imports int
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM imports").Scan(&imports)
	if imports != 1 {
		t.Fatalf("imports = %d, want 1", imports)
	}
}

func TestSameTxIDInDifferentAccountsAndStaleBalancesIgnored(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	tx := simplefin.RawTransaction{ID: strPtr("t1"), Posted: i64F64Ptr(testNow - 100), Amount: strPtr("-12.34"), Description: strPtr("Coffee")}
	data := &simplefin.AccountSet{
		Accounts: []simplefin.RawAccount{
			{ID: strPtr("checking"), Name: strPtr("Checking"), Org: &simplefin.Org{Domain: "example.bank"}, Currency: strPtr("USD"), Balance: strPtr("123.45"), BalanceDate: i64F64Ptr(testNow), Transactions: []simplefin.RawTransaction{tx}},
			{ID: strPtr("savings"), Name: strPtr("Savings"), Org: &simplefin.Org{Domain: "example.bank"}, Currency: strPtr("USD"), Balance: strPtr("123.45"), BalanceDate: i64F64Ptr(testNow), Transactions: []simplefin.RawTransaction{tx}},
		},
	}
	if err := simplefin.SaveImport(ctx, sqlDB, data, 1, 2, "sync", simplefin.SaveOptions{RecordRange: true}); err != nil {
		t.Fatal(err)
	}
	data.Accounts[0].Balance = strPtr("1.00")
	data.Accounts[0].BalanceDate = i64F64Ptr(testNow - 1)
	if err := simplefin.SaveImport(ctx, sqlDB, data, 0, 1, "history", simplefin.SaveOptions{RecordRange: true}); err != nil {
		t.Fatal(err)
	}
	var txCount int
	var bal string
	_ = sqlDB.QueryRow("SELECT COUNT(*) FROM transactions").Scan(&txCount)
	_ = sqlDB.QueryRow("SELECT balance FROM accounts WHERE name = 'Checking'").Scan(&bal)
	if txCount != 2 || bal != "123.45" {
		t.Fatalf("txCount=%d bal=%s, want 2 / 123.45", txCount, bal)
	}
}

func TestInvalidURLsRevokedCredentialsAndMonthBefore(t *testing.T) {
	ctx := context.Background()
	if _, err := simplefin.FetchAccounts(ctx, nil, "http://user:pass@example.com", 1, 2, simplefin.FetchOptions{}); err == nil || !strings.Contains(err.Error(), "HTTPS") {
		t.Fatalf("expected HTTPS error, got %v", err)
	}
	if _, err := simplefin.FetchAccounts(ctx, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(403, ""), nil
	}), testAccessURL, 1, 2, simplefin.FetchOptions{}); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("expected rejected error, got %v", err)
	}
	if _, err := simplefin.FetchAccounts(ctx, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(524, ""), nil
	}), testAccessURL, 1, 2, simplefin.FetchOptions{}); err == nil || !strings.Contains(err.Error(), "524") {
		t.Fatalf("expected 524 error, got %v", err)
	}

	got := time.Unix(simplefin.MonthBefore(time.Date(2024, 3, 31, 0, 0, 0, 0, time.UTC).Unix()), 0).UTC().Format(time.RFC3339)
	if got != "2024-02-29T00:00:00Z" {
		t.Fatalf("MonthBefore(2024-03-31) = %s, want 2024-02-29T00:00:00Z", got)
	}
}

func TestSameOriginRedirectsAllowedCrossOriginRejected(t *testing.T) {
	ctx := context.Background()
	var visited []struct {
		url  string
		auth string
	}
	client := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		visited = append(visited, struct {
			url  string
			auth string
		}{req.URL.String(), req.Header.Get("Authorization")})
		if len(visited) == 1 {
			resp := jsonResponse(307, "")
			resp.Header.Set("Location", "/simplefin/accounts?continue=abc")
			return resp, nil
		}
		return jsonResponse(200, fixturePayload()), nil
	})
	data, err := simplefin.FetchAccounts(ctx, client, testAccessURL, 1, 2, simplefin.FetchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(data.Accounts) != 1 || len(visited) != 2 || visited[1].url != "https://example.com/simplefin/accounts?continue=abc" || visited[1].auth != visited[0].auth {
		t.Fatalf("unexpected redirect trace: %+v", visited)
	}

	calls := 0
	badClient := roundTripFunc(func(*http.Request) (*http.Response, error) {
		calls++
		resp := jsonResponse(307, "")
		resp.Header.Set("Location", "https://other.example/accounts")
		return resp, nil
	})
	if _, err := simplefin.FetchAccounts(ctx, badClient, testAccessURL, 1, 2, simplefin.FetchOptions{}); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("expected redirect error, got %v", err)
	}
	if calls != 1 {
		t.Fatalf("expected 1 call before rejecting cross-origin redirect, got %d", calls)
	}
}

type pendingRow struct {
	id      string
	posted  int64
	amount  string
	pending int
}

func queryPendingRows(t *testing.T, sqlDB *sql.DB) []pendingRow {
	t.Helper()
	rows, err := sqlDB.Query("SELECT id, posted, amount, pending FROM transactions ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []pendingRow
	for rows.Next() {
		var r pendingRow
		_ = rows.Scan(&r.id, &r.posted, &r.amount, &r.pending)
		out = append(out, r)
	}
	return out
}

func TestPendingTransactionsSyncAndReconcile(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	first := fixturePayload()
	acc := first["accounts"].([]map[string]any)[0]
	acc["transactions"] = append(acc["transactions"].([]map[string]any),
		map[string]any{"id": "same", "posted": 0, "transacted_at": testNow - 50, "amount": "-40.00", "description": "Gas hold", "pending": true},
		map[string]any{"id": "old-id", "posted": 0, "transacted_at": testNow - 40, "amount": "-9.00", "description": "Coffee shop", "pending": true},
	)
	var pendingParam string
	if _, err := simplefin.SyncLatest(ctx, sqlDB, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		pendingParam = req.URL.Query().Get("pending")
		return jsonResponse(200, first), nil
	}), testAccessURL, testNow); err != nil {
		t.Fatal(err)
	}
	if pendingParam != "1" {
		t.Fatalf("expected pending=1 on sync, got %q", pendingParam)
	}

	second := fixturePayload()
	acc2 := second["accounts"].([]map[string]any)[0]
	acc2["transactions"] = append(acc2["transactions"].([]map[string]any),
		map[string]any{"id": "same", "posted": testNow + 100, "amount": "-35.50", "description": "Gas station"},
		map[string]any{"id": "new-id", "posted": testNow + 200, "amount": "-9.75", "description": "Coffee shop"},
	)
	if _, err := simplefin.SyncLatest(ctx, sqlDB, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, second), nil
	}), testAccessURL, testNow+86400); err != nil {
		t.Fatal(err)
	}

	got := queryPendingRows(t, sqlDB)
	want := []pendingRow{
		{id: "new-id", posted: testNow + 200, amount: "-9.75", pending: 0},
		{id: "same", posted: testNow + 100, amount: "-35.50", pending: 0},
		{id: "t1", posted: testNow - 100, amount: "-12.34", pending: 0},
	}
	if len(got) != len(want) {
		t.Fatalf("rows = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestPendingNeverOverwritesPostedAndHistoryLeavesPendingAlone(t *testing.T) {
	sqlDB := openMemDB(t)
	ctx := context.Background()

	if _, err := simplefin.SyncLatest(ctx, sqlDB, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, fixturePayload()), nil
	}), testAccessURL, testNow); err != nil {
		t.Fatal(err)
	}

	stale := fixturePayload()
	stale["accounts"].([]map[string]any)[0]["transactions"] = []map[string]any{
		{"id": "t1", "posted": 0, "amount": "-99.00", "description": "Coffee", "pending": true},
		{"id": "p1", "posted": 0, "transacted_at": testNow, "amount": "-1.00", "description": "Hold", "pending": true},
	}
	if _, err := simplefin.SyncLatest(ctx, sqlDB, roundTripFunc(func(*http.Request) (*http.Response, error) {
		return jsonResponse(200, stale), nil
	}), testAccessURL, testNow+60); err != nil {
		t.Fatal(err)
	}

	got := queryPendingRows(t, sqlDB)
	if len(got) != 2 || got[0] != (pendingRow{id: "p1", posted: testNow, amount: "-1.00", pending: 1}) || got[1] != (pendingRow{id: "t1", posted: testNow - 100, amount: "-12.34", pending: 0}) {
		t.Fatalf("rows after stale sync = %+v", got)
	}

	history := fixturePayload()
	history["accounts"].([]map[string]any)[0]["transactions"] = []map[string]any{
		{"id": "p2", "posted": 0, "amount": "-2.00", "description": "Other hold", "pending": true},
	}
	var histPendingParam string
	if _, err := simplefin.ImportOlder(ctx, sqlDB, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		histPendingParam = req.URL.Query().Get("pending")
		return jsonResponse(200, history), nil
	}), testAccessURL, testNow+60); err != nil {
		t.Fatal(err)
	}
	if histPendingParam != "" {
		t.Fatalf("history import should not request pending, got %q", histPendingParam)
	}
	got = queryPendingRows(t, sqlDB)
	if len(got) != 2 || got[0].id != "p1" || got[1].id != "t1" {
		t.Fatalf("rows after history import = %+v", got)
	}
}

func TestExistingDatabasesGainPendingColumn(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "old.sqlite")

	rawDB, err := sql.Open("sqlite", "file:"+filepath.ToSlash(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rawDB.Exec(`
		CREATE TABLE transactions (
			account_key TEXT NOT NULL, id TEXT NOT NULL, posted INTEGER NOT NULL,
			transacted_at INTEGER, amount TEXT NOT NULL, description TEXT NOT NULL,
			PRIMARY KEY (account_key, id)
		);
		INSERT INTO transactions VALUES ('a', 't1', 1, NULL, '1.00', 'Old');
	`); err != nil {
		t.Fatal(err)
	}
	_ = rawDB.Close()

	sqlDB, _, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	var pending int
	if err := sqlDB.QueryRow("SELECT pending FROM transactions").Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if pending != 0 {
		t.Fatalf("pending = %d, want 0", pending)
	}
	_ = sqlDB.Close()

	// Opening a second time stays idempotent.
	sqlDB2, _, err := db.Open(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	_ = sqlDB2.Close()
}

func TestClaimToken(t *testing.T) {
	dir := t.TempDir()
	accessFile := filepath.Join(dir, "nested", "simplefin-access")
	claimURL := "https://bridge.simplefin.org/simplefin/claim/token123"
	setupToken := base64.StdEncoding.EncodeToString([]byte(claimURL))

	var gotMethod, gotURL string
	client := roundTripFunc(func(req *http.Request) (*http.Response, error) {
		gotMethod = req.Method
		gotURL = req.URL.String()
		return jsonResponse(200, testAccessURL+"\n"), nil
	})
	if err := simplefin.ClaimToken(context.Background(), client, setupToken, accessFile); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotURL != claimURL {
		t.Fatalf("claim request = %s %s", gotMethod, gotURL)
	}
	saved, err := os.ReadFile(accessFile)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(saved)) != testAccessURL {
		t.Fatalf("saved access = %q, want %q", string(saved), testAccessURL)
	}
	// Claiming again when the file already exists must fail without overwriting.
	if err := simplefin.ClaimToken(context.Background(), client, setupToken, accessFile); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Fatalf("expected already exists error, got %v", err)
	}
}
