package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/mcpserver"
)

func TestAgentAccess(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	opts := Options{DB: d, MCP: mcpserver.HTTP(mcpserver.New(d, "test")), MCPFile: filepath.Join(t.TempDir(), "private", "mcp-token")}
	s := New(opts)
	const media = "application/json"
	change := func(method, body, origin, media string, status int) string {
		t.Helper()
		req := httptest.NewRequest(method, "http://ddby.test/api/settings/agents", strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", media)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		if rec.Code != status {
			t.Fatalf("%s: status %d, want %d: %s", method, rec.Code, status, rec.Body)
		}
		var result struct{ Token string }
		if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
			t.Fatal(err)
		}
		return result.Token
	}
	settings := func(want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/settings", nil))
		if !strings.Contains(rec.Body.String(), want) || strings.Contains(rec.Body.String(), "ddby_") {
			t.Fatalf("want %s in %s", want, rec.Body)
		}
	}
	// Agents arrive over a real connection. A proxy on the same computer keeps
	// the public host name, so the endpoint must accept one on loopback.
	connect := func(authorization string, status int) {
		t.Helper()
		srv := httptest.NewServer(s)
		defer srv.Close()
		req, _ := http.NewRequest("POST", srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`))
		req.Host = "ddby.example.test"
		req.Header.Set("Content-Type", media)
		req.Header.Set("Accept", "application/json, text/event-stream")
		req.Header.Set("Authorization", authorization)
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != status {
			t.Fatalf("MCP status %d, want %d", res.StatusCode, status)
		}
	}

	settings(`"source":""`)
	connect("", 404)
	change("POST", "{}", "https://elsewhere.test", media, 403)
	change("POST", "{}", "", "text/plain", 415)
	connect("", 404)

	first := change("POST", "{}", "", media, 200)
	settings(`"source":"browser"`)
	info, err := os.Stat(opts.MCPFile)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v %v", info, err)
	}
	if raw, _ := os.ReadFile(opts.MCPFile); strings.Contains(string(raw), first) {
		t.Fatal("stored the token itself")
	}
	connect("Bearer "+first, 200)
	for _, wrong := range []string{"", "Bearer ", "Bearer wrong", first} {
		connect(wrong, 401)
	}

	change("POST", "{}", "", media, 409)
	connect("Bearer "+first, 200)
	second := change("POST", `{"replace":true}`, "", media, 200)
	connect("Bearer "+first, 401)
	s = New(opts)
	connect("Bearer "+second, 200)

	managed := opts
	managed.MCPToken = strings.Repeat("x", 32)
	s = New(managed)
	settings(`"source":"server"`)
	connect("Bearer "+second, 401)
	connect("Bearer "+managed.MCPToken, 200)
	change("POST", `{"replace":true}`, "", media, 409)
	change("DELETE", "{}", "", media, 409)

	s = New(opts)
	change("DELETE", "{}", "", media, 200)
	settings(`"source":""`)
	connect("Bearer "+second, 404)

	if err := os.WriteFile(opts.MCPFile, []byte("damaged"), 0600); err != nil {
		t.Fatal(err)
	}
	settings(`"error":true`)
	connect("Bearer "+second, 503)
	connect("Bearer "+change("POST", "{}", "", media, 200), 200)
}
