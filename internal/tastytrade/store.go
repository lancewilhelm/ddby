package tastytrade

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/lancewilhelm/ddby/internal/ledger"
)

type Link struct{ Key, ID string }

func Links(ctx context.Context, db *sql.DB) ([]Link, error) {
	rows, err := db.QueryContext(ctx, "SELECT account_key,broker_id FROM tastytrade_links")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var links []Link
	for rows.Next() {
		var l Link
		if err := rows.Scan(&l.Key, &l.ID); err != nil {
			return nil, err
		}
		links = append(links, l)
	}
	return links, rows.Err()
}

type update struct {
	Link
	name    string
	balance Balance
	history map[int64]string
	warning string
}

// Refresh fetches outside the write transaction. A new link must have a valid
// balance before it can replace a manual entry.
func (c Client) Refresh(ctx context.Context, db *sql.DB, newLink *Link) ([]string, error) {
	var links []Link
	if newLink != nil {
		links = []Link{*newLink}
	} else {
		var err error
		links, err = Links(ctx, db)
		if err != nil {
			return nil, err
		}
	}
	session, accounts, openErr := c.Open(ctx)
	if openErr != nil && len(links) == 0 {
		return []string{openErr.Error()}, nil
	}
	known := map[string]bool{}
	for _, l := range links {
		known[l.ID] = true
	}
	byID := map[string]Account{}
	for _, a := range accounts {
		id := a.ID()
		byID[id] = a
		if newLink != nil || known[id] {
			continue
		}
		known[id] = true
		var paused bool
		if err := db.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM tastytrade_paused WHERE broker_id=?)", id).Scan(&paused); err != nil {
			return nil, err
		}
		if !paused {
			links = append(links, Link{ID: id})
		}
	}
	if len(links) == 0 {
		return nil, nil
	}
	var updates []update
	var warnings []string
	for _, l := range links {
		u := update{Link: l}
		a, ok := byID[l.ID]
		switch {
		case openErr != nil:
			u.warning = openErr.Error()
		case !ok:
			u.warning = "Linked account missing from tastytrade. Check your grant."
		default:
			b, err := session.Balance(ctx, a)
			if err != nil {
				u.warning = err.Error()
			} else {
				if l.Key == "" {
					u.Key = "tastytrade:" + uuid.NewString()
					u.name = a.Label()
				}
				u.balance = b
				u.history, err = session.History(ctx, a)
				if err != nil {
					u.warning = "Net Liq updated, but tastytrade history could not refresh."
				}
			}
		}
		if u.warning != "" {
			if newLink != nil && u.balance.Updated.IsZero() {
				return nil, errors.New(u.warning)
			}
			warnings = append(warnings, u.warning)
		}
		// Wait for a valid balance before creating an account.
		if u.Key != "" {
			updates = append(updates, u)
		}
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	if newLink != nil {
		res, err := tx.ExecContext(ctx, `DELETE FROM manual_accounts WHERE account_key=? AND account_key IN
 (SELECT a.key FROM accounts a JOIN account_settings s ON s.account_key=a.key WHERE a.currency='USD' AND s.account_type='investment' AND s.balance_override IS NULL AND s.sign_mode='as_reported')`, newLink.Key)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, errors.New("Select a manual USD investment account.")
		}
		// Only an untouched discovery can be folded into a manual investment.
		var pending string
		err = tx.QueryRowContext(ctx, `SELECT account_key FROM tastytrade_links
 WHERE broker_id=? AND account_key LIKE 'tastytrade:%'
 AND NOT EXISTS(SELECT 1 FROM account_settings WHERE account_key=tastytrade_links.account_key)`, newLink.ID).Scan(&pending)
		if err == nil {
			for _, q := range []string{"DELETE FROM account_refresh WHERE account_key=?", "DELETE FROM tastytrade_links WHERE account_key=?", "DELETE FROM accounts WHERE key=?"} {
				if _, err = tx.ExecContext(ctx, q, pending); err != nil {
					return nil, err
				}
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM tastytrade_paused WHERE broker_id=?", newLink.ID); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO tastytrade_links(account_key,broker_id) VALUES(?,?)", newLink.Key, newLink.ID); err != nil {
			return nil, err
		}
	}
	changed := false
	for _, u := range updates {
		if u.name != "" {
			// As with SimpleFIN, no settings row means Needs review.
			if _, err = tx.ExecContext(ctx, `INSERT INTO accounts(key,name,institution,currency,balance,balance_date)
 VALUES(?,?,'tastytrade','USD',?,?)`, u.Key, u.name, u.balance.Net.String(), u.balance.Updated.Unix()); err != nil {
				return nil, err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO tastytrade_links(account_key,broker_id) VALUES(?,?)", u.Key, u.ID); err != nil {
				return nil, err
			}
		}
		res, err := tx.ExecContext(ctx, "UPDATE tastytrade_links SET warning=? WHERE account_key=? AND broker_id=?", u.warning, u.Key, u.ID)
		if err != nil {
			return nil, err
		}
		if n, _ := res.RowsAffected(); n != 1 {
			return nil, errors.New("Account link changed.")
		}
		b := u.balance
		if b.Updated.IsZero() {
			continue
		}
		changed = true
		var available any
		if b.Available != nil {
			available = b.Available.String()
		}
		if _, err = tx.ExecContext(ctx, "UPDATE accounts SET balance=?,available_balance=?,balance_date=? WHERE key=?", b.Net.String(), available, b.Updated.Unix(), u.Key); err != nil {
			return nil, err
		}
		if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO account_refresh VALUES (?,?)", u.Key, time.Now().Unix()); err != nil {
			return nil, err
		}
		for stamp, close := range u.history {
			if _, err = tx.ExecContext(ctx, "INSERT OR REPLACE INTO tastytrade_history VALUES (?,?,?)", u.ID, stamp, close); err != nil {
				return nil, err
			}
		}
	}
	if changed {
		if _, err = ledger.RecordNetWorthSnapshot(ctx, tx, "tastytrade", time.Now().UnixMilli()); err != nil {
			return nil, err
		}
	}
	return warnings, tx.Commit()
}
