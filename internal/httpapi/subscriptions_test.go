package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
)

func TestSubscriptionRoutes(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`INSERT INTO accounts VALUES('a','Card','Bank','USD','-1',NULL,1772323200);
 INSERT INTO transactions VALUES('a','1',1772323200,NULL,'-20','NETFLIX.COM',0)`); err != nil {
		t.Fatal(err)
	}
	s := New(Options{DB: d})
	call := func(method, body string, status int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(method, "/api/subscriptions", strings.NewReader(body)))
		if rec.Code != status {
			t.Fatalf("%s: %d %s", method, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	if body := call("GET", "", 200); !strings.Contains(body, `"status":"possible"`) {
		t.Fatal(body)
	}
	call("PUT", `{"account":"a","id":"1","status":"nope"}`, 400)
	call("PUT", `{"account":"a","id":"2","status":"confirmed"}`, 404)
	call("PUT", `{"account":"a","id":"1","status":"confirmed"}`, 200)
	if body := call("GET", "", 200); !strings.Contains(body, `"confirmedYearly":"240"`) {
		t.Fatal(body)
	}
}
