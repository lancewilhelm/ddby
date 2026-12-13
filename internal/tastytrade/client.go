// Package tastytrade reads brokerage balances using a personal read grant.
package tastytrade

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"time"
)

type Client struct {
	Secret, RefreshToken string
	Transport            http.RoundTripper
}

func (c Client) Configured() bool { return c.Secret != "" && c.RefreshToken != "" }

type Session struct {
	http  http.Client
	token string
}
type Account struct {
	Number string `json:"account-number"`
	Closed bool   `json:"is-closed"`
	Type   string `json:"account-type-name"`
}

func (a Account) ID() string    { return fmt.Sprintf("%x", sha256.Sum256([]byte(a.Number))) }
func (a Account) Label() string { return a.Type + " ••••" + a.Number[len(a.Number)-4:] }

var invalid = errors.New("Unexpected tastytrade data. Check account access and try again.")
var number = regexp.MustCompile("^[a-zA-Z0-9-]{5,40}$")
var amount = regexp.MustCompile("^-?[0-9]{1,20}([.][0-9]{1,18})?$")

func (s *Session) request(ctx context.Context, path string, body []byte, out any) error {
	method := "GET"
	if body != nil {
		method = "POST"
	}
	req, err := http.NewRequestWithContext(ctx, method, "https://api.tastyworks.com"+path, bytes.NewReader(body))
	if err != nil {
		return invalid
	}
	req.Header.Set("User-Agent", "ddby/1.0")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	} else {
		req.Header.Set("Authorization", "Bearer "+s.token)
	}
	res, err := s.http.Do(req)
	if err != nil {
		return errors.New("Could not reach tastytrade.")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("tastytrade returned HTTP %d. Check your read grant and account access.", res.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(out) != nil {
		return invalid
	}
	return nil
}

func (c Client) Open(ctx context.Context) (*Session, []Account, error) {
	if !c.Configured() {
		return nil, nil, errors.New("Configure the tastytrade client secret and refresh token on the server.")
	}
	s := &Session{http: http.Client{Transport: c.Transport, Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
	body, _ := json.Marshal(map[string]string{"grant_type": "refresh_token", "client_secret": c.Secret, "refresh_token": c.RefreshToken, "scope": "read"})
	var token struct {
		Access string `json:"access_token"`
	}
	if err := s.request(ctx, "/oauth/token", body, &token); err != nil {
		return nil, nil, err
	}
	if token.Access == "" {
		return nil, nil, invalid
	}
	s.token = token.Access
	var list struct {
		Data struct{ Items []struct{ Account Account } }
	}
	if err := s.request(ctx, "/customers/me/accounts", nil, &list); err != nil {
		return nil, nil, err
	}
	var accounts []Account
	for _, v := range list.Data.Items {
		if !v.Account.Closed && number.MatchString(v.Account.Number) {
			accounts = append(accounts, v.Account)
		}
	}
	return s, accounts, nil
}

type Balance struct {
	Number    string       `json:"account-number"`
	Currency  string       `json:"currency"`
	Net       json.Number  `json:"net-liquidating-value"`
	Available *json.Number `json:"cash-available-to-withdraw"`
	Updated   time.Time    `json:"updated-at"`
}

func (s *Session) Balance(ctx context.Context, a Account) (Balance, error) {
	var res struct{ Data Balance }
	err := s.request(ctx, "/accounts/"+a.Number+"/balances?currency=USD", nil, &res)
	if err != nil {
		return Balance{}, err
	}
	b := res.Data
	if b.Number != a.Number || b.Currency != "USD" || !amount.MatchString(b.Net.String()) || b.Updated.IsZero() || (b.Available != nil && !amount.MatchString(b.Available.String())) {
		return Balance{}, invalid
	}
	return b, nil
}

type Point struct {
	Time  string      `json:"time"`
	Close json.Number `json:"close"`
}

func (s *Session) History(ctx context.Context, a Account) (map[int64]string, error) {
	var res struct{ Data json.RawMessage }
	if err := s.request(ctx, "/accounts/"+a.Number+"/net-liq/history?time-back=1y", nil, &res); err != nil {
		return nil, err
	}
	// List responses use items. The reference also documents a single OHLC object.
	var rows []Point
	if json.Unmarshal(res.Data, &rows) != nil {
		var data struct {
			Items []Point
			Point
		}
		if json.Unmarshal(res.Data, &data) != nil {
			return nil, invalid
		}
		rows = data.Items
		if data.Time != "" {
			rows = []Point{data.Point}
		}
	}
	if len(rows) == 0 {
		return nil, invalid
	}
	result := make(map[int64]string)
	for _, p := range rows {
		stamp, _, _ := strings.Cut(p.Time, "[")
		t, err := time.Parse(time.RFC3339Nano, stamp)
		if err != nil {
			t, err = time.Parse(time.DateOnly, stamp)
		}
		if err != nil || !amount.MatchString(p.Close.String()) {
			return nil, invalid
		}
		result[t.Unix()] = p.Close.String()
	}
	return result, nil
}
