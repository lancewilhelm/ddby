package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/httpapi"
)

func newTestServer(t *testing.T, accessURL string) *httpapi.Server {
	t.Helper()
	sqlDB, _, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })

	webFS := fstest.MapFS{
		"index.html":            {Data: []byte("<!doctype html><html><body>DDBY</body></html>")},
		"assets/app-abc123.js":  {Data: []byte("console.log('ddby')")},
		"assets/app-abc123.css": {Data: []byte("body{color:black}")},
	}

	return httpapi.New(httpapi.Options{
		DB:    sqlDB,
		WebFS: webFS,
		AccessURL: func() (string, error) {
			return accessURL, nil
		},
	})
}

func TestLANHostAllowedAndCrossOriginBlocked(t *testing.T) {
	srv := newTestServer(t, "")

	// Direct LAN hostname request with same-origin Origin succeeds.
	req := httptest.NewRequest(http.MethodGet, "http://unraid.local:3001/api/overview", nil)
	req.Host = "unraid.local:3001"
	req.Header.Set("Origin", "http://unraid.local:3001")
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("LAN same-origin status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", rec.Header().Get("Cache-Control"))
	}

	// Cross-origin request from another site is rejected.
	badReq := httptest.NewRequest(http.MethodPost, "http://unraid.local:3001/api/sync", nil)
	badReq.Host = "unraid.local:3001"
	badReq.Header.Set("Origin", "https://evil.example")
	badRec := httptest.NewRecorder()
	srv.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", badRec.Code)
	}

	// Cross-site Sec-Fetch-Site on mutating request without Origin is rejected.
	sfsReq := httptest.NewRequest(http.MethodPost, "http://unraid.local:3001/api/sync", nil)
	sfsReq.Host = "unraid.local:3001"
	sfsReq.Header.Set("Sec-Fetch-Site", "cross-site")
	sfsRec := httptest.NewRecorder()
	srv.ServeHTTP(sfsRec, sfsReq)
	if sfsRec.Code != http.StatusForbidden {
		t.Fatalf("cross-site Sec-Fetch-Site status = %d, want 403", sfsRec.Code)
	}
}

func TestOverviewManualAccountAndTransactionsAPI(t *testing.T) {
	srv := newTestServer(t, "")

	// Empty overview returns non-null JSON arrays.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/overview", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("overview status = %d", rec.Code)
	}
	var ov map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &ov); err != nil {
		t.Fatal(err)
	}
	if ov["configured"] != false {
		t.Fatalf("configured = %v, want false", ov["configured"])
	}
	if _, ok := ov["accounts"].([]any); !ok {
		t.Fatalf("accounts should be JSON array, got %T", ov["accounts"])
	}
	if _, ok := ov["imports"].([]any); !ok {
		t.Fatalf("imports should be JSON array, got %T", ov["imports"])
	}

	// Create manual account.
	body := `{"name":"Cash","institution":"Wallet","currency":"USD","balance":"250.00","accountType":"cash","included":true}`
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/manual-accounts", strings.NewReader(body)))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create manual status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil || !strings.HasPrefix(created.Key, "manual:") {
		t.Fatalf("unexpected created key: %q", created.Key)
	}

	// Attempting to edit manual account via account-settings is rejected.
	settingsBody, _ := json.Marshal(map[string]any{
		"accountKey":  created.Key,
		"accountType": "cash",
		"included":    true,
		"signMode":    "as_reported",
	})
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/account-settings", bytes.NewReader(settingsBody)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("manual via account-settings status = %d, want 400", rec.Code)
	}

	// Net worth history has the snapshot.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/net-worth-history", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"net_worth":"250"`) {
		t.Fatalf("net-worth-history = %d %s", rec.Code, rec.Body.String())
	}

	// Transactions returns empty array cleanly.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/transactions?search=coffee&direction=out&month=2026-11", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"transactions":[]`) {
		t.Fatalf("transactions = %d %s", rec.Code, rec.Body.String())
	}
}

func TestSPAStaticServingAndFallback(t *testing.T) {
	srv := newTestServer(t, "")

	// Client-side routes serve index.html with no-cache.
	for _, p := range []string{"/", "/accounts", "/transactions"} {
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "DDBY") {
			t.Fatalf("GET %s = %d %q", p, rec.Code, rec.Body.String())
		}
		if rec.Header().Get("Cache-Control") != "no-cache" {
			t.Fatalf("GET %s Cache-Control = %q", p, rec.Header().Get("Cache-Control"))
		}
	}

	// Hashed assets get immutable caching and explicit MIME types.
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/app-abc123.js", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("asset js = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Fatalf("asset Cache-Control = %q", rec.Header().Get("Cache-Control"))
	}

	// Missing static asset returns 404, not index.html.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/assets/missing.js", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing asset = %d, want 404", rec.Code)
	}

	// Unknown /api route returns JSON 404.
	rec = httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/nope", nil))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("missing api = %d %q", rec.Code, rec.Header().Get("Content-Type"))
	}
}
