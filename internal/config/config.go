package config

import (
	"bufio"
	"net"
	"os"
	"strings"
)

// Config holds runtime settings loaded from the environment (and an optional
// local .env file).
type Config struct {
	Host                string
	Port                string
	DatabasePath        string
	SimpleFINAccessURL  string
	SimpleFINAccessFile string
	TrustedOrigins      []string
}

// Load reads .env if present (without overriding existing environment variables)
// and returns the resolved server configuration.
func Load() Config {
	loadDotEnv(".env")

	host := strings.TrimSpace(os.Getenv("HOST"))
	if host == "" {
		host = "127.0.0.1"
	}
	port := strings.TrimSpace(os.Getenv("PORT"))
	if port == "" {
		port = "3001"
	}
	dbPath := strings.TrimSpace(os.Getenv("DATABASE_PATH"))
	if dbPath == "" {
		dbPath = "data/ledger.sqlite"
	}
	accessFile := strings.TrimSpace(os.Getenv("SIMPLEFIN_ACCESS_FILE"))
	if accessFile == "" {
		accessFile = ".local/simplefin-access"
	}

	var trusted []string
	for _, raw := range strings.Split(os.Getenv("TRUSTED_ORIGINS"), ",") {
		if v := strings.TrimSpace(raw); v != "" {
			trusted = append(trusted, strings.TrimRight(v, "/"))
		}
	}

	return Config{
		Host:                host,
		Port:                port,
		DatabasePath:        dbPath,
		SimpleFINAccessURL:  strings.TrimSpace(os.Getenv("SIMPLEFIN_ACCESS_URL")),
		SimpleFINAccessFile: accessFile,
		TrustedOrigins:      trusted,
	}
}

// ListenAddr returns the host:port string for net/http.
func (c Config) ListenAddr() string {
	return net.JoinHostPort(c.Host, c.Port)
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "export ") {
			line = strings.TrimSpace(strings.TrimPrefix(line, "export "))
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		val = strings.TrimSpace(val)
		if len(val) >= 2 && ((val[0] == '"' && val[len(val)-1] == '"') || (val[0] == '\'' && val[len(val)-1] == '\'')) {
			val = val[1 : len(val)-1]
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, val)
		}
	}
}
