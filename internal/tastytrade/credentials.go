package tastytrade

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

type Credentials struct {
	Secret       string `json:"clientSecret"`
	RefreshToken string `json:"refreshToken"`
}

// WithFile uses a complete environment pair or a saved grant. Never combine
// credentials from different sources.
func (c Client) WithFile(path string) (Client, error) {
	if c.Secret != "" || c.RefreshToken != "" {
		if !c.Configured() {
			return c, errors.New("incomplete environment configuration")
		}
		return c, nil
	}
	if path == "" {
		return c, nil
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	var creds Credentials
	if json.Unmarshal(data, &creds) != nil || creds.Secret == "" || creds.RefreshToken == "" {
		return c, errors.New("invalid tastytrade access file")
	}
	c.Secret, c.RefreshToken = creds.Secret, creds.RefreshToken
	return c, nil
}

func (creds Credentials) SaveNew(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(creds)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(path)
	}
	return err
}
