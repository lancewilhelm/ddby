package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/lancewilhelm/ddby/internal/integrations"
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
	call("finish", `{"callback":"http://127.0.0.1:1455/auth/callback?state=wrong&code=wrong"}`, 400)
	canceled := `{"callback":"` + origin + `/auth/callback?error=access_denied&state=` + u.Query().Get("state") + `"}`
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

func TestManualPlanCallback(t *testing.T) {
	s := New(Options{AIFile: filepath.Join(t.TempDir(), "ai.json")})
	const origin = "https://ddby.home"
	browser := strings.Repeat("a", 64)
	call := func(action, callback string, status int) string {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"callback": callback})
		r := httptest.NewRequest("POST", origin+"/api/settings/chatgpt/"+action, strings.NewReader(string(body)))
		r.Header.Set("X-DDBY-Browser", browser)
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != status || strings.Contains(w.Body.String(), "secret-code") {
			t.Fatal(w.Code, w.Body)
		}
		return w.Body.String()
	}
	var start struct{ URL, Redirect string }
	if err := json.Unmarshal([]byte(call("start", "", 200)), &start); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(start.URL)
	target, _ := url.Parse(start.Redirect)
	if target.Scheme != "http" || target.Hostname() != "127.0.0.1" || target.Port() == "" || target.Path != "/auth/callback" || u.Query().Get("redirect_uri") != start.Redirect {
		t.Fatal("bad manual redirect")
	}
	r := httptest.NewRequest("GET", origin, nil)
	r.Header.Set("X-DDBY-Browser", browser)
	path := s.planPath(r) + ".pending"
	raw, err := os.ReadFile(path)
	var attempt integrations.Attempt
	if err != nil || json.Unmarshal(raw, &attempt) != nil {
		t.Fatal("missing attempt")
	}
	suffix := "?state=" + u.Query().Get("state") + "&client_id=issued&code=secret-code%2Btest"
	valid := start.Redirect + suffix
	if params, ok := planCallback(valid, attempt); !ok || params.Get("code") != "secret-code+test" || params.Get("client_id") != "issued" {
		t.Fatal("valid callback failed")
	}
	for _, invalid := range []string{origin + suffix, start.Redirect + "/other" + suffix, valid + "#fragment", valid + "&code=extra", valid + "&state=extra", valid + "&error=denied", valid + "&client_id=other", strings.Replace(valid, attempt.State, "wrong", 1)} {
		if !strings.Contains(call("finish", invalid, 400), "complete callback") {
			t.Fatal("did not reject invalid callback before exchange")
		}
	}
	browser = strings.Repeat("b", 64)
	if !strings.Contains(call("finish", valid, 400), "expired") {
		t.Fatal("accepted callback from another browser")
	}
	browser = strings.Repeat("a", 64)
	attempt.Expiry = time.Now().Add(-time.Minute)
	if err := writePrivateJSON(path, attempt); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(call("finish", valid, 400), "expired") {
		t.Fatal("accepted expired callback")
	}
	call("cancel", "", 200)
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("pending sign-in remained after cancel")
	}
}

func TestChatGPTHostURN(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		name := "fresh"
		if legacy {
			name = "upgrade"
		}
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "chatgpt", "host")
			opts := Options{AIFile: filepath.Join(dir, "ai.json")}
			expected := ""
			if legacy {
				id := uuid.New()
				if err := writePrivateJSON(path, id.String()); err != nil {
					t.Fatal(err)
				}
				expected = id.URN()
			}
			for range 2 {
				r := httptest.NewRequest("POST", "https://ddby.home/api/settings/chatgpt/start", strings.NewReader("{}"))
				r.Header.Set("Origin", "https://ddby.home")
				r.Header.Set("X-DDBY-Browser", strings.Repeat("a", 64))
				w := httptest.NewRecorder()
				New(opts).ServeHTTP(w, r)
				var start struct{ URL string }
				if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &start) != nil {
					t.Fatal("start failed")
				}
				u, err := url.Parse(start.URL)
				if err != nil {
					t.Fatal("invalid authorization URL")
				}
				host := u.Query().Get("ext_agent_host_id")
				id, err := uuid.Parse(host)
				if err != nil || id.Version() != 4 || host != id.URN() {
					t.Fatal("ext_agent_host_id must be a UUIDv4 URN")
				}
				if expected != "" && host != expected {
					t.Fatal("host changed across upgrade or restart")
				}
				expected = host
				raw, err := os.ReadFile(path)
				var saved string
				if err != nil || json.Unmarshal(raw, &saved) != nil || saved != host {
					t.Fatal("host URN was not persisted")
				}
			}
		})
	}
}
