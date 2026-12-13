package httpapi

import (
	"context"
	"errors"
	"mime"
	"net/http"

	"github.com/lancewilhelm/ddby/internal/simplefin"
)

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	fail := func(status int, message string) { writeJSON(w, status, map[string]string{"error": message}) }
	if s.accessFile == "" {
		fail(503, "Browser setup is unavailable.")
		return
	}
	media, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "application/json" || err != nil {
		fail(415, "Expected JSON.")
		return
	}
	var input struct {
		Token string `json:"token"`
	}
	if !decodeJSONBody(w, r, &input) {
		return
	}
	existing, err := s.accessURL()
	if err != nil {
		fail(500, "Could not read the SimpleFIN configuration. Check the data directory permissions.")
		return
	}
	if existing != "" {
		fail(409, "SimpleFIN is already connected. Refresh the page.")
		return
	}
	// Complete the time-limited exchange even if the browser closes mid-claim.
	err = simplefin.ClaimBridgeToken(context.WithoutCancel(r.Context()), s.httpClient, input.Token, s.accessFile)
	switch {
	case err == nil:
		writeJSON(w, 200, map[string]bool{"configured": true})
	case errors.Is(err, simplefin.ErrInvalidToken):
		fail(400, simplefin.ErrInvalidToken.Error())
	case errors.Is(err, simplefin.ErrConfigured):
		fail(409, "A SimpleFIN access file already exists. Refresh the page or check the server configuration.")
	case errors.Is(err, simplefin.ErrStorage):
		fail(500, simplefin.ErrStorage.Error())
	case errors.Is(err, simplefin.ErrSave):
		fail(500, simplefin.ErrSave.Error())
	default:
		fail(502, simplefin.ErrClaim.Error())
	}
}
