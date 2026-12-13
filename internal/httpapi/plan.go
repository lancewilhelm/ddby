package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/lancewilhelm/ddby/internal/integrations"
	"golang.org/x/oauth2"
)

// A browser holds a random DDBY capability, never an OpenAI credential.
// Bind each record to the loopback origin (including its forwarded port).
func (s *Server) planPath(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.Host)
	secret := r.Header.Get("X-DDBY-Browser")
	if err != nil || host != "127.0.0.1" || r.TLS != nil || s.aiFile == "" || len(secret) != 64 {
		return ""
	}
	digest := sha256.Sum256([]byte(r.Host + "/" + secret))
	return filepath.Join(filepath.Dir(s.aiFile), "chatgpt", fmt.Sprintf("%x.json", digest))
}

type planRecord struct {
	Grant  integrations.Grant
	Model  string
	Models []integrations.Model
}

func loadPlan(path string) (planRecord, error) {
	var p planRecord
	if path == "" {
		return p, nil
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return p, err
	}
	err = json.Unmarshal(raw, &p)
	return p, err
}

func (s *Server) planStatus(r *http.Request) map[string]any {
	p, err := loadPlan(s.planPath(r))
	return map[string]any{"connected": p.Grant.Refresh != "", "email": p.Grant.Email, "model": p.Model, "models": p.Models, "error": err != nil, "registered": p.Grant.Client != ""}
}

func (s *Server) hostID() (string, error) {
	s.aiMu.Lock()
	defer s.aiMu.Unlock()
	path := filepath.Join(filepath.Dir(s.aiFile), "chatgpt", "host")
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		id := uuid.NewString()
		return id, writePrivateJSON(path, id)
	}
	if err != nil {
		return "", err
	}
	var id string
	if json.Unmarshal(raw, &id) != nil || uuid.Validate(id) != nil {
		return "", errors.New("invalid host ID")
	}
	return id, nil
}

// Serialize refresh and credential changes for a single browser only.
func (s *Server) planLock(path string) func() {
	mu := &s.planLocks[sha256.Sum256([]byte(path))[0]]
	mu.Lock()
	return mu.Unlock
}

func (p *planRecord) renew(ctx context.Context, path string) error {
	if p.Grant.Refresh == "" {
		return integrations.ErrGrant
	}
	if time.Until(p.Grant.Expiry) > time.Minute {
		return nil
	}
	g, err := p.Grant.Renew(ctx)
	if errors.Is(err, integrations.ErrGrant) {
		p.Grant.Access, p.Grant.Refresh = "", ""
		if e := writePrivateJSON(path, p); e != nil {
			return e
		}
	}
	if err != nil {
		return err
	}
	p.Grant = g
	return writePrivateJSON(path, p)
}

func (s *Server) planAction(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, msg string) { writeJSON(w, status, map[string]string{"error": msg}) }
	path := s.planPath(r)
	if path == "" || r.Header.Get("Origin") != "http://"+r.Host {
		fail(403, "Open DDBY at its 127.0.0.1 address in this browser.")
		return
	}
	var input struct{ State, Code, Client, Model string }
	if !decodeJSONBody(w, r, &input) {
		return
	}
	defer s.planLock(path)()
	p, err := loadPlan(path)
	if err != nil {
		fail(500, "Check ChatGPT storage on the server.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	switch r.PathValue("action") {
	case "start":
		id, err := s.hostID()
		if err != nil {
			fail(500, "Could not prepare ChatGPT storage.")
			return
		}
		a := integrations.Attempt{State: oauth2.GenerateVerifier(), Nonce: oauth2.GenerateVerifier(), Verifier: oauth2.GenerateVerifier(), Expiry: time.Now().Add(10 * time.Minute), Redirect: "http://" + r.Host + "/auth/callback"}
		if writePrivateJSON(path+".pending", a) != nil {
			fail(500, "Could not save the sign-in attempt.")
			return
		}
		writeJSON(w, 200, map[string]string{"url": a.Authorize(id, p.Grant.Client)})
		return
	case "finish":
		raw, err := os.ReadFile(path + ".pending")
		var a integrations.Attempt
		if err != nil || json.Unmarshal(raw, &a) != nil || a.State == "" || a.State != input.State || time.Now().After(a.Expiry) || os.Remove(path+".pending") != nil {
			fail(400, "Sign-in expired or did not match this browser. Try again.")
			return
		}
		if input.Code == "" {
			fail(400, "ChatGPT sign-in was canceled.")
			return
		}
		g, err := a.Exchange(ctx, p.Grant, input.Client, input.Code)
		if err != nil {
			fail(400, "Could not verify ChatGPT access. Sign in again and allow plan usage.")
			return
		}
		p = planRecord{Grant: g}
	case "models":
		if err := p.renew(ctx, path); err != nil {
			fail(502, "Could not renew ChatGPT access. Try again or reconnect.")
			return
		}
		models, err := p.Grant.Models(ctx)
		if err != nil {
			fail(502, "Could not load available models. Retry or reconnect ChatGPT.")
			return
		}
		p.Models = models

	case "select":
		if p.Grant.Refresh == "" || !p.hasModel(input.Model) {
			fail(400, "Choose an available ChatGPT model.")
			return
		}
		p.Model = input.Model
	case "disconnect":
		if err := os.Remove(path + ".pending"); err != nil && !errors.Is(err, os.ErrNotExist) {
			fail(500, "Could not cancel pending sign-in.")
			return
		}
		revoked := p.Grant.Revoke(ctx)
		p = planRecord{Grant: integrations.Grant{Subject: p.Grant.Subject, Client: p.Grant.Client}}
		if writePrivateJSON(path, p) != nil {
			fail(500, "Could not clear local credentials. Revoke access in ChatGPT.")
			return
		}
		writeJSON(w, 200, map[string]bool{"revoked": revoked})
		return
	default:
		fail(404, "Unknown action.")
		return
	}
	if writePrivateJSON(path, p) != nil {
		fail(500, "Could not save ChatGPT settings.")
		return
	}
	writeJSON(w, 200, s.planStatus(r))
}

func (p planRecord) hasModel(slug string) bool {
	return slug != "" && slices.ContainsFunc(p.Models, func(m integrations.Model) bool { return m.Slug == slug })
}

func (s *Server) reviewModel(r *http.Request, invoke bool) (integrations.AI, string, error) {
	path := s.planPath(r)
	if path != "" {
		defer s.planLock(path)()
		p, err := loadPlan(path)
		if err != nil {
			return integrations.AI{}, "chatgpt", err
		}
		if p.Grant.Refresh != "" || p.Model != "" {
			if p.Grant.Refresh == "" || !p.hasModel(p.Model) {
				return integrations.AI{}, "chatgpt", integrations.ErrGrant
			}
			if invoke {
				if err := p.renew(r.Context(), path); err != nil {
					return integrations.AI{}, "chatgpt", err
				}
			}
			return integrations.AI{URL: integrations.Responses, Key: p.Grant.Access, Model: p.Model}, "chatgpt", nil
		}
	}
	return s.modelConfig()
}
