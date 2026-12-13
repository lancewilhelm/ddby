package httpapi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/integrations"
)

func TestModelSettings(t *testing.T) {
	opts := Options{AIFile: filepath.Join(t.TempDir(), "private", "ai-settings.json")}
	s := New(opts)
	call := func(method, body, origin, media string, status int) string {
		t.Helper()
		path := "/api/settings"
		if method != "GET" {
			path += "/ai"
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", media)
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		result := rec.Body.String()
		if rec.Code != status || strings.Contains(result, "secret") || strings.Contains(result, "http://") {
			t.Fatalf("%d %s", rec.Code, result)
		}
		return result
	}
	const jsonType = "application/json"
	const cloud = `{"provider":"openai","model":"sample","key":"secret"}`
	if !strings.Contains(call("GET", "", "", "", 200), `"enabled":false`) {
		t.Fatal("expected off by default")
	}
	call("PUT", cloud, "https://other.test", jsonType, 403)
	call("PUT", cloud, "", "text/plain", 415)
	call("PUT", `{"provider":"other","model":"example"}`, "", jsonType, 400)
	call("PUT", `{"provider":"openai","model":"sample"}`, "", jsonType, 400)
	call("PUT", cloud, "", jsonType, 200)
	info, err := os.Stat(opts.AIFile)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("permissions: %v %v", info, err)
	}
	s = New(opts)
	call("GET", "", "", "", 200)
	if ai, p, err := s.modelConfig(); err != nil || p != "openai" || ai.Key != "secret" || ai.Model != "sample" || ai.URL != modelEndpoints[p] {
		t.Fatal("settings did not survive restart")
	}
	managed := opts
	managed.AI = integrations.AI{URL: "http://private", Model: "private", Key: "secret"}
	s = New(managed)
	if !strings.Contains(call("GET", "", "", "", 200), `"provider":"server"`) {
		t.Fatal("expected server configuration")
	}
	call("DELETE", "", "", jsonType, 409)
	call("PUT", cloud, "", jsonType, 409)
	s = New(opts)
	call("PUT", `{"provider":"ollama","model":"local","key":"secret"}`, "", jsonType, 200)
	if ai, p, err := s.modelConfig(); err != nil || p != "ollama" || ai.Key != "" || !ai.Enabled() {
		t.Fatal("expected local model without key")
	}
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("POST", "/api/assistant", strings.NewReader(`{"merchant":"Shop","provider":"openai"}`)))
	if rec.Code != 409 {
		t.Fatal("expected stale provider to block request")
	}
	call("DELETE", "", "", jsonType, 200)
	if _, err := os.Stat(opts.AIFile); !os.IsNotExist(err) {
		t.Fatal("expected removed file")
	}
}
