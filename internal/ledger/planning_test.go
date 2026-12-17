package ledger_test

import (
	"database/sql"
	"strings"
	"testing"
	"time"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/ledger"
)

func fixture(t *testing.T, rows string) *sql.DB {
	t.Helper()
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { d.Close() })
	if _, err = d.Exec(`INSERT INTO accounts VALUES('a','Cash','Bank','USD','100',NULL,1),('b','Savings','Bank','USD','500',NULL,1),('c','Card','Bank','EUR','100',NULL,1);
 INSERT INTO transactions VALUES ` + rows); err != nil {
		t.Fatal(err)
	}
	tx, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err = ledger.MatchTransfers(t.Context(), tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return d
}
func TestTransferPairing(t *testing.T) {
	d := fixture(t, `('a','1',1,NULL,'-10.00','Transfer',0),('b','1',2,NULL,'10','Received',0),
 ('a','2',1,NULL,'-20','Transfer',0),('b','2',1,NULL,'20','Deposit',0),('b','3',1,NULL,'20','Deposit',0),
 ('c','3',2,NULL,'10','Transfer',0),('b','4',2,NULL,'10','Transfer',1),
 ('a','5',1,NULL,'-30','Transfer',0),('b','6',600000,NULL,'30','Deposit',0)`)
	ctx := t.Context()
	filter := ledger.TransactionFilter{Category: "Transfers"}
	rows, n, _, err := ledger.ListTransactions(ctx, d, filter)
	if err != nil || n != 2 || rows[0].Source != "Paired" || *rows[0].Matched != "Cash" {
		t.Fatal(rows, err)
	}
	if err := ledger.SetCategory(ctx, d, ledger.CategoryEdit{Account: "a", ID: "1", Category: "Shopping"}); err != nil {
		t.Fatal(err)
	}
	if _, n, _, err := ledger.ListTransactions(ctx, d, filter); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
func TestSplitAtomicityAndTotals(t *testing.T) {
	d := fixture(t, `('a','1',1,NULL,'-12.30','Market',0)`)
	ctx := t.Context()
	split := ledger.Split{Account: "a", ID: "1", Parts: []ledger.Part{{Category: "Groceries", Amount: "10.10"}, {Category: "Dining", Amount: "2.2"}}}
	if err := ledger.SaveSplit(ctx, d, split); err != nil {
		t.Fatal(err)
	}
	split.Parts[0].Amount = "10.11"
	if err := ledger.SaveSplit(ctx, d, split); err == nil {
		t.Fatal("unbalanced split accepted")
	}
	if _, err := d.Exec("UPDATE transactions SET amount='-12.3'"); err != nil {
		t.Fatal(err)
	}
	r, err := ledger.Insights(ctx, d)
	if err != nil || len(r.Months) != 1 || r.Months[0].Spending != "12.3" || r.Months[0].DailySpending[1] != "12.3" || r.Months[0].Categories["Dining"] != "2.2" {
		t.Fatal(r, err)
	}
	if _, err = d.Exec("UPDATE transactions SET amount='-14'"); err != nil {
		t.Fatal(err)
	}
	rows, n, _, err := ledger.ListTransactions(ctx, d, ledger.TransactionFilter{})
	if err != nil || n != 1 || rows[0].Amount != "-14" {
		t.Fatal(rows, err)
	}
}
func TestReviewAndAnomalies(t *testing.T) {
	ctx := t.Context()
	d := fixture(t, `('a','1',1767225600,NULL,'-3','Amazon.com *ABCDEF',0),
 ('a','2',1769904000,NULL,'-3','AMZN Mktp *123456',0),
 ('a','3',1772323200,NULL,'-4','Amazon',0),
 ('a','4',1772323210,NULL,'-4','Amazon',0),
 ('a','5',1772623200,NULL,'-20','Amazon',0)`)
	if ledger.Merchant("Amazon Prime") == "AMAZON" {
		t.Fatal("merged Prime with retail")
	}
	if err := ledger.SetCategory(ctx, d, ledger.CategoryEdit{Account: "a", ID: "1", Category: "Books"}); err != nil {
		t.Fatal(err)
	}
	inbox, err := ledger.Inbox(ctx, d)
	if err != nil || len(inbox) != 4 || inbox[0].Category != "Books" {
		t.Fatal(inbox, err)
	}
	if err := ledger.SetCategory(ctx, d, ledger.CategoryEdit{Account: "a", ID: "2", Category: "Other"}); err != nil {
		t.Fatal(err)
	}
	inbox, err = ledger.Inbox(ctx, d)
	if err != nil || inbox[0].Category != "" {
		t.Fatal(inbox, err)
	}
	report, err := ledger.Insights(ctx, d)
	if err != nil || len(report.Alerts) != 3 || report.Alerts[0].Kind != "Unusual spending" || report.Alerts[1].Kind != "Possible duplicate" || report.Alerts[2].Kind != "Recurring price change" {
		t.Fatal(report, err)
	}
	if a := report.Alerts[1]; a.AccountKey != "a" || a.ID != "4" {
		t.Fatal("duplicate alert should point at the second charge", a)
	}
	only := [][2]string{}
	for _, a := range report.Alerts {
		only = append(only, [2]string{a.AccountKey, a.ID})
	}
	flagged, n, _, err := ledger.ListTransactions(ctx, d, ledger.TransactionFilter{Only: only})
	if err != nil || n != 3 || flagged[0].ID != "5" {
		t.Fatal(flagged, n, err)
	}
	if _, n, _, err := ledger.ListTransactions(ctx, d, ledger.TransactionFilter{Only: [][2]string{}}); err != nil || n != 0 {
		t.Fatal("an empty Only list should match nothing", n, err)
	}
	now := time.Date(2026, 4, 1, 0, 0, 0, 0, time.UTC)
	if !strings.Contains(report.Brief(now, true), "Spending 28") || !strings.Contains(report.Answer("last month", now), "Uncategorized · 28 USD") {
		t.Fatal(report)
	}
}
func TestTargetUpdate(t *testing.T) {
	ctx := t.Context()
	d := fixture(t, `('a','x',1,NULL,'1','Pay',0)`)
	target := ledger.Target{Name: "Trip", Kind: "goal", Currency: "USD", Target: "500", Saved: "10"}
	for _, n := range []string{"10", "25"} {
		target.Saved = n
		if err := ledger.SaveTarget(ctx, d, target, false); err != nil {
			t.Fatal(err)
		}
	}
	list, err := ledger.Targets(ctx, d)
	if err != nil || len(list) != 1 || list[0].Saved != "25" {
		t.Fatal(list, err)
	}
	if err := ledger.SaveTarget(ctx, d, target, true); err != nil {
		t.Fatal(err)
	}
	list, err = ledger.Targets(ctx, d)
	if err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
}
