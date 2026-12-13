package httpapi

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/integrations"
)

func TestAssistantDataBoundary(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`INSERT INTO accounts VALUES ('bank','Private account','Bank','USD','200',NULL,1);
 INSERT INTO transactions VALUES('bank','id',1767225600,NULL,'-15','Sensitive description',0)`); err != nil {
		t.Fatal(err)
	}
	payloads := make(chan string, 4)
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		payloads <- string(data)
		io.WriteString(w, `{"message":{"content":"Shopping"}}`)
	}))
	defer model.Close()
	s := New(Options{DB: d, AI: integrations.AI{URL: model.URL, Model: "local"}})
	call := func(input string) string {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("POST", "/api/assistant", strings.NewReader(input)))
		if rec.Code != 200 {
			t.Fatal(rec.Body)
		}
		return rec.Body.String()
	}
	if !strings.Contains(call(`{"question":"What did I spend in January 2026?"}`), "Spending 15") || len(payloads) != 0 {
		t.Fatal("local lookup contacted a model")
	}
	call(`{"merchant":"Shop"}`)
	if body := <-payloads; strings.Contains(body, "Sensitive") || strings.Contains(body, "-15") {
		t.Fatal(body)
	}
	call(`{"interpret":true,"question":"Spending in January 2026?"}`)
	if body := <-payloads; strings.Contains(body, "Sensitive") || strings.Contains(body, "Private account") || strings.Contains(body, "dailySpending") || !strings.Contains(body, "spending") {
		t.Fatal(body)
	}
	var overrides int
	if err := d.QueryRow("SELECT count(*) FROM category_overrides").Scan(&overrides); err != nil || overrides != 0 {
		t.Fatal("model wrote to ledger")
	}
}
