package httpapi

import (
	"errors"
	"mime"
	"net/http"
	"os"
	"strings"

	"github.com/lancewilhelm/ddby/internal/tastytrade"
)

const tastyConfigError = "Could not read tastytrade credentials. Check the server configuration and access file."

func (s *Server) tastySetup(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) { writeJSON(w, status, map[string]string{"error": message}) }
	if s.tastyFile == "" {
		fail(503, "Browser setup is unavailable.")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" {
		fail(415, "Expected JSON.")
		return
	}
	var input tastytrade.Credentials
	if !decodeJSONBody(w, r, &input) {
		return
	}
	input.Secret = strings.TrimSpace(input.Secret)
	input.RefreshToken = strings.TrimSpace(input.RefreshToken)
	if input.Secret == "" || input.RefreshToken == "" {
		fail(400, "Enter both the client secret and the refresh token.")
		return
	}
	client, err := s.tasty.WithFile(s.tastyFile)
	if err != nil {
		fail(500, tastyConfigError)
		return
	}
	if client.Configured() {
		fail(409, "tastytrade is already connected. Refresh the page.")
		return
	}
	client.Secret, client.RefreshToken = input.Secret, input.RefreshToken
	if _, _, err = client.Open(r.Context()); err != nil {
		fail(502, "Could not verify access with tastytrade. Check your production client secret, refresh token and read permission.")
		return
	}
	err = input.SaveNew(s.tastyFile)
	switch {
	case errors.Is(err, os.ErrExist):
		fail(409, "tastytrade is already connected. Refresh the page.")
	case err != nil:
		fail(500, "Could not save tastytrade credentials. Check the server’s data directory permissions.")
	default:
		writeJSON(w, 200, map[string]bool{"configured": true})
	}
}
