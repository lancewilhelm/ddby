package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/ledger"
	"github.com/lancewilhelm/ddby/internal/tastytrade"
)

type brokerTransport func(*http.Request) (*http.Response, error)

func (f brokerTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTastytradeLifecycle(t *testing.T) {
	ctx := t.Context()
	d, _, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, err = d.Exec(`INSERT INTO accounts VALUES ('a','Personal','Broker','USD','8',NULL,1),('b','IRA','Broker','USD','2',NULL,1),('c','Buying power','Broker','USD','999',NULL,1);
 INSERT INTO manual_accounts VALUES ('a'),('b');
 INSERT INTO account_settings VALUES ('a','investment',1,'as_reported',NULL),('b','investment',1,'as_reported',NULL),('c','investment',0,'as_reported',NULL);`)
	if err != nil {
		t.Fatal(err)
	}
	mode := ""
	transport := brokerTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.tastyworks.com" || r.UserAgent() != "ddby/1.0" {
			t.Fatal(r.URL)
		}
		status, body := 200, ""
		if r.URL.Path == "/oauth/token" {
			raw, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || !strings.Contains(string(raw), `"scope":"read"`) || r.Header.Get("Authorization") != "" {
				t.Fatal("invalid grant")
			}
			body = `{"access_token":"secret-token"}`
			if mode == "revoked" {
				status = 401
				body = "secret-token"
			}
		} else {
			if r.Method != "GET" || r.Header.Get("Authorization") != "Bearer secret-token" {
				t.Fatal("invalid request")
			}
			switch r.URL.RequestURI() {
			case "/customers/me/accounts":
				body = `{"data":{"items":[{"account":{"account-number":"XYZ12345","account-type-name":"Individual"}},{"account":{"account-number":"CLOSED001","is-closed":true}}]}}`
			case "/accounts/XYZ12345/balances?currency=USD":
				body = `{"data":{"account-number":"XYZ12345","currency":"USD","net-liquidating-value":"100.123","cash-available-to-withdraw":"10","cash-balance":"45","updated-at":"2026-06-08T01:10:30.928+00:00"}}`
				if mode == "history" {
					body = strings.ReplaceAll(strings.ReplaceAll(body, `"100.123"`, `"-5"`), `"10"`, "null")
				}
				if mode == "missing" {
					body = strings.ReplaceAll(body, "net-liquidating-value", "buying-power")
				}
			case "/accounts/XYZ12345/net-liq/history?time-back=1y":
				body = `{"data":{"items":[{"time":"2026-05-02T20:00:00Z","close":"90.10"},{"time":"2026-05-01T20:00:00Z","close":86.34}]}}`
				if mode == "history" {
					status = 503
				}
			default:
				t.Fatal(r.URL)
			}
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s := New(Options{DB: d, Tasty: tastytrade.Client{Secret: "secret", RefreshToken: "refresh", Transport: transport}})
	call := func(path, body string, status int) string {
		t.Helper()
		method := "POST"
		if strings.Contains(path, "?") {
			method = "GET"
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(method, "/api/"+path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		s.ServeHTTP(rec, req)
		value := rec.Body.String()
		if rec.Code != status || strings.Contains(value, "XYZ12345") || strings.Contains(value, "secret") {
			t.Fatalf("%s %d %s", path, rec.Code, value)
		}
		return value
	}
	// Existing connections must discover accounts before any manual match.
	mode = "missing"
	call("sync", "", 502)
	mode = ""
	call("tastytrade/sync", "", 200)
	call("sync", "", 200)
	rows, err := ledger.ListAccounts(ctx, d)
	if err != nil || len(rows) != 4 || ledger.CalculateNetWorth(rows).Unclassified != 1 || ledger.CalculateNetWorth(rows).Groups[0].NetWorth != "10" {
		t.Fatal(rows, err)
	}
	var preview []struct{ ID, Label, Net string }
	if json.Unmarshal([]byte(call("tastytrade/preview", "", 200)), &preview) != nil || len(preview) != 1 || preview[0].Net != "100.123" || !strings.HasSuffix(preview[0].Label, "2345") {
		t.Fatal(preview)
	}
	check := func(source, net string, warn bool) {
		t.Helper()
		accounts, err := ledger.ListAccounts(ctx, d)
		if err != nil || len(accounts) != 3 || ledger.CalculateNetWorth(accounts).Groups[0].NetWorth != net {
			t.Fatal(accounts, err)
		}
		for _, a := range accounts {
			if a.Key == "a" && (a.Source != source || (a.BrokerWarning != "") != warn || (net == "102.123" && (a.AvailableBalance == nil || *a.AvailableBalance != "10")) || (net == "-3" && a.AvailableBalance != nil)) {
				t.Fatal(a)
			}
		}
	}
	// Matching must consume the pending row without changing prior snapshots.
	link := `{"key":"a","id":"` + preview[0].ID + `"}`
	call("tastytrade/link", link, 200)
	check("tastytrade", "102.123", false)
	call("tastytrade/link", strings.Replace(link, `"a"`, `"b"`, 1), 409)
	if ok, _ := ledger.IsManualAccount(ctx, d, "b"); !ok {
		t.Fatal("duplicate link removed manual status")
	}
	call("sync", "", 200)
	for _, m := range []string{"revoked", "missing", "history"} {
		mode = m
		if mode == "history" {
			if !strings.Contains(call("sync", "", 200), "tastytrade") {
				t.Fatal("missing warning")
			}
		} else {
			call("sync", "", 502)
		}
		if mode != "history" {
			check("tastytrade", "102.123", true)
		}
	}
	check("tastytrade", "-3", true)
	history := call("tastytrade/history?key=a", "", 200)
	if strings.Count(history, "stamp") != 2 || !strings.Contains(history, "86.34") || strings.Index(history, "86.34") > strings.Index(history, "90.10") {
		t.Fatal(history)
	}
	mode = ""
	call("sync", "", 200)
	check("tastytrade", "102.123", false)
	// SimpleFIN failure must not block brokerage updates or spend its budget on them.
	s.accessURL = func() (string, error) { return "https://user:pass@example.com/simplefin", nil }
	s.httpClient = fakeClient(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 503, Body: io.NopCloser(strings.NewReader(""))}, nil
	})
	mode = "history"
	call("sync", "", 200)
	check("tastytrade", "-3", true)
	var requests int
	if err := d.QueryRow("SELECT count(*) FROM sync_requests").Scan(&requests); err != nil || requests != 1 {
		t.Fatal(requests, err)
	}
	// A revoked grant must not prevent a scheduled bank import.
	mode = "revoked"
	s.httpClient = fakeClient(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"accounts":[{"id":"tsp","name":"TSP","org":{"domain":"example.bank"},"currency":"USD","balance":"22","balance-date":100,"transactions":[]}]}`))}, nil
	})
	warnings, status, err := s.runImport(ctx, "scheduled")
	if err != nil || status != 200 || len(warnings) == 0 {
		t.Fatal(status, err, warnings)
	}
	var tsp string
	if err := d.QueryRow("SELECT balance FROM accounts WHERE name='TSP'").Scan(&tsp); err != nil || tsp != "22" {
		t.Fatal(tsp, err)
	}
	call("tastytrade/unlink", link, 200)
	if ok, _ := ledger.IsManualAccount(ctx, d, "a"); !ok {
		t.Fatal("unlink failed")
	}
	mode = ""
	call("tastytrade/sync", "", 200)
	if links, err := tastytrade.Links(ctx, d); err != nil || len(links) != 0 {
		t.Fatal("sync undid manual choice", links, err)
	}
	if call("tastytrade/history?key=a", "", 200) != "[]" {
		t.Fatal("unlinked history visible")
	}
}

func TestTastytradeReview(t *testing.T) {
	ctx := t.Context()
	d, _, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	transport := brokerTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.Path {
		case "/oauth/token":
			body = `{"access_token":"token"}`
		case "/customers/me/accounts":
			body = `{"data":{"items":[{"account":{"account-number":"ABC12345","account-type-name":"Individual"}},{"account":{"account-number":"XYZ98765","account-type-name":"IRA"}}]}}`
		case "/accounts/ABC12345/balances", "/accounts/XYZ98765/balances":
			body = `{"data":{"currency":"USD","account-number":"` + strings.Split(r.URL.Path, "/")[2] + `","net-liquidating-value":"200","updated-at":"2026-06-08T01:10:30Z"}}`
		case "/accounts/ABC12345/net-liq/history", "/accounts/XYZ98765/net-liq/history":
			body = `{"data":{"items":[{"time":"2026-05-01","close":"100"}]}}`
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s := New(Options{DB: d, Tasty: tastytrade.Client{Secret: "secret", RefreshToken: "refresh", Transport: transport}})
	syncAccounts := func() []ledger.Account {
		t.Helper()
		if warnings, status, err := s.runImport(ctx, "scheduled"); err != nil || status != 200 || len(warnings) > 0 {
			t.Fatal(warnings, status, err)
		}
		a, err := ledger.ListAccounts(ctx, d)
		if err != nil || len(a) != 2 {
			t.Fatal(a, err)
		}
		return a
	}
	a := syncAccounts()
	if n := ledger.CalculateNetWorth(a); n.Unclassified != 2 || n.Included != 0 {
		t.Fatal(n)
	}
	for i, account := range a {
		if account.Source != "tastytrade" || !account.Included || account.AccountType != "unclassified" || !strings.Contains(account.Name, "••••") {
			t.Fatal(account)
		}
		body, _ := json.Marshal(map[string]any{"accountKey": account.Key, "accountType": "investment", "included": i == 0, "signMode": "as_reported"})
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/account-settings", strings.NewReader(string(body))))
		if rec.Code != 200 {
			t.Fatal(rec.Body)
		}
	}
	after := syncAccounts()
	if after[0].Key != a[0].Key || after[1].Key != a[1].Key || !after[0].Included || after[1].Included {
		t.Fatal(after)
	}
	if n := ledger.CalculateNetWorth(after); n.Unclassified != 0 || n.Included != 1 || n.Excluded != 1 || n.Groups[0].NetWorth != "200" {
		t.Fatal(n)
	}
}
