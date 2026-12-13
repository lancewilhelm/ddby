package httpapi

import (
	"encoding/json"
	"github.com/lancewilhelm/ddby/internal/integrations"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPlanBrowserIsolation(t *testing.T) {
	s := New(Options{AIFile: filepath.Join(t.TempDir(), "ai.json"), AI: integrations.AI{URL: "https://shared.example", Model: "shared"}})
	const origin = "http://127.0.0.1:1455"
	browser := strings.Repeat("a", 64)
	call := func(action, body string, status int) string {
		t.Helper()
		r := httptest.NewRequest("POST", origin+"/api/settings/chatgpt/"+action, strings.NewReader(body))
		r.Header.Set("X-DDBY-Browser", browser)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "credential") {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.String()
	}
	var start struct{ URL string }
	if err := json.Unmarshal([]byte(call("start", "{}", 200)), &start); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(start.URL)
	if u.Query().Get("redirect_uri") != origin+"/auth/callback" {
		t.Fatal("bad callback")
	}
	call("finish", `{"state":"wrong"}`, 400)
	canceled := `{"state":"` + u.Query().Get("state") + `"}`
	if !strings.Contains(call("finish", canceled, 400), "canceled") {
		t.Fatal("valid attempt lost")
	}
	if !strings.Contains(call("finish", canceled, 400), "expired") {
		t.Fatal("replayed attempt")
	}
	r := httptest.NewRequest("GET", origin+"/api/settings", nil)
	r.Header.Set("X-DDBY-Browser", browser)
	record := planRecord{Grant: integrations.Grant{Access: "credential", Refresh: "credential", Expiry: time.Now().Add(time.Hour)}, Models: []integrations.Model{{Slug: "visible"}}}
	if err := writePrivateJSON(s.planPath(r), record); err != nil {
		t.Fatal(err)
	}
	call("select", `{"model":"hidden"}`, 400)
	call("select", `{"model":"visible"}`, 200)
	if ai, p, err := s.reviewModel(r, true); err != nil || ai.Key != "credential" || p != "chatgpt" {
		t.Fatal("missing plan")
	}
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if strings.Contains(w.Body.String(), "credential") {
		t.Fatal("leaked token")
	}
	r.Header.Set("X-DDBY-Browser", strings.Repeat("b", 64))
	if _, p, _ := s.reviewModel(r, true); p != "server" {
		t.Fatal("shared plan between browsers")
	}
	browser = ""
	call("start", "{}", 403)
}
