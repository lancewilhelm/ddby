package ledger_test

import (
	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/ledger"
	"testing"
)

func TestRulesReportsAndOverrides(t *testing.T) {
	ctx := t.Context()
	d, _, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, err = d.Exec(`INSERT INTO accounts VALUES ('a','Checking','Bank','USD','0',NULL,1),('b','Card','Bank','EUR','0',NULL,1);
 INSERT INTO transactions VALUES
 ('a','1',1767225600,NULL,'-3.10','Coffee Shop',0),
 ('a','2',1769904000,NULL,'-3.1','Coffee Shop',0),
 ('a','3',1772323200,NULL,'-3.10','Coffee Shop',0),
 ('a','4',1772323200,NULL,'10.02','Pay',0),
 ('a','5',1772323200,NULL,'-100','Move money',0),
 ('a','6',1772323200,NULL,'-90','Pending',1),
 ('b','3',1772323200,NULL,'-7','Coffee Shop',0)`)
	if err != nil {
		t.Fatal(err)
	}
	edit := func(e ledger.CategoryEdit) {
		t.Helper()
		if err := ledger.SetCategory(ctx, d, e); err != nil {
			t.Fatal(err)
		}
	}
	edit(ledger.CategoryEdit{Pattern: "coffee", Category: "Cafe"})
	edit(ledger.CategoryEdit{Pattern: "Coffee Shop", Category: "Dining"})
	edit(ledger.CategoryEdit{Pattern: "move", Category: "Transfer"})
	edit(ledger.CategoryEdit{Account: "a", ID: "3", Category: "Meals"})
	edit(ledger.CategoryEdit{Pattern: "COFFEE SHOP", Category: "Food"})
	if ledger.SetCategory(ctx, d, ledger.CategoryEdit{Account: "a", ID: "6", Category: "Meals"}) == nil {
		t.Fatal("pending override")
	}
	report, err := ledger.Insights(ctx, d)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Months) != 4 || len(report.Recurring) != 1 || report.Recurring[0].Cadence != "Monthly" {
		t.Fatal(report)
	}
	usd := report.Months[1]
	if len(usd.DailySpending) != 1 || usd.DailySpending[1] != "3.1" || report.Months[0].DailySpending[1] != "7" {
		t.Fatal("daily spending must exclude income, pending charges and transfers", usd)
	}
	spending, count, _, err := ledger.ListTransactions(ctx, d, ledger.TransactionFilter{Month: "2026-03", Currency: "USD", Direction: "spending"})
	if err != nil || count != 1 || spending[0].Category != "Meals" {
		t.Fatal(count, err)
	}
	if usd.Savings != "6.92" || usd.Categories["Meals"] != "3.1" || report.Months[0].Categories["Food"] != "7" {
		t.Fatal(report)
	}
	edit(ledger.CategoryEdit{Account: "a", ID: "3"})
	edit(ledger.CategoryEdit{Pattern: "coffee shop"})
	rows, n, _, err := ledger.ListTransactions(ctx, d, ledger.TransactionFilter{Category: "Cafe", Currency: "USD"})
	if err != nil || n != 3 || rows[0].Source != "Rule" {
		t.Fatal(rows, n, err)
	}
}
func TestSnapshotChanges(t *testing.T) {
	ctx := t.Context()
	d, _, err := db.Open(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	_, err = d.Exec(`INSERT INTO accounts VALUES ('a','Card','Bank','USD','42',NULL,1);
 INSERT INTO account_settings VALUES ('a','credit_card',1,'inverted',NULL)`)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ledger.RecordNetWorthSnapshot(ctx, d, "sync", 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = d.Exec("UPDATE account_settings SET included=0"); err != nil {
		t.Fatal(err)
	}
	b, err := ledger.RecordNetWorthSnapshot(ctx, d, "sync", 2)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := ledger.Changes(ctx, d, a, b)
	if err != nil || len(changes) != 1 || changes[0].Delta != "42" {
		t.Fatal(changes, err)
	}
}
