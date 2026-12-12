package integrations

import (
	"bytes"
	"context"
	"crypto/tls"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/smtp"
	"os"
	"strings"
	"time"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

type Delivery func(context.Context, string) error

func Channels() map[string]Delivery {
	channels := map[string]Delivery{}
	for _, kind := range []string{"webhook", "discord", "ntfy"} {
		if endpoint := os.Getenv("DDBY_" + strings.ToUpper(kind) + "_URL"); endpoint != "" {
			channels[kind] = post(kind, endpoint)
		}
	}
	if os.Getenv("DDBY_SMTP_ADDR") != "" {
		channels["email"] = email
	}
	return channels
}
func post(kind, endpoint string) Delivery {
	return func(ctx context.Context, text string) error {
		contentType := "application/json"
		body, _ := json.Marshal(map[string]string{"message": text})
		if kind == "discord" {
			body, _ = json.Marshal(map[string]any{"content": text, "allowed_mentions": map[string]any{"parse": []string{}}})
		}
		if kind == "ntfy" {
			contentType = "text/plain; charset=utf-8"
			body = []byte(text)
		}
		req, err := http.NewRequestWithContext(ctx, "POST", endpoint, bytes.NewReader(body))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", contentType)
		if token := os.Getenv("DDBY_NTFY_TOKEN"); kind == "ntfy" && token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res, err := client.Do(req)
		if err != nil {
			return err
		}
		defer res.Body.Close()
		if res.StatusCode/100 != 2 {
			return errors.New("delivery rejected")
		}
		return nil
	}
}

func email(ctx context.Context, text string) error {
	addr := os.Getenv("DDBY_SMTP_ADDR")
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		return err
	}
	from, to := os.Getenv("DDBY_EMAIL_FROM"), os.Getenv("DDBY_EMAIL_TO")
	if from == "" || to == "" || strings.ContainsAny(from+to, "\r\n") {
		return errors.New("invalid email addresses")
	}
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(30 * time.Second))
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return err
	}
	defer c.Close()
	if err = c.StartTLS(&tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}); err != nil {
		return err
	}
	if user := os.Getenv("DDBY_SMTP_USER"); user != "" {
		if err = c.Auth(smtp.PlainAuth("", user, os.Getenv("DDBY_SMTP_PASSWORD"), host)); err != nil {
			return err
		}
	}
	if err = c.Mail(from); err != nil {
		return err
	}
	if err = c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: DDBY briefing\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n%s", from, to, text); err != nil {
		return err
	}
	return w.Close()
}

func Deliver(ctx context.Context, d *sql.DB, channels map[string]Delivery, now time.Time, monthly bool) error {
	period := ledger.WeekStart(now).Format(time.DateOnly)
	if monthly {
		period = now.UTC().Format("2006-01")
	}
	var message string
	for kind, send := range channels {
		var done bool
		if err := d.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM deliveries WHERE period=? AND channel=?)", period, kind).Scan(&done); err != nil {
			return err
		}
		if done {
			continue
		}
		if message == "" {
			report, err := ledger.Insights(ctx, d)
			if err != nil {
				return err
			}
			message = report.Brief(now, monthly)
		}
		if err := send(ctx, message); err != nil {
			slog.Warn("briefing delivery failed", "channel", kind)
			continue
		}
		if _, err := d.ExecContext(ctx, "INSERT OR IGNORE INTO deliveries VALUES (?,?)", period, kind); err != nil {
			return err
		}
	}
	return nil
}
func Notify(ctx context.Context, d *sql.DB, channels map[string]Delivery, monthly bool) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for {
		if err := Deliver(ctx, d, channels, time.Now(), monthly); err != nil {
			slog.Warn("briefing unavailable")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
