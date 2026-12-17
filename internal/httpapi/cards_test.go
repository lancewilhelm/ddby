package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
)

func TestCardRoutes(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`INSERT INTO accounts VALUES('p','Platinum Card® (1006)','American Express','USD','-1',NULL,1);
 INSERT INTO account_settings(account_key,account_type) VALUES('p','credit_card')`); err != nil {
		t.Fatal(err)
	}
	s := New(Options{DB: d})
	call := func(method, path, body string, status int) string {
		t.Helper()
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest(method, path, strings.NewReader(body)))
		if rec.Code != status {
			t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	call("PUT", "/api/cards/link", `{"account":"p","product":"amex-platinum","owner":"Lance","anniversary":13}`, 400)
	call("PUT", "/api/cards/link", `{"account":"p","product":"amex-platinum","owner":"Lance","anniversary":3}`, 200)
	call("POST", "/api/cards/uses", `{"account":"p","benefit":"uber-cash","amount":"15","date":"2000-01-01"}`, 200)
	call("POST", "/api/cards/uses", `{"account":"q","benefit":"uber-cash","amount":"15","date":"2000-01-01"}`, 404)
	var report struct {
		Cards []struct {
			Account string
			Owner   string
		}
		Owners []string
	}
	if err := json.Unmarshal([]byte(call("GET", "/api/cards?owner=lance", "", 200)), &report); err != nil {
		t.Fatal(err)
	}
	if len(report.Cards) != 1 || report.Cards[0].Owner != "Lance" || report.Owners[0] != "Lance" {
		t.Fatalf("%+v", report)
	}
	call("DELETE", "/api/cards/link", `{"account":"p"}`, 200)
	if body := call("GET", "/api/cards", "", 200); !strings.Contains(body, `"cards":[]`) {
		t.Fatal(body)
	}
}
