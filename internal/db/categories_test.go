package db

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestUpgradeCategoryViews(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "ledger.sqlite")
	d, _, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = d.Exec(`INSERT INTO accounts VALUES ('a','Cash','Bank','USD','100',NULL,1);
 INSERT INTO transactions VALUES ('a','1',1,NULL,'-8','Cafe',0);
 INSERT INTO category_overrides VALUES ('a','1','Custom category');
 DROP VIEW entries; DROP VIEW matched_pairs;
 CREATE VIEW matched_pairs AS SELECT * FROM transfer_pairs;
 CREATE VIEW entries AS SELECT * FROM categorized;
 DROP TABLE automatic_categories; DROP TABLE category_preferences;`)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	for range 2 {
		d, _, err = Open(ctx, path)
		if err != nil {
			t.Fatal(err)
		}
		var category, source string
		if err := d.QueryRow("SELECT category,source FROM entries").Scan(&category, &source); err != nil || category != "Custom category" || source != "Manual" {
			t.Fatal(category, source, err)
		}
		if _, err := d.Exec("SELECT approvals FROM automatic_categories"); err != nil {
			t.Fatal(err)
		}
		d.Close()
	}
}

func TestUpgradeSingularTransferView(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "ledger.sqlite")
	d, _, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	var view string
	if err := d.QueryRow("SELECT sql FROM sqlite_schema WHERE name='entries'").Scan(&view); err != nil {
		t.Fatal(err)
	}
	old := strings.Replace(view, "THEN 'Transfers' ELSE", "THEN 'Transfer' ELSE", 1)
	if old == view {
		t.Fatal("entries view does not label paired transfers")
	}
	if _, err := d.Exec("DROP VIEW entries; " + old); err != nil {
		t.Fatal(err)
	}
	_, err = d.Exec(`INSERT INTO accounts VALUES ('a','Cash','Bank','USD','100',NULL,1),('b','Card','Bank','USD','0',NULL,1);
 INSERT INTO transactions VALUES ('a','1',1,NULL,'-50','Payment',0),('b','1',1,NULL,'50','Payment received',0);
 INSERT INTO transfer_pairs VALUES ('a','1','b','1'),('b','1','a','1');`)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	d, _, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	rows, err := d.Query("SELECT category,source FROM entries")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var category, source string
		if err := rows.Scan(&category, &source); err != nil {
			t.Fatal(err)
		}
		if category != "Transfers" || source != "Paired" {
			t.Fatal(category, source)
		}
		n++
	}
	if err := rows.Err(); err != nil || n != 2 {
		t.Fatal(n, err)
	}
}
