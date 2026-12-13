package httpapi

import (
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/simplefin"
)

func TestBrowserSetup(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	file := filepath.Join(t.TempDir(), "data", "simplefin-access")
	const claim = "https://beta-bridge.simplefin.org/simplefin/claim/secret-claim"
	const access = "https://demo:secret-access@beta-bridge.simplefin.org/simplefin"
	token := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	calls := 0
	var result string
	client := fakeClient(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.String() != claim {
			t.Error("unexpected provider request")
		}
		if result == "" {
			return nil, errors.New("transport failure " + claim)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(result))}, nil
	})
	server := func(env string) *Server {
		return New(Options{DB: d, AccessFile: file, HTTPClient: client, AccessURL: func() (string, error) { return simplefin.AccessURL(env, file) }})
	}
	srv := server("")
	submit := func(origin, content, value string, status int) {
		t.Helper()
		req := httptest.NewRequest("POST", "http://ddby.test/api/simplefin/setup", strings.NewReader(`{"token":"`+value+`"}`))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", content)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d, want %d", rec.Code, status)
		}
		for _, s := range []string{token(claim), "secret-claim", "secret-access", file} {
			if strings.Contains(rec.Body.String(), s) {
				t.Fatal("credential or private path exposed")
			}
		}
	}
	const local = "http://ddby.test"
	const jsonType = "application/json"
	submit("https://other.example", jsonType, token(claim), 403)
	submit(local, "text/plain", token(claim), 415)
	submit(local, jsonType, "bad", 400)
	for _, url := range []string{"https://other.example/simplefin/claim/x", "https://bridge.simplefin.org:8888/simplefin/claim/x", "https://bridge.simplefin.org/other", "https://bridge.simplefin.org/simplefin/claim/..", "https://bridge.simplefin.org/simplefin/claim/x?y", "http://bridge.simplefin.org/simplefin/claim/x"} {
		submit(local, jsonType, token(url), 400)
	}
	srv = server(access)
	submit(local, jsonType, token(claim), 409)
	srv = server("")
	if calls != 0 {
		t.Fatal("provider called before validation")
	}
	submit(local, jsonType, token(claim), 502)
	result = "https://demo:secret-access@other.example/simplefin"
	submit(local, jsonType, token(claim), 502)
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("failed setup left a file")
	}
	result = access
	submit(local, jsonType, token(claim), 200)
	stat, err := os.Stat(file)
	if err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("access file permissions")
	}
	srv = server("")
	submit(local, jsonType, token(claim), 409)
	if calls != 3 {
		t.Fatal("existing connection was claimed again")
	}
	rec := httptest.NewRecorder()
	srv.ServeHTTP(rec, httptest.NewRequest("GET", "/api/overview", nil))
	if !strings.Contains(rec.Body.String(), `"configured":true`) || strings.Contains(rec.Body.String(), "secret-") {
		t.Fatal("connection status after restart")
	}
}

func TestSetupReservesDestinationBeforeClaim(t *testing.T) {
	file := filepath.Join(t.TempDir(), "access")
	token := base64.StdEncoding.EncodeToString([]byte("https://bridge.simplefin.org/simplefin/claim/demo"))
	calls := 0
	var client fakeClient
	client = func(r *http.Request) (*http.Response, error) {
		calls++
		if calls > 1 {
			t.Fatal("second claim consumed a token")
		}
		if err := simplefin.ClaimBridgeToken(r.Context(), client, token, file); !errors.Is(err, simplefin.ErrConfigured) {
			t.Fatal("second request was not blocked")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("https://demo:test@bridge.simplefin.org/simplefin"))}, nil
	}
	if err := simplefin.ClaimBridgeToken(t.Context(), client, token, file); err != nil {
		t.Fatal(err)
	}
	if err := simplefin.ClaimBridgeToken(t.Context(), client, token, filepath.Join(file, "invalid")); !errors.Is(err, simplefin.ErrStorage) || calls != 1 {
		t.Fatal("unwritable destination must not consume the token")
	}
}
