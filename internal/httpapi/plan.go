package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/lancewilhelm/ddby/internal/integrations"
	"golang.org/x/oauth2"
)

// A browser holds a random DDBY capability, never an OpenAI credential.
// Keep the existing host and port binding for previously paired browsers.
func (s *Server) planPath(r *http.Request) string {
	secret := r.Header.Get("X-DDBY-Browser")
	if r.Host == "" || s.aiFile == "" || len(secret) != 64 {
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
		id := uuid.New().URN()
		return id, writePrivateJSON(path, id)
	}
	if err != nil {
		return "", err
	}
	var id string
	if json.Unmarshal(raw, &id) != nil {
		return "", errors.New("invalid host ID")
	}
	host, err := uuid.Parse(id)
	if err != nil || host.Version() != 4 {
		return "", errors.New("invalid host ID")
	}
	// Earlier versions stored a bare UUID. Preserve the installation's identity.
	if urn := host.URN(); id != urn {
		return urn, writePrivateJSON(path, urn)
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

// Only a dashboard served at the exact loopback address can receive
// the redirect directly. For remote dashboards, minimize collisions with
// local listeners by choosing a fresh port from the dynamic range.
func planRedirect(origin string) string {
	u, err := url.Parse(origin)
	if err == nil && u.Scheme == "http" && u.Hostname() == "127.0.0.1" && origin == "http://"+u.Host {
		return origin + "/auth/callback"
	}
	var b [2]byte
	rand.Read(b[:])
	return fmt.Sprintf("http://127.0.0.1:%d/auth/callback", 49152+int(binary.BigEndian.Uint16(b[:]))%16384)
}

// Parse only the exact redirect issued for this attempt. Never navigate to
// or fetch a pasted URL. Reject duplicate or conflicting OAuth parameters.
func planCallback(raw string, a integrations.Attempt) (url.Values, bool) {
	base, query, ok := strings.Cut(strings.TrimSpace(raw), "?")
	if !ok || base != a.Redirect || strings.Contains(query, "#") {
		return nil, false
	}
	params, err := url.ParseQuery(query)
	if err != nil || a.State == "" || params.Get("state") != a.State {
		return nil, false
	}
	for _, key := range []string{"state", "code", "client_id", "error"} {
		if len(params[key]) > 1 {
			return nil, false
		}
	}
	if params.Has("error") == params.Has("code") || (params.Has("code") && params.Get("code") == "") {
		return nil, false
	}
	return params, true
}

func (s *Server) planAction(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, msg string) { writeJSON(w, status, map[string]string{"error": msg}) }
	path := s.planPath(r)
	// wrapAPI validates the origin against the dashboard and any trusted proxy.
	origin := r.Header.Get("Origin")
	if path == "" || origin == "" {
		fail(403, "Start sign-in from Settings in this browser.")
		return
	}
	var input struct{ Callback, Model string }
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
		a := integrations.Attempt{State: oauth2.GenerateVerifier(), Nonce: oauth2.GenerateVerifier(), Verifier: oauth2.GenerateVerifier(), Expiry: time.Now().Add(10 * time.Minute), Redirect: planRedirect(origin)}
		if writePrivateJSON(path+".pending", a) != nil {
			fail(500, "Could not save the sign-in attempt.")
			return
		}
		writeJSON(w, 200, map[string]string{"url": a.Authorize(id, p.Grant.Client), "redirect": a.Redirect})
		return
	case "finish":
		raw, err := os.ReadFile(path + ".pending")
		var a integrations.Attempt
		if err != nil || json.Unmarshal(raw, &a) != nil || time.Now().After(a.Expiry) {
			fail(400, "Sign-in expired or did not match this browser. Try again.")
			return
		}
		params, valid := planCallback(input.Callback, a)
		if !valid {
			fail(400, "Paste the complete callback URL from the latest sign-in tab for this browser.")
			return
		}
		if os.Remove(path+".pending") != nil {
			fail(500, "Could not complete sign-in. Start again.")
			return
		}
		if params.Has("error") {
			fail(400, "ChatGPT sign-in was canceled.")
			return
		}
		g, err := a.Exchange(ctx, p.Grant, params.Get("client_id"), params.Get("code"))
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
	case "cancel", "disconnect":
		if err := os.Remove(path + ".pending"); err != nil && !errors.Is(err, os.ErrNotExist) {
			fail(500, "Could not cancel pending sign-in.")
			return
		}
		if r.PathValue("action") == "cancel" {
			writeJSON(w, 200, s.planStatus(r))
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
	return s.reviewModelAt(r.Context(), s.planPath(r), invoke)
}

func (s *Server) reviewModelAt(ctx context.Context, path string, invoke bool) (integrations.AI, string, error) {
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
				if err := p.renew(ctx, path); err != nil {
					return integrations.AI{}, "chatgpt", err
				}
			}
			return integrations.AI{URL: integrations.Responses, Key: p.Grant.Access, Model: p.Model}, "chatgpt", nil
		}
	}
	return s.modelConfig()
}
