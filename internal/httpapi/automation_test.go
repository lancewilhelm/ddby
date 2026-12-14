package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/ledger"
	"github.com/lancewilhelm/ddby/internal/simplefin"
)

type fakeClient func(*http.Request) (*http.Response, error)

func (f fakeClient) Do(r *http.Request) (*http.Response, error) { return f(r) }

func TestImportBudgetAndActivity(t *testing.T) {
	ctx := t.Context()
	d, _, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	calls := 0
	client := fakeClient(func(r *http.Request) (*http.Response, error) {
		calls++
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"errors":["One failed"],"accounts":[{"id":"a","name":"Checking","org":{"domain":"example.bank"},"currency":"USD","balance":"10","balance-date":100,"transactions":[]}]}`))}, nil
	})
	s := New(Options{DB: d, HTTPClient: client, AccessURL: func() (string, error) { return "https://user:pass@example.com/simplefin", nil }})
	s.syncIfDue(ctx, time.Hour)
	if calls != 1 {
		t.Fatal(calls)
	}
	var status int

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/activity", nil))
	if !strings.Contains(rec.Body.String(), `"status":"partial"`) || strings.Contains(rec.Body.String(), `"refreshed":{}`) {
		t.Fatal(rec.Body)
	}
	for range 23 {
		if _, err := d.Exec("INSERT INTO sync_requests VALUES (?)", time.Now().Unix()); err != nil {
			t.Fatal(err)
		}
	}
	_, status, err = s.runImport(ctx, "sync")
	if status != 429 || err == nil || calls != 1 {
		t.Fatal(status, calls, err)
	}
	if _, err = d.Exec("UPDATE sync_requests SET requested=0"); err != nil {
		t.Fatal(err)
	}
	_, status, err = s.runImport(ctx, "sync")
	if err != nil || status != 200 || calls != 2 {
		t.Fatal(status, calls, err)
	}
	// A fresh scheduler must respect the sync that just finished.
	s.syncIfDue(ctx, time.Hour)
	if calls != 2 {
		t.Fatal(calls)
	}
}
func TestExports(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err = d.Exec(`INSERT INTO accounts VALUES ('a','Bank','Demo','USD','1',NULL,1);
 WITH RECURSIVE numbers(x) AS (VALUES(1) UNION ALL SELECT x+1 FROM numbers WHERE x<55)
 INSERT INTO transactions SELECT 'a',x,1,NULL,'-3.20','=SUM(1)',0 FROM numbers;
 INSERT INTO transactions VALUES ('a','skip',1,NULL,'2','Skip',0)`); err != nil {
		t.Fatal(err)
	}
	s := New(Options{DB: d})
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/transactions.csv?direction=out&offset=50", nil))
	if rec.Code != 200 || strings.Count(rec.Body.String(), "'=SUM(1)") != 55 || strings.Contains(rec.Body.String(), "Skip") {
		t.Fatal(rec.Code, rec.Body)
	}
}

func TestPartialHistoryPreviewAndRetry(t *testing.T) {
	ctx := t.Context()
	d, _, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	var requested simplefin.HistoryRange
	var calls int
	partial := true
	client := fakeClient(func(r *http.Request) (*http.Response, error) {
		calls++
		q := r.URL.Query()
		requested.Start, _ = strconv.ParseInt(q.Get("start-date"), 10, 64)
		requested.End, _ = strconv.ParseInt(q.Get("end-date"), 10, 64)
		if calls > 1 && q.Get("pending") != "" {
			t.Fatal("history requested pending transactions")
		}
		warnings := "[]"
		if partial {
			warnings = `["Other bank offline"]`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"errors":` + warnings + `,"accounts":[{"id":"a","name":"Checking","org":{"domain":"example.bank"},"currency":"USD","balance":"10","balance-date":100,"transactions":[{"id":"t","posted":100,"amount":"-2","description":"Coffee"}]}]}`))}, nil
	})
	s := New(Options{DB: d, HTTPClient: client, AccessURL: func() (string, error) { return "https://user:pass@example.com/simplefin", nil }})
	call := func(method, path string, want int) []byte {
		t.Helper()
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(method, "/api/"+path, nil))
		if rec.Code != want {
			t.Fatalf("%s: %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.Bytes()
	}
	type overview struct {
		NextHistory      *simplefin.HistoryRange
		Imports          []ledger.ImportRecord
		TransactionCount int
	}
	load := func() overview {
		t.Helper()
		var o overview
		if err := json.Unmarshal(call("GET", "overview", 200), &o); err != nil {
			t.Fatal(err)
		}
		return o
	}
	if load().NextHistory != nil {
		t.Fatal("preview before sync")
	}
	call("POST", "sync", 200)
	first := load()
	if len(first.Imports) != 1 || first.Imports[0].RetryID == 0 || first.NextHistory == nil || first.NextHistory.Start != simplefin.MonthBefore(requested.Start) || first.NextHistory.End != requested.Start+5*86400 {
		t.Fatal(first)
	}
	call("POST", "history", 200)
	second := load()
	if requested != *first.NextHistory || len(second.Imports) != 2 || second.NextHistory == nil || second.NextHistory.Start >= requested.Start || second.Imports[1].RetryID == 0 {
		t.Fatal(requested, second)
	}
	retry := "history?retry=" + strconv.FormatInt(second.Imports[1].RetryID, 10)
	call("POST", retry, 200)
	if requested != *first.NextHistory || len(load().Imports) != 2 {
		t.Fatal("retry changed dates or duplicated a range")
	}
	partial = false
	call("POST", retry, 200)
	final := load()
	if requested != *first.NextHistory || *final.NextHistory != *second.NextHistory || len(final.Imports) != 2 || final.Imports[1].RetryID != 0 || final.Imports[0].RetryID == 0 || final.TransactionCount != 1 {
		t.Fatal(final)
	}
	call("POST", retry, 409)
	call("POST", "history?retry=bad", 400)
	if calls != 4 {
		t.Fatal(calls)
	}
}
