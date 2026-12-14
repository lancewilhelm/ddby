package httpapi

import (
	"context"
	"database/sql"
	"errors"
	"github.com/lancewilhelm/ddby/internal/simplefin"
	"net/http"
	"time"
)

type limitedClient struct {
	db     *sql.DB
	client simplefin.HTTPDoer
}

func (c limitedClient) Do(r *http.Request) (*http.Response, error) {
	now := time.Now().Unix()
	res, err := c.db.ExecContext(r.Context(), `INSERT INTO sync_requests SELECT ? WHERE (SELECT count(*) FROM sync_requests WHERE requested>?)<24`, now, now-86400)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, simplefin.ErrBudget
	}
	return c.client.Do(r)
}
func (s *Server) runImport(ctx context.Context, action string) (warnings []string, status int, err error) {
	return s.runImportRequest(ctx, action, 0)
}
func (s *Server) runImportRequest(ctx context.Context, action string, retry int64) (warnings []string, status int, err error) {
	if !s.syncing.CompareAndSwap(false, true) {
		return nil, 409, errors.New("An import is already in progress.")
	}
	defer s.syncing.Store(false)
	access, accessErr := s.accessURL()
	var e error
	var hasLinks bool
	if action != "history" {
		if e = s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM tastytrade_links)").Scan(&hasLinks); e != nil {
			return nil, 500, errors.New("Could not check tastytrade links.")
		}
	}
	broker, configErr := s.tasty.WithFile(s.tastyFile)
	syncBroker := action != "history" && (hasLinks || broker.Configured())
	if accessErr != nil && !syncBroker {
		return nil, 500, errors.New("Could not read SimpleFIN configuration.")
	}
	if access == "" && !syncBroker {
		return nil, 400, errors.New("SimpleFIN is not configured. Connect SimpleFIN in Settings.")
	}
	var before int64
	if e = s.db.QueryRowContext(ctx, "SELECT coalesce(max(id),0) FROM net_worth_snapshots").Scan(&before); e != nil {
		return nil, 500, errors.New("Could not check sync history.")
	}
	res, e := s.db.ExecContext(ctx, "INSERT INTO sync_runs(started,action,status) VALUES(?,?,'running')", time.Now().Unix(), action)
	if e != nil {
		return nil, 500, errors.New("Could not record sync.")
	}
	id, _ := res.LastInsertId()
	client := limitedClient{s.db, s.httpClient}
	if accessErr != nil {
		err = errors.New("Could not read SimpleFIN configuration.")
	} else if action == "history" && retry > 0 {
		warnings, err = simplefin.RetryPartial(ctx, s.db, client, access, retry)
	} else if action == "history" {
		warnings, err = simplefin.ImportOlder(ctx, s.db, client, access, 0)
	} else if access != "" {
		warnings, err = simplefin.SyncLatest(ctx, s.db, client, access, 0)
	}
	state, detail := "complete", ""
	status = 200
	if len(warnings) > 0 {
		state, detail = "partial", "Some connections failed. Check SimpleFIN Bridge."
	}
	if err != nil {
		status = 502
		state, detail = "failed", "Import failed. Check SimpleFIN connectivity and account access."
		var saved bool
		if e := s.db.QueryRow("SELECT EXISTS(SELECT 1 FROM net_worth_snapshots WHERE id>? AND reason IN ('sync','history_import'))", before).Scan(&saved); e == nil && saved {
			state, detail = "partial", "Earlier chunks saved. A later request failed."
		}
		if errors.Is(err, simplefin.ErrRangeGone) {
			status = 409
			detail = err.Error()
		}
		if errors.Is(err, simplefin.ErrBudget) {
			detail = err.Error()
			status = 429
		}
	}
	if syncBroker {
		simpleFailed := err != nil
		brokerWarnings, brokerErr := broker.Refresh(ctx, s.db, nil)
		if configErr != nil {
			brokerWarnings = []string{tastyConfigError}
		}
		if brokerErr != nil {
			brokerWarnings = []string{"Could not save tastytrade balances. Try syncing again."}
		}
		if len(brokerWarnings) > 0 {
			state, detail = "partial", "Check tastytrade balances and history in Accounts."
			warnings = append(warnings, brokerWarnings...)
		}
		if err != nil {
			state, detail = "partial", "SimpleFIN failed. Check each connection in Accounts."
			warnings = append(warnings, err.Error())
			err = nil
			status = 200
		}
		if (access == "" || simpleFailed) && len(brokerWarnings) > 0 {
			var saved bool
			if checkErr := s.db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM net_worth_snapshots WHERE id>?)", before).Scan(&saved); checkErr == nil && !saved {
				state, detail = "failed", "No balances updated. Check the linked accounts and credentials."
				status, err = 502, errors.New(detail)
			}
		}
	}
	if _, e = s.db.Exec("UPDATE sync_runs SET finished=?,status=?,detail=? WHERE id=?", time.Now().Unix(), state, detail, id); e != nil {
		s.logger.Error("record sync outcome", "error", e)
	}
	return
}

func (s *Server) syncIfDue(ctx context.Context, interval time.Duration) {
	var last int64
	err := s.db.QueryRowContext(ctx, "SELECT coalesce(max(started),0) FROM sync_runs WHERE action!='history'").Scan(&last)
	if err == nil && time.Since(time.Unix(last, 0)) >= interval {
		if _, status, err := s.runImport(ctx, "scheduled"); err != nil && status != 400 {
			s.logger.Warn("scheduled sync failed", "status", status)
		}
	}
}

func (s *Server) Schedule(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		s.syncIfDue(ctx, interval)
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Server) activity(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.QueryContext(r.Context(), "SELECT started,action,status,detail,finished FROM sync_runs ORDER BY id DESC LIMIT 50")
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	defer rows.Close()
	runs := []map[string]any{}
	for rows.Next() {
		var start int64
		var end *int64
		var action, state, detail string
		if err := rows.Scan(&start, &action, &state, &detail, &end); err != nil {
			s.writeDomainError(w, err)
			return
		}
		runs = append(runs, map[string]any{"started": start, "action": action, "status": state, "detail": detail, "finished": end})
	}
	if err := rows.Err(); err != nil {
		s.writeDomainError(w, err)
		return
	}
	rows, err = s.db.QueryContext(r.Context(), "SELECT account_key,refreshed FROM account_refresh")
	if err != nil {
		s.writeDomainError(w, err)
		return
	}
	defer rows.Close()
	refreshed := map[string]int64{}
	for rows.Next() {
		var k string
		var t int64
		if err := rows.Scan(&k, &t); err != nil {
			s.writeDomainError(w, err)
			return
		}
		refreshed[k] = t
	}
	if err := rows.Err(); err != nil {
		s.writeDomainError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"runs": runs, "refreshed": refreshed, "interval": s.interval.String()})
}
