package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

func ReadOnly(ctx context.Context, path string) (*sql.DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	u := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=busy_timeout(10000)"}
	db, err := sql.Open("sqlite", u.String())
	if err != nil {
		return nil, err
	}
	if err = db.PingContext(ctx); err != nil {
		db.Close()
		return nil, err
	}
	return db, nil
}

// Backup publishes only verified, complete SQLite files. Never replace an existing backup.
func Backup(ctx context.Context, db *sql.DB, target string) error {
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(target), ".ddby-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Close(); err != nil {
		return err
	}
	if _, err = db.ExecContext(ctx, "VACUUM INTO ?", f.Name()); err != nil {
		return err
	}
	copyDB, err := ReadOnly(ctx, f.Name())
	if err != nil {
		return err
	}
	defer copyDB.Close()
	var status string
	if err = copyDB.QueryRowContext(ctx, "PRAGMA quick_check").Scan(&status); err != nil {
		return err
	}
	if status != "ok" {
		return errors.New("backup failed SQLite quick_check")
	}
	return os.Link(f.Name(), target)
}

func Daily(ctx context.Context, db *sql.DB, dir string, now time.Time) error {
	name := func(t time.Time) string { return filepath.Join(dir, "ddby-"+t.UTC().Format(time.DateOnly)+".sqlite") }
	if _, err := os.Stat(name(now)); errors.Is(err, os.ErrNotExist) {
		if err := Backup(ctx, db, name(now)); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	files, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range files {
		if !entry.Type().IsRegular() {
			continue
		}
		file := filepath.Join(dir, entry.Name())
		day, e := time.Parse("ddby-2006-01-02.sqlite", filepath.Base(file))
		if e == nil && day.Before(now.UTC().Truncate(24*time.Hour).AddDate(0, 0, -13)) {
			if err := os.Remove(file); err != nil {
				return fmt.Errorf("remove expired backup: %w", err)
			}
		}
	}
	return nil
}
