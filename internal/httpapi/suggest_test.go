package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/lancewilhelm/ddby/internal/db"
	"github.com/lancewilhelm/ddby/internal/integrations"
	"github.com/lancewilhelm/ddby/internal/ledger"
)

func waitForSuggest(t *testing.T, s *Server, check func(SuggestStatus) bool) SuggestStatus {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, httptest.NewRequest("GET", "/api/review/suggest", nil))
		if rec.Code != 200 {
			t.Fatalf("GET /api/review/suggest: %d %s", rec.Code, rec.Body)
		}
		var status SuggestStatus
		if err := json.Unmarshal(rec.Body.Bytes(), &status); err != nil {
			t.Fatal(err)
		}
		if check(status) {
			return status
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out waiting for suggest status")
	return SuggestStatus{}
}

func TestBackgroundSuggestPersistsAcrossBatches(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	if _, err := d.Exec(`INSERT INTO accounts VALUES('a','Checking','Bank','USD','100',NULL,1)`); err != nil {
		t.Fatal(err)
	}
	type ref struct {
		Account string `json:"account"`
		ID      string `json:"id"`
	}
	var refs []ref
	for i := 1; i <= 14; i++ {
		id := fmt.Sprintf("t%d", i)
		desc := fmt.Sprintf("Merchant %02d #1234", i)
		if _, err := d.Exec(`INSERT INTO transactions VALUES('a',?,?,NULL,'-10',?,0)`, id, int64(i), desc); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref{Account: "a", ID: id})
	}
	// Add a second transaction sharing the first merchant's normalized name.
	if _, err := d.Exec(`INSERT INTO transactions VALUES('a','t1b',15,NULL,'-12','Merchant 01 #9999',0)`); err != nil {
		t.Fatal(err)
	}
	refs = append(refs, ref{Account: "a", ID: "t1b"})

	var batches atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		batches.Add(1)
		var req struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Fatal(err)
		}
		var indexed map[string]suggestItem
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &indexed); err != nil {
			t.Fatal(err)
		}
		out := make([]classification, 0, len(indexed))
		for i := 1; i <= len(indexed); i++ {
			out = append(out, classification{Index: i, Category: "Groceries", Confidence: "High"})
		}
		content, _ := json.Marshal(out)
		resp, _ := json.Marshal(map[string]any{"message": map[string]string{"content": string(content)}})
		w.Write(resp)
	}))
	defer model.Close()

	s := New(Options{DB: d, AI: integrations.AI{URL: model.URL, Model: "local"}})
	defer s.Close()

	body, _ := json.Marshal(map[string]any{"items": refs, "provider": "server", "audit": false})
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("POST", "/api/review/suggest", strings.NewReader(string(body))))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body)
	}

	final := waitForSuggest(t, s, func(st SuggestStatus) bool { return !st.Running })
	if !final.Done || final.Stopped || final.Error != "" || final.Completed != 14 || final.Total != 14 {
		t.Fatalf("unexpected final status: %+v", final)
	}
	if batches.Load() != 2 {
		t.Fatalf("expected 2 batches for 14 distinct merchants, got %d", batches.Load())
	}

	// Ensure suggestions are persisted in SQLite and returned by GET /api/review without saving overrides.
	var overrides int
	if err := d.QueryRow("SELECT count(*) FROM category_overrides").Scan(&overrides); err != nil || overrides != 0 {
		t.Fatalf("expected 0 overrides, got %d (%v)", overrides, err)
	}
	reviewRec := httptest.NewRecorder()
	s.ServeHTTP(reviewRec, httptest.NewRequest("GET", "/api/review", nil))
	if reviewRec.Code != 200 {
		t.Fatalf("GET /api/review: %d %s", reviewRec.Code, reviewRec.Body)
	}
	var payload struct {
		Items   []ledger.Suggestion `json:"items"`
		Suggest SuggestStatus       `json:"suggest"`
	}
	if err := json.Unmarshal(reviewRec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Items) != 15 || !payload.Suggest.Done || payload.Suggest.Completed != 14 {
		t.Fatalf("unexpected review payload: %d items, suggest %+v", len(payload.Items), payload.Suggest)
	}
	for _, item := range payload.Items {
		if item.AICategory != "Groceries" || item.AIConfidence != "High" || item.Category != "" {
			t.Fatalf("unexpected item suggestion: %+v", item)
		}
	}

	// Automatic categorization must never promote unsaved AI estimates.
	if _, err := d.Exec("INSERT INTO category_preferences VALUES(1,1)"); err != nil {
		t.Fatal(err)
	}
	tx, err := d.BeginTx(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := ledger.CategorizeNew(t.Context(), tx, 0); err != nil {
		tx.Rollback()
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	var autoCount int
	if err := d.QueryRow("SELECT count(*) FROM automatic_categories").Scan(&autoCount); err != nil || autoCount != 0 {
		t.Fatalf("AI estimate leaked into automatic_categories: %d (%v)", autoCount, err)
	}

	// Approving one transaction clears its AI suggestion via trigger while keeping the rest.
	approveBody := `[{"account":"a","id":"t1","amount":"-10","description":"Merchant 01 #1234","posted":1,"current":"Uncategorized","source":"Unmatched","category":"Groceries"}]`
	approveRec := httptest.NewRecorder()
	s.ServeHTTP(approveRec, httptest.NewRequest("PUT", "/api/review/approve", strings.NewReader(approveBody)))
	if approveRec.Code != 200 {
		t.Fatalf("approve failed: %d %s", approveRec.Code, approveRec.Body)
	}
	var remaining int
	if err := d.QueryRow("SELECT count(*) FROM ai_suggestions WHERE audit=0").Scan(&remaining); err != nil || remaining != 14 {
		t.Fatalf("expected 14 remaining AI suggestions, got %d (%v)", remaining, err)
	}

	// Clearing Inbox AI suggestions removes the rest.
	clearRec := httptest.NewRecorder()
	s.ServeHTTP(clearRec, httptest.NewRequest("DELETE", "/api/review/suggestions", strings.NewReader("{}")))
	if clearRec.Code != 200 {
		t.Fatalf("clear failed: %d %s", clearRec.Code, clearRec.Body)
	}
	if err := d.QueryRow("SELECT count(*) FROM ai_suggestions WHERE audit=0").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatalf("expected 0 remaining AI suggestions after clear, got %d (%v)", remaining, err)
	}
}

func TestBackgroundSuggestStopKeepsCompletedBatch(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	if _, err := d.Exec(`INSERT INTO accounts VALUES('a','Checking','Bank','USD','100',NULL,1)`); err != nil {
		t.Fatal(err)
	}
	type ref struct {
		Account string `json:"account"`
		ID      string `json:"id"`
	}
	var refs []ref
	for i := 1; i <= 14; i++ {
		id := fmt.Sprintf("t%d", i)
		if _, err := d.Exec(`INSERT INTO transactions VALUES('a',?,?,NULL,'-5',?,0)`, id, int64(i), fmt.Sprintf("Shop %02d", i)); err != nil {
			t.Fatal(err)
		}
		refs = append(refs, ref{Account: "a", ID: id})
	}

	batch2Started := make(chan struct{})
	releaseBatch2 := make(chan struct{})
	var callNum atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := callNum.Add(1)
		if n == 2 {
			close(batch2Started)
			select {
			case <-r.Context().Done():
			case <-releaseBatch2:
			}
			return
		}
		out := make([]classification, 0, 12)
		for i := 1; i <= 12; i++ {
			out = append(out, classification{Index: i, Category: "Shopping", Confidence: "Medium"})
		}
		content, _ := json.Marshal(out)
		resp, _ := json.Marshal(map[string]any{"message": map[string]string{"content": string(content)}})
		w.Write(resp)
	}))
	defer model.Close()
	defer close(releaseBatch2)

	s := New(Options{DB: d, AI: integrations.AI{URL: model.URL, Model: "local"}})
	defer s.Close()

	body, _ := json.Marshal(map[string]any{"items": refs, "provider": "server", "audit": false})
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("POST", "/api/review/suggest", strings.NewReader(string(body))))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body)
	}

	<-batch2Started
	// Concurrent start while running must return 409.
	conflictRec := httptest.NewRecorder()
	s.ServeHTTP(conflictRec, httptest.NewRequest("POST", "/api/review/suggest", strings.NewReader(string(body))))
	if conflictRec.Code != http.StatusConflict {
		t.Fatalf("expected 409 while running, got %d: %s", conflictRec.Code, conflictRec.Body)
	}

	// Clearing while running must also return 409.
	clearConflict := httptest.NewRecorder()
	s.ServeHTTP(clearConflict, httptest.NewRequest("DELETE", "/api/review/suggestions", strings.NewReader("{}")))
	if clearConflict.Code != http.StatusConflict {
		t.Fatalf("expected 409 clearing while running, got %d: %s", clearConflict.Code, clearConflict.Body)
	}

	stopRec := httptest.NewRecorder()
	s.ServeHTTP(stopRec, httptest.NewRequest("DELETE", "/api/review/suggest", strings.NewReader("{}")))
	if stopRec.Code != 200 {
		t.Fatalf("stop failed: %d %s", stopRec.Code, stopRec.Body)
	}
	var stopped SuggestStatus
	if err := json.Unmarshal(stopRec.Body.Bytes(), &stopped); err != nil {
		t.Fatal(err)
	}
	if stopped.Running || !stopped.Stopped || stopped.Completed != 12 || stopped.Total != 14 {
		t.Fatalf("unexpected stopped status: %+v", stopped)
	}

	var saved int
	if err := d.QueryRow("SELECT count(*) FROM ai_suggestions WHERE audit=0").Scan(&saved); err != nil || saved != 12 {
		t.Fatalf("expected 12 saved suggestions from batch 1, got %d (%v)", saved, err)
	}
}

func TestBackgroundSuggestAuditSeparationAndValidation(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()

	if _, err := d.Exec(`INSERT INTO accounts VALUES('a','Checking','Bank','USD','100',NULL,1);
 INSERT INTO transactions VALUES('a','saved',1,NULL,'-15','Corner Cafe',0),('a','inbox',2,NULL,'-9','Corner Cafe',0);
 INSERT INTO category_overrides VALUES('a','saved','Shopping')`); err != nil {
		t.Fatal(err)
	}

	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"message":{"content":"[{\"index\":1,\"category\":\"Dining & Drinks\",\"confidence\":\"High\"}]"}}`)
	}))
	defer model.Close()

	s := New(Options{DB: d, AI: integrations.AI{URL: model.URL, Model: "local"}})
	defer s.Close()

	// Stale provider returns 409.
	stale := httptest.NewRecorder()
	s.ServeHTTP(stale, httptest.NewRequest("POST", "/api/review/suggest", strings.NewReader(`{"items":[{"account":"a","id":"saved"}],"provider":"openai","audit":true}`)))
	if stale.Code != http.StatusConflict {
		t.Fatalf("expected 409 for stale provider, got %d: %s", stale.Code, stale.Body)
	}

	// Run audit suggestion on 'saved'.
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("POST", "/api/review/suggest", strings.NewReader(`{"items":[{"account":"a","id":"saved"}],"provider":"server","audit":true}`)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body)
	}
	waitForSuggest(t, s, func(st SuggestStatus) bool { return !st.Running })

	// Audit view shows both original category and persisted AI proposal.
	auditRec := httptest.NewRecorder()
	s.ServeHTTP(auditRec, httptest.NewRequest("GET", "/api/review?audit=1", nil))
	var auditPayload struct {
		Items []ledger.Suggestion `json:"items"`
	}
	if err := json.Unmarshal(auditRec.Body.Bytes(), &auditPayload); err != nil {
		t.Fatal(err)
	}
	if len(auditPayload.Items) != 1 || auditPayload.Items[0].Category != "Shopping" || auditPayload.Items[0].AICategory != "Dining & Drinks" {
		t.Fatalf("unexpected audit item: %+v", auditPayload.Items)
	}

	// Inbox item with the same merchant does not inherit the audit suggestion.
	inboxRec := httptest.NewRecorder()
	s.ServeHTTP(inboxRec, httptest.NewRequest("GET", "/api/review", nil))
	var inboxPayload struct {
		Items []ledger.Suggestion `json:"items"`
	}
	if err := json.Unmarshal(inboxRec.Body.Bytes(), &inboxPayload); err != nil {
		t.Fatal(err)
	}
	if len(inboxPayload.Items) != 1 || inboxPayload.Items[0].AICategory != "" {
		t.Fatalf("audit suggestion leaked into inbox: %+v", inboxPayload.Items)
	}

	// Confirming the audit change clears its AI suggestion via trigger.
	confirmBody := `[{"account":"a","id":"saved","amount":"-15","description":"Corner Cafe","posted":1,"current":"Shopping","source":"Manual","category":"Dining & Drinks"}]`
	confirmRec := httptest.NewRecorder()
	s.ServeHTTP(confirmRec, httptest.NewRequest("PUT", "/api/review/approve", strings.NewReader(confirmBody)))
	if confirmRec.Code != 200 {
		t.Fatalf("confirm failed: %d %s", confirmRec.Code, confirmRec.Body)
	}
	var count int
	if err := d.QueryRow("SELECT count(*) FROM ai_suggestions WHERE audit=1").Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected audit AI suggestion to clear on confirm, got %d (%v)", count, err)
	}
}

func TestSuggestSendsNotesWithMerchants(t *testing.T) {
	d, _, err := db.Open(t.Context(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if _, err := d.Exec(`INSERT INTO accounts VALUES('a','Checking','Bank','USD','100',NULL,1);
 INSERT INTO transactions VALUES('a','p1',1,NULL,'-25','PAYPAL *INST XFER',0),('a','p2',2,NULL,'-9','PAYPAL *INST XFER',0),('a','p3',3,NULL,'-14','PAYPAL *INST XFER',0)`); err != nil {
		t.Fatal(err)
	}
	if err := ledger.SetNote(t.Context(), d, ledger.NoteEdit{Account: "a", ID: "p1", Note: "Birthday gift for Sam"}); err != nil {
		t.Fatal(err)
	}

	var sent atomic.Value
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Messages []struct{ Content string } `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var indexed map[string]suggestItem
		if err := json.Unmarshal([]byte(req.Messages[1].Content), &indexed); err != nil {
			t.Error(err)
			return
		}
		sent.Store(indexed)
		out := []classification{}
		for i := 1; i <= len(indexed); i++ {
			category := "Shopping"
			if indexed[fmt.Sprint(i)].Note != "" {
				category = "Gifts & Donations"
			}
			out = append(out, classification{Index: i, Category: category, Confidence: "High"})
		}
		content, _ := json.Marshal(out)
		resp, _ := json.Marshal(map[string]any{"message": map[string]string{"content": string(content)}})
		w.Write(resp)
	}))
	defer model.Close()

	s := New(Options{DB: d, AI: integrations.AI{URL: model.URL, Model: "local"}})
	defer s.Close()
	body := `{"provider":"server","items":[{"account":"a","id":"p1"},{"account":"a","id":"p2"},{"account":"a","id":"p3"}]}`
	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("POST", "/api/review/suggest", strings.NewReader(body)))
	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body)
	}
	final := waitForSuggest(t, s, func(st SuggestStatus) bool { return !st.Running })
	if !final.Done || final.Total != 2 {
		t.Fatalf("expected one noted and one plain group, got %+v", final)
	}
	indexed, _ := sent.Load().(map[string]suggestItem)
	want := map[string]suggestItem{"1": {Merchant: "PAYPAL *INST XFER", Note: "Birthday gift for Sam"}, "2": {Merchant: "PAYPAL *INST XFER"}}
	if fmt.Sprint(indexed) != fmt.Sprint(want) {
		t.Fatalf("model received %v, want %v", indexed, want)
	}

	items, err := ledger.Inbox(t.Context(), d)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, item := range items {
		got[item.ID] = item.AICategory + "|" + item.Note
	}
	if got["p1"] != "Gifts & Donations|Birthday gift for Sam" || got["p2"] != "Shopping|" || got["p3"] != "Shopping|" {
		t.Fatalf("unexpected suggestions %v", got)
	}

	// Changing a note discards the estimate that was made without it.
	if err := ledger.SetNote(t.Context(), d, ledger.NoteEdit{Account: "a", ID: "p2", Note: "Phone case"}); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := d.QueryRow("SELECT count(*) FROM ai_suggestions WHERE id='p2'").Scan(&left); err != nil || left != 0 {
		t.Fatalf("note change left %d estimates (%v)", left, err)
	}
}
