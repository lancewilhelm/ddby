package integrations

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"
)

const (
	issuer    = "https://auth.openai.com"
	resource  = "https://api.openai.com/v1"
	Responses = resource + "/responses"
	Claude    = "https://api.anthropic.com/v1/messages"
	dynamic   = "dynamic_agent_client"
)

var ErrGrant = errors.New("authorization expired")
var ErrLimit = errors.New("usage limit reached")
var unavailable = errors.New("ChatGPT unavailable")

type Grant struct {
	Client, Subject, Email string
	Access, Refresh        string
	Expiry                 time.Time
}
type Attempt struct {
	State, Nonce, Verifier, Redirect string
	Expiry                           time.Time
}

func (a Attempt) Authorize(host, clientID string) string {
	q := url.Values{
		"ext_agent_host_id":     {host},
		"response_type":         {"code"},
		"resource":              {resource},
		"scope":                 {"openid profile email offline_access resource.invoke chatgpt.tokens.use.direct"},
		"redirect_uri":          {a.Redirect},
		"nonce":                 {a.Nonce},
		"state":                 {a.State},
		"code_challenge_method": {"S256"},
		"code_challenge":        {oauth2.S256ChallengeFromVerifier(a.Verifier)},
	}
	if clientID == "" {
		clientID = dynamic
		q.Set("agent_name_hint", "DDBY")
	}
	q.Set("client_id", clientID)
	return issuer + "/api/accounts/authorize?" + q.Encode()
}

func token(ctx context.Context, g Grant, q url.Values, nonce string) (Grant, error) {
	q.Set("client_id", g.Client)
	q.Set("resource", resource)
	req, _ := http.NewRequestWithContext(ctx, "POST", issuer+"/api/accounts/oauth/token", strings.NewReader(q.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		return g, unavailable
	}
	defer res.Body.Close()
	var t struct {
		Access  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		ID      string `json:"id_token"`
		Expires int    `json:"expires_in"`
		Scope   string
		Error   string
	}
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t) != nil {
		return g, unavailable
	}
	if slices.Contains([]string{"invalid_grant", "invalid_refresh_token", "token_expired", "refresh_token_expired", "refresh_token_invalidated", "refresh_token_reused"}, t.Error) {
		return g, ErrGrant
	}
	if res.StatusCode != 200 || t.Access == "" || t.Refresh == "" || t.Expires <= 0 {
		return g, unavailable
	}
	if nonce != "" {
		keys := oidc.NewRemoteKeySet(oidc.ClientContext(ctx, client), issuer+"/.well-known/jwks.json")
		id, err := oidc.NewVerifier(issuer, keys, &oidc.Config{ClientID: g.Client}).Verify(ctx, t.ID)
		if err != nil || id.Nonce != nonce || id.Subject == "" || (g.Subject != "" && g.Subject != id.Subject) {
			return g, ErrGrant
		}
		var claims struct{ Email string }
		if id.Claims(&claims) != nil {
			return g, ErrGrant
		}
		g.Subject, g.Email = id.Subject, claims.Email
	}
	if nonce != "" || t.Scope != "" {
		scopes := strings.Fields(t.Scope)
		if !slices.Contains(scopes, "chatgpt.tokens.use.direct") || !slices.Contains(scopes, "resource.invoke") {
			return g, ErrGrant
		}
	}
	g.Access, g.Refresh, g.Expiry = t.Access, t.Refresh, time.Now().Add(time.Duration(t.Expires)*time.Second)
	return g, nil
}

func (a Attempt) Exchange(ctx context.Context, g Grant, id, code string) (Grant, error) {
	if id == "" {
		id = g.Client
	}
	if id == "" || id == dynamic || code == "" || (g.Client != "" && id != g.Client) {
		return g, ErrGrant
	}
	g.Client = id
	return token(ctx, g, url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {a.Redirect}, "code_verifier": {a.Verifier}}, a.Nonce)
}

func (g Grant) Renew(ctx context.Context) (Grant, error) {
	return token(ctx, g, url.Values{"grant_type": {"refresh_token"}, "refresh_token": {g.Refresh}}, "")
}

func (g Grant) Revoke(ctx context.Context) bool {
	if g.Refresh == "" {
		return true
	}
	form := url.Values{"client_id": {g.Client}, "token": {g.Refresh}, "token_type_hint": {"refresh_token"}}
	req, _ := http.NewRequestWithContext(ctx, "POST", issuer+"/api/accounts/oauth/revoke", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := client.Do(req)
	if err != nil {
		return false
	}
	res.Body.Close()
	return res.StatusCode == 200
}

type Model struct {
	Slug       string `json:"slug"`
	Name       string `json:"display_name"`
	Visibility string `json:"visibility"`
}

func (g Grant) Models(ctx context.Context) ([]Model, error) {
	req, _ := http.NewRequestWithContext(ctx, "GET", resource+"/models", nil)
	req.Header.Set("Authorization", "Bearer "+g.Access)
	res, err := client.Do(req)
	if err != nil {
		return nil, unavailable
	}
	defer res.Body.Close()
	var catalog struct{ Models []Model }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 4<<20)).Decode(&catalog) != nil {
		return nil, unavailable
	}
	models := slices.DeleteFunc(catalog.Models, func(m Model) bool { return m.Visibility != "list" || m.Slug == "" })
	if len(models) == 0 {
		return nil, unavailable
	}
	return models, nil
}

func (a AI) responses(ctx context.Context, task, input string) (string, error) {
	body, _ := json.Marshal(map[string]any{"store": false, "stream": true, "instructions": task, "model": a.Model, "input": []map[string]string{{"role": "user", "content": input}}})
	req, _ := http.NewRequestWithContext(ctx, "POST", Responses, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+a.Key)
	req.Header.Set("Content-Type", "application/json")
	res, err := client.Do(req)
	if err != nil {
		return "", unavailable
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 401, 403:
		return "", ErrGrant
	case 429:
		return "", ErrLimit
	case 200:
	default:
		return "", unavailable
	}
	return readCompletion(res.Body)
}

func readCompletion(r io.Reader) (string, error) {
	scan := bufio.NewScanner(io.LimitReader(r, 8<<20))
	scan.Buffer(nil, 2<<20)
	var out strings.Builder
	for scan.Scan() {
		line, ok := strings.CutPrefix(scan.Text(), "data:")
		if !ok {
			continue
		}
		var event struct{ Type, Delta string }
		if json.Unmarshal([]byte(line), &event) != nil {
			return "", unavailable
		}
		switch event.Type {
		case "response.output_text.delta":
			out.WriteString(event.Delta)
			if out.Len() > 16000 {
				return "", unavailable
			}
		case "response.completed":
			if answer := strings.TrimSpace(out.String()); answer != "" {
				return answer, nil
			}
			return "", unavailable
		case "response.failed", "response.incomplete", "error":
			return "", unavailable
		}
	}
	return "", unavailable
}
