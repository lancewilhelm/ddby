package ledger_test

import (
	"slices"
	"testing"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

func TestCategoryNamesAcrossLedger(t *testing.T) {
	d := fixture(t, `('a','1',1,NULL,'-4','Cafe',0),('a','2',2,NULL,'-2','Shop',0),('b','3',3,NULL,'-5','Other',0)`)
	_, err := d.Exec(`INSERT INTO category_overrides VALUES ('a','1','Coffee Break');
 INSERT INTO allocations VALUES ('a','2','Hardware','-1'), ('a','2','groceries','-1');
 INSERT INTO automatic_categories VALUES ('b','3','My Custom Category',3);
 INSERT INTO category_rules VALUES ('food','Eating Out'),('cafe','Coffee Break')`)
	if err != nil {
		t.Fatal(err)
	}
	names, err := ledger.CategoryNames(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	expected := append(slices.Clone(ledger.StandardCategories), "Coffee Break", "Eating Out", "Hardware", "My Custom Category")
	if !slices.Equal(names, expected) {
		t.Fatalf("unexpected suggestions %v", names)
	}
}
