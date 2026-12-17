package httpapi

import (
	"encoding/csv"
	"github.com/lancewilhelm/ddby/internal/decimal"
	"github.com/lancewilhelm/ddby/internal/ledger"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func filter(r *http.Request) ledger.TransactionFilter {
	q := r.URL.Query()
	offset, _ := strconv.Atoi(q.Get("offset"))
	return ledger.TransactionFilter{Currency: q.Get("currency"), Account: q.Get("account"), Search: q.Get("search"), Direction: q.Get("direction"), Month: q.Get("month"), Offset: offset, Category: q.Get("category")}
}

// transactionFilter adds the Flagged view, which lists the transactions that
// raised a payment alert.
func (s *Server) transactionFilter(r *http.Request) (ledger.TransactionFilter, error) {
	f := filter(r)
	if r.URL.Query().Get("view") != "flagged" {
		return f, nil
	}
	report, err := ledger.Insights(r.Context(), s.db)
	if err != nil {
		return f, err
	}
	f.Only = make([][2]string, 0, len(report.Alerts))
	for _, a := range report.Alerts {
		f.Only = append(f.Only, [2]string{a.AccountKey, a.ID})
	}
	return f, nil
}
func (s *Server) reports(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/insights", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		result, err := ledger.Insights(r.Context(), s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, result)
	}))
	mux.HandleFunc("GET /api/changes", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		from, _ := strconv.ParseInt(r.URL.Query().Get("from"), 10, 64)
		to, _ := strconv.ParseInt(r.URL.Query().Get("to"), 10, 64)
		result, err := ledger.Changes(r.Context(), s.db, from, to)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, result)
	}))
	mux.HandleFunc("GET /api/rules", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		result, err := ledger.Rules(r.Context(), s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, result)
	}))
	mux.HandleFunc("PUT /api/category", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		var edit ledger.CategoryEdit
		if !decodeJSONBody(w, r, &edit) {
			return
		}
		if err := ledger.SetCategory(r.Context(), s.db, edit); err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("PUT /api/note", s.wrapAPI(func(w http.ResponseWriter, r *http.Request) {
		var edit ledger.NoteEdit
		if !decodeJSONBody(w, r, &edit) {
			return
		}
		if err := ledger.SetNote(r.Context(), s.db, edit); err != nil {
			s.writeDomainError(w, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"ok": true})
	}))
	mux.HandleFunc("GET /api/transactions.csv", s.wrapAPI(s.export))
	mux.HandleFunc("GET /api/net-worth.csv", s.wrapAPI(s.export))
}

// Avoid spreadsheet formula evaluation of merchant or user supplied text.
func cell(v string) string {
	if strings.HasPrefix(v, "\t") || strings.HasPrefix(v, "\r") || strings.HasPrefix(v, "\n") || strings.ContainsAny(first(strings.TrimSpace(v)), "=+-@") {
		return "'" + v
	}
	return v
}
func first(s string) string {
	if s == "" {
		return ""
	}
	return s[:1]
}
func numeric(v string) string {
	if _, err := decimal.Parse(v); err != nil {
		return cell(v)
	}
	return v
}
func (s *Server) export(w http.ResponseWriter, r *http.Request) {
	name := strings.TrimPrefix(r.URL.Path, "/api/")
	var records [][]string
	if name == "transactions.csv" {
		f, err := s.transactionFilter(r)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		f.All = true
		rows, _, _, err := ledger.ListTransactions(r.Context(), s.db, f)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		records = append(records, []string{"Date (UTC)", "Account", "Institution", "Description", "Category", "Amount", "Currency", "Pending", "Note"})
		for _, t := range rows {
			records = append(records, []string{time.Unix(t.Posted, 0).UTC().Format(time.RFC3339), cell(t.AccountName), cell(t.Institution), cell(t.Description), cell(t.Category), numeric(t.Amount), cell(t.Currency), strconv.Itoa(t.Pending), cell(t.Note)})
		}
	} else {
		rows, err := ledger.ListNetWorthHistory(r.Context(), s.db)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		records = append(records, []string{"Captured (UTC)", "Reason", "Currency", "Assets", "Liabilities", "Net worth", "Accounts"})
		for _, snap := range rows {
			stamp := time.UnixMilli(snap.CapturedAt).UTC().Format(time.RFC3339Nano)
			if len(snap.Totals) == 0 {
				records = append(records, []string{stamp, cell(snap.Reason), "", "", "", "", "0"})
			}
			for _, t := range snap.Totals {
				records = append(records, []string{stamp, cell(snap.Reason), cell(t.Currency), t.Assets, t.Liabilities, t.NetWorth, strconv.Itoa(t.AccountCount)})
			}
		}
	}
	w.Header().Set("Content-Disposition", "attachment; filename="+name)
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	if err := csv.NewWriter(w).WriteAll(records); err != nil {
		s.logger.Warn("CSV export interrupted", "error", err)
	}
}
