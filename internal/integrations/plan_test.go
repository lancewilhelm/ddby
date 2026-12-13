package integrations

import (
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type mockTransport func(*http.Request) (*http.Response, error)

func (m mockTransport) RoundTrip(r *http.Request) (*http.Response, error) { return m(r) }
func TestPlanLifecycle(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	a := Attempt{Nonce: "nonce", State: "state", Redirect: "http://127.0.0.1:3001/auth/callback", Verifier: "verifier"}
	u, _ := url.Parse(a.Authorize("host", ""))
	if u.Query().Get("client_id") != dynamic || u.Query().Get("code_challenge") == "" || u.Query().Get("nonce") != a.Nonce {
		t.Fatal(u)
	}
	old := client
	defer func() { client = old }()
	scope := "resource.invoke chatgpt.tokens.use.direct"
	client = &http.Client{Transport: mockTransport(func(r *http.Request) (*http.Response, error) {
		var body string
		switch r.URL.String() {
		case issuer + "/.well-known/jwks.json":
			raw, _ := json.Marshal(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey}}})
			body = string(raw)
		case issuer + "/api/accounts/oauth/token":
			if r.FormValue("client_id") != "issued" || r.FormValue("resource") != resource {
				t.Error("wrong registration")
			}
			if r.FormValue("grant_type") == "refresh_token" {
				if r.FormValue("refresh_token") != "original" {
					t.Error("missing refresh token")
				}
				body = `{"access_token":"new","refresh_token":"rotated","expires_in":3600}`
			} else {
				if r.FormValue("redirect_uri") != a.Redirect || r.FormValue("code_verifier") != a.Verifier {
					t.Error("missing PKCE or redirect")
				}
				signed, err := jwt.Signed(signer).Claims(map[string]any{"iss": issuer, "aud": "issued", "sub": "person", "nonce": "nonce", "exp": time.Now().Unix() + 600}).Serialize()
				if err != nil {
					t.Error(err)
				}
				raw, _ := json.Marshal(map[string]any{"id_token": signed, "access_token": "access", "refresh_token": "original", "scope": scope, "expires_in": 3600})
				body = string(raw)
			}
		case issuer + "/api/accounts/oauth/revoke":
			if r.FormValue("token") != "rotated" {
				t.Error("revoked old token")
			}
		case resource + "/models":
			body = `{"models":[{"visibility":"hidden","slug":"hidden"},{"visibility":"list","slug":"visible"}]}`
		case Responses:
			var payload map[string]any
			if json.NewDecoder(r.Body).Decode(&payload) != nil || payload["stream"] != true || payload["store"] != false || payload["instructions"] == nil || r.Header.Get("Authorization") != "Bearer new" {
				t.Error("invalid inference request")
			}
			body = "data: {\"type\":\"response.output_text.delta\",\"delta\":\"Dining\"}\n\ndata: {\"type\":\"response.completed\"}\n"
		case Claude:
			if r.Header.Get("x-api-key") != "test" || r.Header.Get("Authorization") != "" || r.Header.Get("anthropic-version") == "" {
				t.Error("wrong Claude authentication")
			}
			body = `{"content":[{"type":"text","text":"Dining"}]}`
		default:
			t.Errorf("unexpected URL %s", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body)), Header: make(http.Header)}, nil
	})}
	ctx := t.Context()
	g, err := a.Exchange(ctx, Grant{}, "issued", "code")
	if err != nil || g.Subject != "person" {
		t.Fatal("exchange", err)
	}
	wrong := a
	wrong.Nonce = "wrong"
	if _, err := wrong.Exchange(ctx, Grant{}, "issued", "code"); err == nil {
		t.Fatal("accepted invalid nonce")
	}
	scope = "openid"
	if _, err := a.Exchange(ctx, Grant{}, "issued", "code"); err == nil {
		t.Fatal("accepted identity without plan permission")
	}
	g, err = g.Renew(ctx)
	if err != nil || g.Refresh != "rotated" {
		t.Fatal("renewal failed")
	}
	models, err := g.Models(ctx)
	if err != nil || len(models) != 1 || models[0].Slug != "visible" {
		t.Fatal(models, err)
	}
	for _, ai := range []AI{{Responses, "visible", g.Access}, {Claude, "model", "test"}} {
		if answer, err := ai.Complete(ctx, "classify", "cafe", nil); err != nil || answer != "Dining" {
			t.Fatal(answer, err)
		}
	}
	if !g.Revoke(ctx) {
		t.Fatal("revocation failed")
	}
	if _, err := readCompletion(strings.NewReader("data: {\"type\":\"response.output_text.delta\",\"delta\":\"partial\"}\n")); err == nil {
		t.Fatal("used partial answer")
	}
}
