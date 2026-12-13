package httpapi

import (
	"github.com/lancewilhelm/ddby/internal/ledger"
	"github.com/lancewilhelm/ddby/internal/tastytrade"
	"net/http"
	"time"
)

func (s *Server) tastyRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/tastytrade/setup", s.wrapAPI(s.tastySetup))
	mux.HandleFunc("GET /api/tastytrade/history", s.wrapAPI(s.tastyHistory))
	mux.HandleFunc("POST /api/tastytrade/sync", s.wrapAPI(s.tastySync))
	mux.HandleFunc("POST /api/tastytrade/preview", s.wrapAPI(s.tastyPreview))
	mux.HandleFunc("POST /api/tastytrade/link", s.wrapAPI(s.tastyLink))
	mux.HandleFunc("POST /api/tastytrade/unlink", s.wrapAPI(s.tastyLink))
}
func (s *Server) tastyHistory(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), `SELECT stamp,closing FROM tastytrade_history JOIN tastytrade_links USING(broker_id) WHERE account_key=? ORDER BY stamp`, r.URL.Query().Get("key"))
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	defer rows.Close()
	type point struct {
		Stamp int64  `json:"stamp"`
		Close string `json:"close"`
	}
	points := []point{}
	for rows.Next() {
		var p point
		if err := rows.Scan(&p.Stamp, &p.Close); err != nil {
			s.writeDomainError(w, err)
			return
		}
		points = append(points, p)
	}
	if err := rows.Err(); err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, 200, points)
}
func (s *Server) tastySync(w http.ResponseWriter, r *http.Request) {
	if !s.syncing.CompareAndSwap(false, true) {
		writeJSON(w, 409, map[string]string{"error": "Wait for the current sync to finish."})
		return
	}
	defer s.syncing.Store(false)
	client, err := s.tasty.WithFile(s.tastyFile)
	if err != nil || !client.Configured() {
		writeJSON(w, 400, map[string]string{"error": tastyConfigError})
		return
	}
	warnings, err := client.Refresh(r.Context(), s.db, nil)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"warnings": warnings})
}

func (s *Server) tastyPreview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := s.db.QueryContext(ctx, `SELECT broker_id FROM tastytrade_links
 JOIN account_settings USING(account_key)`)
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	defer rows.Close()
	used := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			s.writeDomainError(w, err)
			return
		}
		used[id] = true
	}
	if err := rows.Err(); err != nil {
		s.writeDomainError(w, err)
		return
	}
	client, err := s.tasty.WithFile(s.tastyFile)
	if err != nil {
		writeJSON(w, 500, map[string]string{"error": tastyConfigError})
		return
	}
	session, accounts, err := client.Open(ctx)
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	options := []map[string]any{}
	for _, a := range accounts {
		if used[a.ID()] {
			continue
		}
		b, err := session.Balance(ctx, a)
		item := map[string]any{"id": a.ID(), "label": a.Label()}
		if err != nil {
			item["error"] = err.Error()
		} else {
			item["net"] = b.Net.String()
			item["available"] = b.Available
			item["updated"] = b.Updated
		}
		options = append(options, item)
	}
	writeJSON(w, 200, options)
}
func (s *Server) tastyLink(w http.ResponseWriter, r *http.Request) {
	var l tastytrade.Link
	if !decodeJSONBody(w, r, &l) {
		return
	}
	if !s.syncing.CompareAndSwap(false, true) {
		writeJSON(w, 409, map[string]string{"error": "Wait for the current sync to finish."})
		return
	}
	defer s.syncing.Store(false)
	ctx := r.Context()
	if r.URL.Path == "/api/tastytrade/unlink" {
		tx, err := s.db.BeginTx(ctx, nil)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		defer tx.Rollback()
		if _, err = tx.ExecContext(ctx, "INSERT INTO tastytrade_paused SELECT broker_id FROM tastytrade_links WHERE account_key=?", l.Key); err != nil {
			s.writeDomainError(w, err)
			return
		}
		res, err := tx.ExecContext(ctx, "DELETE FROM tastytrade_links WHERE account_key=?", l.Key)
		if err != nil {
			s.writeDomainError(w, err)
			return
		}
		if n, _ := res.RowsAffected(); n != 1 {
			writeJSON(w, 409, map[string]string{"error": "This account is no longer linked."})
			return
		}
		for _, query := range []string{"DELETE FROM account_refresh WHERE account_key=?", "INSERT INTO manual_accounts VALUES (?)", "UPDATE accounts SET available_balance=NULL WHERE key=?", "UPDATE account_settings SET balance_override=NULL, sign_mode='as_reported' WHERE account_key=?"} {
			if _, err = tx.ExecContext(ctx, query, l.Key); err != nil {
				s.writeDomainError(w, err)
				return
			}
		}
		if _, err = ledger.RecordNetWorthSnapshot(ctx, tx, "tastytrade_unlinked", time.Now().UnixMilli()); err != nil {
			s.writeDomainError(w, err)
			return
		}
		if err = tx.Commit(); err != nil {
			s.writeDomainError(w, err)
			return
		}
	} else {
		if l.Key == "" || l.ID == "" {
			writeJSON(w, 400, map[string]string{"error": "Choose both accounts."})
			return
		}
		client, err := s.tasty.WithFile(s.tastyFile)
		if err != nil {
			writeJSON(w, 500, map[string]string{"error": tastyConfigError})
			return
		}
		if _, err := client.Refresh(ctx, s.db, &l); err != nil {
			writeJSON(w, 409, map[string]string{"error": "Could not link these accounts. Check your selection and preview again."})
			return
		}
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
