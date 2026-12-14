package simplefin_test

import (
	"github.com/lancewilhelm/ddby/internal/ledger"
	"github.com/lancewilhelm/ddby/internal/simplefin"
	"testing"
)

func TestAutomaticCategoriesOnSync(t *testing.T) {
	d := openMemDB(t)
	ctx := t.Context()
	a := simplefin.RawAccount{ID: strPtr("checking"), Name: strPtr("Checking"), Org: &simplefin.Org{Domain: "example.bank"}, Currency: strPtr("USD"), Balance: strPtr("123.45"), BalanceDate: i64F64Ptr(testNow)}
	add := func(id, amount string, pending bool) {
		a.Transactions = append(a.Transactions, simplefin.RawTransaction{ID: strPtr(id), Posted: i64F64Ptr(testNow - 100), Amount: strPtr(amount), Description: strPtr("Green Market #1234"), Pending: pending})
	}
	sync := func() {
		t.Helper()
		if err := simplefin.SaveImport(ctx, d, &simplefin.AccountSet{Accounts: []simplefin.RawAccount{a}}, 1, 2, "sync", simplefin.SaveOptions{ReplacePending: true}); err != nil {
			t.Fatal(err)
		}
	}
	exec := func(sql string) {
		t.Helper()
		if _, err := d.Exec(sql); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id, source, category string) {
		t.Helper()
		var gotSource, gotCategory string
		if err := d.QueryRow("select source,category from entries where id=?", id).Scan(&gotSource, &gotCategory); err != nil || source != gotSource || category != gotCategory {
			t.Fatal(id, gotSource, gotCategory, err)
		}
	}
	for _, id := range []string{"one", "two", "three"} {
		add(id, "-4", false)
	}
	sync()
	exec("INSERT INTO category_overrides SELECT account_key,id,'Groceries' FROM transactions")
	add("previous", "-4", false)
	sync()
	check("previous", "Unmatched", "Uncategorized")
	exec("INSERT INTO category_preferences VALUES(1,1)")
	add("new", "-5", false)
	add("refund", "5", false)
	add("hold", "-3", true)
	sync()
	sync()
	check("previous", "Unmatched", "Uncategorized")
	check("new", "Automatic", "Groceries")
	check("refund", "Unmatched", "Uncategorized")
	check("hold", "Unmatched", "Uncategorized")
	audit, err := ledger.ReviewItems(ctx, d, true)
	if err != nil || len(audit) != 4 {
		t.Fatal(audit, err)
	}
	inbox, err := ledger.Inbox(ctx, d)
	if err != nil || len(inbox) != 2 {
		t.Fatal(inbox, err)
	}
	for _, s := range inbox {
		if s.ID == "previous" && (s.Approvals != 3 || s.Confidence != "High") {
			t.Fatal("automatic choice trained itself", s)
		}
		if s.ID == "refund" && s.Category != "" {
			t.Fatal("debit suggestion used for credit")
		}
	}
	exec("INSERT INTO category_rules VALUES('green market','Shopping')")
	check("new", "Rule", "Shopping")
	exec("DELETE FROM category_rules; INSERT INTO category_overrides SELECT account_key,id,'Services' FROM transactions WHERE id='new'")
	check("new", "Manual", "Services")
	add("conflict", "-8", false)
	sync()
	check("conflict", "Unmatched", "Uncategorized")
	exec("DELETE FROM category_overrides WHERE id='new'")
	check("new", "Unmatched", "Uncategorized")
	a.Transactions[6].Pending = false
	sync()
	check("hold", "Automatic", "Groceries")
}
