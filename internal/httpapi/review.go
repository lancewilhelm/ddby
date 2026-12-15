package httpapi

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

type classification struct {
	Index      int    `json:"index"`
	Category   string `json:"category"`
	Confidence string `json:"confidence"`
}

// Reject partial, duplicate and invented answers before associating any
// model response with a transaction. Only the caller can approve a draft.
func classifications(answer string, n int) ([]classification, bool) {
	var result []classification
	answer = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(answer, "```json"), "```"))
	if json.Unmarshal([]byte(answer), &result) != nil || len(result) != n {
		return nil, false
	}
	ordered := make([]classification, n)
	for _, v := range result {
		if v.Index < 1 || v.Index > n || ordered[v.Index-1].Index != 0 || !slices.Contains(ledger.StandardCategories, v.Category) || !slices.Contains([]string{"High", "Medium", "Low"}, v.Confidence) {
			return nil, false
		}
		if v.Category == "Transfers" && v.Confidence == "High" {
			v.Confidence = "Medium"
		}
		if v.Category == "Other" {
			v.Confidence = "Low"
		}
		ordered[v.Index-1] = v
	}
	return ordered, true
}

func (s *Server) reviewRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/review/rules", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		rules, err := ledger.LearnedRules(r.Context(), s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, rules)
	}))
	mux.HandleFunc("PUT /api/review/rules", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		var edit ledger.LearnedEdit
		if !decodeJSONBody(w, r, &edit) {
			return
		}
		if err := ledger.SetLearnedRule(r.Context(), s.db, edit); err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, true)
	}))
	mux.HandleFunc("PUT /api/settings/categorization", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		var input struct{ Enabled *bool }
		if !decodeJSONBody(w, r, &input) {
			return
		}
		if input.Enabled == nil {
			writeJSON(w, 400, map[string]string{"error": "Choose whether to categorize new transactions."})
			return
		}
		if _, err := s.db.ExecContext(r.Context(), "INSERT OR REPLACE INTO category_preferences VALUES(1,?)", *input.Enabled); err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, *input.Enabled)
	}))
	mux.HandleFunc("PUT /api/review/approve", s.wrapAPI(s.approveReview))
	mux.HandleFunc("POST /api/review/suggest", s.wrapAPI(s.startSuggest))
	mux.HandleFunc("GET /api/review/suggest", s.wrapAPI(s.getSuggest))
	mux.HandleFunc("DELETE /api/review/suggest", s.wrapAPI(s.stopSuggest))
	mux.HandleFunc("DELETE /api/review/suggestions", s.wrapAPI(s.clearSuggestions))
}

func (s *Server) approveReview(w http.ResponseWriter, r *http.Request) {
	var edits []struct {
		Account, ID, Category, Source, Current, Description, Amount string
		Posted                                                      int64
	}
	if !decodeLimitedBody(w, r, &edits, 2<<20) {
		return
	}
	if len(edits) == 0 || len(edits) > 5000 {
		writeJSON(w, 400, map[string]string{"error": "Choose between 1 and 5,000 transactions."})
		return
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	defer tx.Rollback()
	for _, e := range edits {
		var current, source string
		err := tx.QueryRowContext(ctx, `SELECT category,source FROM entries WHERE account_key=? AND id=? AND description=? AND posted=? AND amount=? AND pending=0 AND source IN ('Unmatched','Automatic','Manual','Rule')`, e.Account, e.ID, e.Description, e.Posted, e.Amount).Scan(&current, &source)
		if err != nil && err != sql.ErrNoRows {
			s.writeDomainError(w, err)
			return
		}
		if err == sql.ErrNoRows || source != e.Source || current != e.Current || strings.TrimSpace(e.Category) == "" {
			writeJSON(w, 409, map[string]string{"error": "A transaction changed. Nothing was saved. Reload Transactions and try again."})
			return
		}
		if err := ledger.SetCategory(ctx, tx, ledger.CategoryEdit{Account: e.Account, ID: e.ID, Category: e.Category}); err != nil {
			s.writeDomainError(w, err)
			return
		}
	}
	if err := tx.Commit(); err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, 200, len(edits))
}
