package db

import (
	"path/filepath"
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
