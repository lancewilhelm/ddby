package ledger_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

func TestTransactionNotes(t *testing.T) {
	d := fixture(t, `('a','1',1,NULL,'-12.50','PAYPAL *INST XFER',0),('a','2',2,NULL,'-4','Cafe',0),('a','3',3,NULL,'-9','PAYPAL *PENDING',1)`)
	ctx := t.Context()
	if err := ledger.SetNote(ctx, d, ledger.NoteEdit{Account: "a", ID: "1", Note: "  Birthday gift\r\nfor Sam  "}); err != nil {
		t.Fatal(err)
	}
	rows, _, _, err := ledger.ListTransactions(ctx, d, ledger.TransactionFilter{Search: "birthday"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].ID != "1" || rows[0].Note != "Birthday gift\nfor Sam" {
		t.Fatalf("search by note returned %+v", rows)
	}
	rows, count, _, err := ledger.ListTransactions(ctx, d, ledger.TransactionFilter{Search: "cafe"})
	if err != nil || count != 1 || rows[0].Note != "" {
		t.Fatalf("search by description returned %+v, %d, %v", rows, count, err)
	}

	var validation *ledger.ValidationError
	if err := ledger.SetNote(ctx, d, ledger.NoteEdit{Account: "a", ID: "3", Note: "Lunch"}); !errors.As(err, &validation) {
		t.Fatalf("pending note: %v", err)
	}
	if err := ledger.SetNote(ctx, d, ledger.NoteEdit{Account: "a", ID: "2", Note: strings.Repeat("é", ledger.MaxNoteLength+1)}); !errors.As(err, &validation) {
		t.Fatalf("long note: %v", err)
	}
	if err := ledger.SetNote(ctx, d, ledger.NoteEdit{Account: "a", ID: "2", Note: "bad\x00note"}); !errors.As(err, &validation) {
		t.Fatalf("control character: %v", err)
	}

	if err := ledger.SetNote(ctx, d, ledger.NoteEdit{Account: "a", ID: "1", Note: " "}); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.QueryRow("SELECT count(*) FROM transaction_notes").Scan(&left); err != nil || left != 0 {
		t.Fatalf("clearing left %d notes (%v)", left, err)
	}
}

func TestNotesFollowSplitsAndDeletion(t *testing.T) {
	d := fixture(t, `('a','1',1,NULL,'-10','PAYPAL',0)`)
	ctx := t.Context()
	if _, err := d.Exec(`INSERT INTO allocations VALUES ('a','1','Gifts','-6'),('a','1','Shopping','-4')`); err != nil {
		t.Fatal(err)
	}
	if err := ledger.SetNote(ctx, d, ledger.NoteEdit{Account: "a", ID: "1", Note: "Gift and wrapping"}); err != nil {
		t.Fatal(err)
	}
	rows, count, _, err := ledger.ListTransactions(ctx, d, ledger.TransactionFilter{Search: "wrapping"})
	if err != nil || count != 2 || rows[0].Note != "Gift and wrapping" || rows[1].Note != "Gift and wrapping" {
		t.Fatalf("split rows %+v, %d, %v", rows, count, err)
	}
	if _, err := d.Exec("DELETE FROM allocations; DELETE FROM transactions"); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.QueryRow("SELECT count(*) FROM transaction_notes").Scan(&left); err != nil || left != 0 {
		t.Fatalf("deleting the transaction left %d notes (%v)", left, err)
	}
}
