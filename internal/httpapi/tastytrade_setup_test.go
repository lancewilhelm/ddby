package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/tastytrade"
)

func TestTastytradeBrowserSetup(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	file := filepath.Join(t.TempDir(), "private", "tastytrade-access")
	const body = `{"clientSecret":" secret-value ","refreshToken":"refresh-value"}`
	calls := 0
	valid := false
	broker := tastytrade.Client{Transport: brokerTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		status, data := 200, `{"access_token":"private-access"}`
		if r.URL.Path == "/customers/me/accounts" {
			if !valid {
				status, data = 403, body
			} else {
				data = `{"data":{"items":[]}}`
			}
		} else if r.URL.Path != "/oauth/token" {
			t.Fatal("unexpected request")
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	server := func(client tastytrade.Client) *Server { return New(Options{DB: d, TastyFile: file, Tasty: client}) }
	srv := server(broker)
	request := func(method, path, origin, media, input string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "http://ddby.test/api/"+path, strings.NewReader(input))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", media)
		rec := httptest.NewRecorder()
		srv.ServeHTTP(rec, req)
		if rec.Code != status || rec.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("status %d, want %d", rec.Code, status)
		}
		for _, private := range []string{"secret-value", "refresh-value", "private-access", file} {
			if strings.Contains(rec.Body.String(), private) {
				t.Fatal("private information returned")
			}
		}
		return rec.Body.String()
	}
	const local = "http://ddby.test"
	const media = "application/json"
	const path = "tastytrade/setup"
	request("POST", path, "https://elsewhere.test", media, body, 403)
	request("POST", path, local, "text/plain", body, 415)
	request("POST", path, local, media, "{}", 400)
	srv = server(tastytrade.Client{Secret: "env", RefreshToken: "token"})
	request("POST", path, local, media, body, 409)
	if calls != 0 {
		t.Fatal("unexpected verification")
	}
	srv = server(broker)
	request("POST", path, local, media, body, 502)
	if _, err = os.Stat(file); !os.IsNotExist(err) {
		t.Fatal("saved rejected credentials")
	}
	valid = true
	request("POST", path, local, media, body, 200)
	info, err := os.Stat(file)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("expected private credential file")
	}
	for range 2 {
		if !strings.Contains(request("GET", "overview", local, media, "", 200), `"tastytrade":true`) {
			t.Fatal("connection not active")
		}
		request("POST", "tastytrade/preview", local, media, "", 200)
		srv = server(broker)
	}
	before := calls
	request("POST", path, local, media, strings.ReplaceAll(body, "secret-value", "replacement"), 409)
	loaded, err := broker.WithFile(file)
	if err != nil || loaded.Secret != "secret-value" || loaded.RefreshToken != "refresh-value" || calls != before {
		t.Fatal("existing grant changed")
	}
}
