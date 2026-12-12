package db

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDailyRestore(t *testing.T) {
	ctx := t.Context()
	dir := t.TempDir()
	d, path, err := Open(ctx, filepath.Join(dir, "ledger.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err = d.Exec("INSERT INTO category_rules VALUES('shop','Books')"); err != nil {
		t.Fatal(err)
	}
	src, err := ReadOnly(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	if _, err := src.Exec("DELETE FROM category_rules"); err == nil {
		t.Fatal("read-only file accepted write")
	}
	now := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	if err := Daily(ctx, src, dir, now); err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "ddby-2026-11-01.sqlite")
	if err := Backup(ctx, src, backup); err == nil {
		t.Fatal("overwrote existing backup")
	}
	restored, _, err := Open(ctx, backup)
	if err != nil {
		t.Fatal(err)
	}
	var category string
	if err := restored.QueryRow("SELECT category FROM category_rules").Scan(&category); err != nil || category != "Books" {
		t.Fatal(err, category)
	}
	restored.Close()
	if err := Daily(ctx, src, dir, now.AddDate(0, 0, 14)); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(backup); !os.IsNotExist(err) {
		t.Fatal("expired backup retained")
	}
}
