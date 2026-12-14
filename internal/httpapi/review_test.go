package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
)

func TestClassificationValidation(t *testing.T) {
	const first = `{"index":1,"confidence":"High","category":"Groceries"}`
	const second = `{"index":2,"confidence":"Low","category":"Other"}`
	results, ok := classifications("["+second+","+first+"]", 2)
	if !ok || results[0].Category != "Groceries" || results[1].Confidence != "Low" {
		t.Fatal(results)
	}
	if transfers, ok := classifications(`[{"index":1,"confidence":"High","category":"Transfers"}]`, 1); !ok || transfers[0].Confidence != "Medium" {
		t.Fatal(transfers)
	}
	for _, bad := range []string{"[" + first + "]", "[" + first + "," + first + "]", strings.Replace("["+first+","+second+"]", "Groceries", "Made up", 1), strings.Replace("["+first+","+second+"]", "High", "Certain", 1)} {
		if _, ok := classifications(bad, 2); ok {
			t.Fatal(bad)
		}
	}
}
func TestReviewApprovalsAtomic(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`INSERT INTO accounts VALUES('a','Cash','Bank','USD','100',NULL,1);
 INSERT INTO transactions VALUES('a','1',1,NULL,'-1','Cafe',0),('a','2',2,NULL,'-5','Market',0)`); err != nil {
		t.Fatal(err)
	}
	s := New(Options{DB: d})
	call := func(body string, status int) {
		t.Helper()
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("PUT", "/api/review/approve", strings.NewReader(body)))
		if rec.Code != status {
			t.Fatal(rec.Code, rec.Body)
		}
	}
	const request = `[{"account":"a","id":"1","amount":"-1","description":"Cafe","posted":1,"current":"Uncategorized","source":"Unmatched","category":"Dining & Drinks"},
 {"account":"a","id":"2","amount":"-5","description":"Market","posted":2,"current":"Uncategorized","source":"Unmatched","category":"Groceries"}]`
	call(strings.Replace(request, "Market", "Stale", 1), 409)
	call(request, 200)
	call(request, 409)
}
