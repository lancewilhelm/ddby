package ledger_test

import (
	"testing"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

func TestLearnedTransferHistory(t *testing.T) {
	ctx := t.Context()
	d := fixture(t, `('a','next',101,NULL,'-50','Amex Card Payment #9000',0),
 ('a','refund',102,NULL,'50','Amex Card Payment #9001',0),
 ('c','eur',103,NULL,'-50','Amex Card Payment #9002',0),
 ('a','other',104,NULL,'-40','Amex Travel',0)`)
	if _, err := d.Exec(`WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<30)
 INSERT INTO transactions SELECT 'a',i,i,NULL,'-10','AMEX CARD PAYMENT #'||(1000+i),0 FROM n;
 INSERT INTO category_overrides SELECT account_key,id,CASE WHEN posted=1 THEN 'Transfer' ELSE 'Transfers' END FROM transactions WHERE posted<=30;
 INSERT INTO category_preferences VALUES(1,1)`); err != nil {
		t.Fatal(err)
	}
	check := func(category string, approvals int, edited bool) {
		t.Helper()
		items, err := ledger.Inbox(ctx, d)
		if err != nil || len(items) != 4 {
			t.Fatal(items, err)
		}
		for _, s := range items {
			if s.ID != "next" || category == "" {
				if s.Category != "" || s.Confidence != "" {
					t.Fatal(s)
				}
			} else if s.Category != category || s.Confidence != "High" || s.Approvals != approvals || s.EditedRule != edited {
				t.Fatal(s)
			}
		}
	}
	edit := func(action, category string) {
		t.Helper()
		if err := ledger.SetLearnedRule(ctx, d, ledger.LearnedEdit{Merchant: "AMEX CARD PAYMENT", Direction: "debit", Currency: "USD", Action: action, Category: category}); err != nil {
			t.Fatal(err)
		}
	}
	syncNew := func() {
		t.Helper()
		tx, err := d.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		if err := ledger.CategorizeNew(ctx, tx, 0); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
	}
	check("Transfers", 30, false)
	edit("disable", "")
	syncNew()
	check("", 0, false)
	edit("restore", "")
	check("Transfers", 30, false)
	if err := ledger.SetCategory(ctx, d, ledger.CategoryEdit{Account: "a", ID: "1", Category: "Financial"}); err != nil {
		t.Fatal(err)
	}
	syncNew()
	check("", 0, false)
	rules, err := ledger.LearnedRules(ctx, d)
	if err != nil || len(rules) != 1 || rules[0].Status != "Mixed" || rules[0].Approvals != 30 {
		t.Fatal(rules, err)
	}
	edit("edit", "Card bills")
	check("Card bills", 0, true)
	edit("restore", "")
	check("", 0, false)
	if err := ledger.SetCategory(ctx, d, ledger.CategoryEdit{Account: "a", ID: "1", Category: "Transfers"}); err != nil {
		t.Fatal(err)
	}
	syncNew()
	edit("disable", "")
	var count int
	if err := d.QueryRow("SELECT count(*) FROM entries WHERE source='Automatic' AND id='next' AND category='Transfers'").Scan(&count); err != nil || count != 1 {
		t.Fatal(count, err)
	}
	rules, err = ledger.LearnedRules(ctx, d)
	if err != nil || len(rules) != 1 || rules[0].Approvals != 30 || rules[0].Status != "Disabled" {
		t.Fatal(rules, err)
	}
}
