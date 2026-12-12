package integrations

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/lancewilhelm/ddby/internal/db"
)

func TestDeliveryChannelsAndRetries(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	hits := make(chan string, 10)
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "Week of 2026-11-30") {
			t.Error(string(raw))
		}
		if r.URL.Path == "/ntfy" {
			if r.Header.Get("Authorization") != "Bearer demo" || !strings.HasPrefix(r.Header.Get("Content-Type"), "text/plain") {
				t.Error("ntfy request")
			}
		} else {
			var body map[string]any
			if json.Unmarshal(raw, &body) != nil || r.Header.Get("Authorization") != "" {
				t.Error("bad payload")
			}
			if r.URL.Path == "/discord" && body["content"] == nil || r.URL.Path == "/webhook" && body["message"] == nil {
				t.Error(body)
			}
		}
		hits <- r.URL.Path
	}))
	defer endpoint.Close()
	t.Setenv("DDBY_NTFY_TOKEN", "demo")
	channels := map[string]Delivery{}
	for _, kind := range []string{"webhook", "discord", "ntfy"} {
		channels[kind] = post(kind, endpoint.URL+"/"+kind)
	}
	attempts := 0
	channels["email"] = func(context.Context, string) error {
		attempts++
		if attempts == 1 {
			return errors.New("temporary")
		}
		return nil
	}
	for range 3 {
		if err := Deliver(t.Context(), d, channels, time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC), false); err != nil {
			t.Fatal(err)
		}
	}
	if len(hits) != 3 || attempts != 2 {
		t.Fatal(len(hits), attempts)
	}
}

func TestModelAdapters(t *testing.T) {
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Error(err)
			return
		}
		if r.Header.Get("Authorization") != "Bearer test" || payload["model"] != "local" || payload["stream"] != false {
			t.Error(payload)
		}
		if r.URL.Path == "/api/chat" {
			if payload["format"] == nil {
				t.Error("expected constrained output")
			}
			io.WriteString(w, `{"message":{"content":"Dining"}}`)
		} else {
			io.WriteString(w, `{"choices":[{"message":{"content":"Dining"}}]}`)
		}
	}))
	defer endpoint.Close()
	for _, path := range []string{"/api/chat", "/v1/chat/completions"} {
		ai := AI{URL: endpoint.URL + path, Model: "local", Key: "test"}
		answer, err := ai.Complete(t.Context(), "classify", map[string]string{"merchant": "Cafe"}, []string{"Dining"})
		if err != nil || answer != "Dining" {
			t.Fatal(answer, err)
		}
	}
}
