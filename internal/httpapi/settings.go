package httpapi

import (
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/lancewilhelm/ddby/internal/integrations"
	"github.com/lancewilhelm/ddby/internal/ledger"
)

// Browser settings select known destinations. Custom endpoints and credentials
// supplied by the operator cannot be redirected from the dashboard.
var modelEndpoints = map[string]string{
	"claude": integrations.Claude,
	"ollama": "http://127.0.0.1:11434/api/chat",
	"openai": "https://api.openai.com/v1/chat/completions",
}

type modelSettings struct {
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Key      string `json:"key,omitempty"`
}

// Read the file on demand so updates take effect without restarting. The
// environment always wins, including an incomplete operator configuration.
func (s *Server) modelConfig() (integrations.AI, string, error) {
	if s.ai.URL != "" || s.ai.Model != "" || s.ai.Key != "" {
		return s.ai, "server", nil
	}
	if s.aiFile == "" {
		return integrations.AI{}, "", nil
	}
	raw, err := os.ReadFile(s.aiFile)
	if errors.Is(err, os.ErrNotExist) {
		return integrations.AI{}, "", nil
	}
	if err != nil {
		return integrations.AI{}, "", err
	}
	var cfg modelSettings
	if json.Unmarshal(raw, &cfg) != nil || modelEndpoints[cfg.Provider] == "" || cfg.Model == "" || (cfg.Provider != "ollama" && cfg.Key == "") {
		return integrations.AI{}, "", errors.New("invalid model configuration")
	}
	return integrations.AI{URL: modelEndpoints[cfg.Provider], Model: cfg.Model, Key: cfg.Key}, cfg.Provider, nil
}

func (s *Server) settings(w http.ResponseWriter, r *http.Request) {
	var auto bool
	if s.db != nil {
		enabled, err := ledger.AutoEnabled(r.Context(), s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		auto = enabled
	}
	ai, provider, err := s.modelConfig()
	writeJSON(w, 200, map[string]any{
		"agents":         s.agentStatus(),
		"ai":             map[string]any{"enabled": ai.Enabled(), "provider": provider, "model": ai.Model, "error": err != nil},
		"autoCategorize": auto,
		"chatgpt":        s.planStatus(r),
		"syncSeconds":    int64(s.interval.Seconds()),
	})
}

func (s *Server) saveModel(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) { writeJSON(w, status, map[string]string{"error": message}) }
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(415, "Expected JSON.")
		return
	}
	s.aiMu.Lock()
	defer s.aiMu.Unlock()
	_, provider, err := s.modelConfig()
	if provider == "server" || s.aiFile == "" {
		fail(409, "The server manages AI settings.")
		return
	}
	if err != nil {
		fail(500, "Check the AI settings file on the server.")
		return
	}
	if r.Method == "DELETE" {
		if err := os.Remove(s.aiFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			fail(500, "Could not remove AI settings.")
			return
		}
		s.settings(w, r)
		return
	}
	var cfg modelSettings
	if !decodeJSONBody(w, r, &cfg) {
		return
	}
	cfg.Model = strings.TrimSpace(cfg.Model)
	cfg.Key = strings.TrimSpace(cfg.Key)
	if modelEndpoints[cfg.Provider] == "" || cfg.Model == "" || len(cfg.Model) > 200 || strings.ContainsAny(cfg.Model+cfg.Key, "\r\n") {
		fail(400, "Choose a provider and enter a model name.")
		return
	}
	if cfg.Provider != "ollama" && cfg.Key == "" {
		fail(400, "Enter the API key.")
		return
	}
	if cfg.Provider == "ollama" {
		cfg.Key = ""
	}
	if err := writePrivateJSON(s.aiFile, cfg); err != nil {
		fail(500, "Could not save AI settings. Check the server storage permissions.")
		return
	}
	s.settings(w, r)
}

func writePrivateJSON(path string, cfg any) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".ai-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(cfg)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
