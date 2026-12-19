package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
	"strings"
	"time"
)

// agentAccess says who manages the MCP token. An empty source means that agent
// access is off. Only a hash is stored, so the dashboard can never show a token
// again after it is created.
type agentAccess struct {
	Source  string `json:"source"`
	Created int64  `json:"created,omitempty"`
	hash    string
}

type savedAgentToken struct {
	Hash    string `json:"hash"`
	Created int64  `json:"created"`
}

func hashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// Read the file on demand so changes take effect without restarting. A token
// from the environment always wins.
func (s *Server) agentConfig() (agentAccess, error) {
	if s.mcpToken != "" {
		return agentAccess{Source: "server", hash: hashToken(s.mcpToken)}, nil
	}
	if s.mcpFile == "" {
		return agentAccess{}, nil
	}
	raw, err := os.ReadFile(s.mcpFile)
	if errors.Is(err, os.ErrNotExist) {
		return agentAccess{}, nil
	}
	if err != nil {
		return agentAccess{}, err
	}
	var saved savedAgentToken
	if json.Unmarshal(raw, &saved) != nil || len(saved.Hash) != sha256.Size*2 {
		return agentAccess{}, errors.New("invalid agent token file")
	}
	return agentAccess{Source: "browser", Created: saved.Created, hash: saved.Hash}, nil
}

func (s *Server) agentStatus() map[string]any {
	access, err := s.agentConfig()
	return map[string]any{"source": access.Source, "created": access.Created, "error": err != nil}
}

// serveMCP is the only route to the MCP handler, which does no checks itself.
func (s *Server) serveMCP(w http.ResponseWriter, r *http.Request) {
	access, err := s.agentConfig()
	if err != nil {
		s.logger.Error("could not read the agent token", "error", err)
		http.Error(w, "Agent access is unavailable.", http.StatusServiceUnavailable)
		return
	}
	if access.Source == "" || s.mcp == nil {
		http.NotFound(w, r)
		return
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(hashToken(token)), []byte(access.hash)) != 1 {
		w.Header().Set("WWW-Authenticate", "Bearer")
		http.Error(w, "Unauthorized", http.StatusUnauthorized)
		return
	}
	s.mcp.ServeHTTP(w, r)
}

func (s *Server) saveAgentAccess(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) { writeJSON(w, status, map[string]string{"error": message}) }
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(415, "Expected JSON.")
		return
	}
	// A damaged file still reports an error here. Saving or removing repairs it.
	access, _ := s.agentConfig()
	if access.Source == "server" || s.mcpFile == "" {
		fail(409, "The server manages the agent token.")
		return
	}
	if r.Method == http.MethodDelete {
		if err := os.Remove(s.mcpFile); err != nil && !errors.Is(err, os.ErrNotExist) {
			fail(500, "Could not turn off agent access. Check the server storage permissions.")
			return
		}
		writeJSON(w, 200, map[string]any{"agents": s.agentStatus()})
		return
	}
	var input struct {
		Replace bool `json:"replace"`
	}
	if !decodeJSONBody(w, r, &input) {
		return
	}
	// A page that loaded before the token existed must not disconnect agents.
	if access.Source != "" && !input.Replace {
		fail(409, "Agent access is already on. Refresh the page.")
		return
	}
	token := "ddby_" + rand.Text()
	if err := writePrivateJSON(s.mcpFile, savedAgentToken{Hash: hashToken(token), Created: time.Now().Unix()}); err != nil {
		fail(500, "Could not save the token. Check the server storage permissions.")
		return
	}
	writeJSON(w, 200, map[string]any{"token": token, "agents": s.agentStatus()})
}
