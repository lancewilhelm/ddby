package db

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

const schemaSQL = `
CREATE TABLE IF NOT EXISTS accounts (
	key TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	institution TEXT NOT NULL,
	currency TEXT NOT NULL,
	balance TEXT NOT NULL,
	available_balance TEXT,
	balance_date INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS manual_accounts (
	account_key TEXT PRIMARY KEY REFERENCES accounts(key)
);
CREATE TABLE IF NOT EXISTS tastytrade_links (
 account_key TEXT PRIMARY KEY REFERENCES accounts(key),
 broker_id TEXT NOT NULL UNIQUE,
 warning TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS tastytrade_paused (
 broker_id TEXT PRIMARY KEY
);
CREATE TABLE IF NOT EXISTS tastytrade_history (
 broker_id TEXT NOT NULL, stamp INTEGER NOT NULL, closing TEXT NOT NULL,
 PRIMARY KEY(broker_id,stamp)
);
CREATE TABLE IF NOT EXISTS account_settings (
	account_key TEXT PRIMARY KEY REFERENCES accounts(key),
	account_type TEXT NOT NULL DEFAULT 'unclassified',
	included INTEGER NOT NULL DEFAULT 1,
	sign_mode TEXT,
	balance_override TEXT
);
CREATE TABLE IF NOT EXISTS transactions (
	account_key TEXT NOT NULL REFERENCES accounts(key),
	id TEXT NOT NULL,
	posted INTEGER NOT NULL,
	transacted_at INTEGER,
	amount TEXT NOT NULL,
	description TEXT NOT NULL,
	pending INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (account_key, id)
);
CREATE TABLE IF NOT EXISTS sync_runs (
 id INTEGER PRIMARY KEY, started INTEGER NOT NULL, finished INTEGER,
 action TEXT NOT NULL, status TEXT NOT NULL, detail TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS sync_requests (requested INTEGER NOT NULL);
CREATE TABLE IF NOT EXISTS account_refresh (
 account_key TEXT PRIMARY KEY REFERENCES accounts(key), refreshed INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS category_rules (
 pattern TEXT PRIMARY KEY COLLATE NOCASE, category TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS category_overrides (
 account_key TEXT, id TEXT, category TEXT NOT NULL,
 PRIMARY KEY(account_key,id),
 FOREIGN KEY(account_key,id) REFERENCES transactions(account_key,id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS transaction_notes (
 account_key TEXT, id TEXT, note TEXT NOT NULL,
 PRIMARY KEY(account_key,id),
 FOREIGN KEY(account_key,id) REFERENCES transactions(account_key,id) ON DELETE CASCADE
);
CREATE VIEW IF NOT EXISTS categorized AS
 SELECT t.*, coalesce(o.category,r.category,'Uncategorized') category,
 CASE WHEN o.category IS NOT NULL THEN 'Manual' WHEN r.pattern IS NOT NULL THEN 'Rule' ELSE 'Unmatched' END source,
 CASE WHEN o.category IS NULL THEN r.pattern END matched
 FROM transactions t LEFT JOIN category_overrides o USING(account_key,id)
 LEFT JOIN category_rules r ON r.pattern = (
   SELECT pattern FROM category_rules WHERE instr(lower(t.description),lower(pattern))>0
   ORDER BY length(pattern) DESC,pattern LIMIT 1
 );
CREATE TABLE IF NOT EXISTS transfer_pairs (
 account_key TEXT, id TEXT, peer TEXT, peer_id TEXT,
 PRIMARY KEY(account_key,id),
 FOREIGN KEY(account_key,id) REFERENCES transactions(account_key,id) ON DELETE CASCADE,
 FOREIGN KEY(peer,peer_id) REFERENCES transactions(account_key,id) ON DELETE CASCADE
);
CREATE TABLE IF NOT EXISTS allocations (
 account_key TEXT, id TEXT, category TEXT COLLATE NOCASE, amount TEXT NOT NULL,
 PRIMARY KEY(account_key,id,category),
 FOREIGN KEY(account_key,id) REFERENCES transactions(account_key,id) ON DELETE CASCADE
);
CREATE TRIGGER IF NOT EXISTS reset_allocations AFTER UPDATE OF amount ON transactions
 WHEN (CASE WHEN instr(old.amount,'.') THEN rtrim(rtrim(old.amount,'0'),'.') ELSE old.amount END)
   <> (CASE WHEN instr(new.amount,'.') THEN rtrim(rtrim(new.amount,'0'),'.') ELSE new.amount END) BEGIN
 DELETE FROM allocations WHERE account_key=new.account_key AND id=new.id;
 END;
CREATE TABLE IF NOT EXISTS targets (
 kind TEXT, name TEXT COLLATE NOCASE, currency TEXT, target TEXT NOT NULL, saved TEXT NOT NULL,
 PRIMARY KEY(kind,name,currency)
);
CREATE TABLE IF NOT EXISTS deliveries (period TEXT, channel TEXT, PRIMARY KEY(period,channel));
CREATE TABLE IF NOT EXISTS category_preferences (
 id INTEGER PRIMARY KEY CHECK(id=1), enabled INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS learned_preferences (
 merchant TEXT NOT NULL, direction TEXT NOT NULL, currency TEXT NOT NULL, category TEXT NOT NULL,
 PRIMARY KEY(merchant,direction,currency)
);
CREATE TABLE IF NOT EXISTS automatic_categories (
 account_key TEXT, id TEXT, category TEXT NOT NULL, approvals INTEGER NOT NULL,
 PRIMARY KEY(account_key,id),
 FOREIGN KEY(account_key,id) REFERENCES transactions(account_key,id) ON DELETE CASCADE
);
CREATE TRIGGER IF NOT EXISTS clear_automatic_category AFTER INSERT ON category_overrides BEGIN
 DELETE FROM automatic_categories WHERE account_key=new.account_key AND id=new.id;
END;
CREATE TRIGGER IF NOT EXISTS invalidate_automatic_category AFTER UPDATE OF description,amount ON transactions
 WHEN old.description<>new.description OR old.amount<>new.amount BEGIN
 DELETE FROM automatic_categories WHERE account_key=new.account_key AND id=new.id;
END;
CREATE TABLE IF NOT EXISTS ai_suggestions (
 account_key TEXT NOT NULL,
 id TEXT NOT NULL,
 audit INTEGER NOT NULL DEFAULT 0,
 category TEXT NOT NULL,
 confidence TEXT NOT NULL,
 PRIMARY KEY(account_key,id,audit),
 FOREIGN KEY(account_key,id) REFERENCES transactions(account_key,id) ON DELETE CASCADE
);
CREATE TRIGGER IF NOT EXISTS clear_ai_suggestion_override AFTER INSERT ON category_overrides BEGIN
 DELETE FROM ai_suggestions WHERE account_key=new.account_key AND id=new.id;
END;
CREATE TRIGGER IF NOT EXISTS clear_ai_suggestion_override_update AFTER UPDATE ON category_overrides BEGIN
 DELETE FROM ai_suggestions WHERE account_key=new.account_key AND id=new.id;
END;
CREATE TRIGGER IF NOT EXISTS clear_ai_suggestion_override_delete AFTER DELETE ON category_overrides BEGIN
 DELETE FROM ai_suggestions WHERE account_key=old.account_key AND id=old.id AND audit=1;
END;
CREATE TRIGGER IF NOT EXISTS clear_ai_suggestion_split AFTER INSERT ON allocations BEGIN
 DELETE FROM ai_suggestions WHERE account_key=new.account_key AND id=new.id;
END;
CREATE TRIGGER IF NOT EXISTS invalidate_ai_suggestion_note AFTER INSERT ON transaction_notes BEGIN
 DELETE FROM ai_suggestions WHERE account_key=new.account_key AND id=new.id;
END;
CREATE TRIGGER IF NOT EXISTS invalidate_ai_suggestion_note_update AFTER UPDATE ON transaction_notes BEGIN
 DELETE FROM ai_suggestions WHERE account_key=new.account_key AND id=new.id;
END;
CREATE TRIGGER IF NOT EXISTS invalidate_ai_suggestion_note_delete AFTER DELETE ON transaction_notes BEGIN
 DELETE FROM ai_suggestions WHERE account_key=old.account_key AND id=old.id;
END;
CREATE TRIGGER IF NOT EXISTS invalidate_ai_suggestion AFTER UPDATE OF description,amount ON transactions
 WHEN old.description<>new.description OR old.amount<>new.amount BEGIN
 DELETE FROM ai_suggestions WHERE account_key=new.account_key AND id=new.id;
END;
CREATE VIEW IF NOT EXISTS matched_pairs AS
 SELECT p.*,a.name AS counterpart FROM transfer_pairs p
 JOIN accounts a ON a.key=p.peer
 JOIN categorized x ON x.account_key=p.account_key AND x.id=p.id
 JOIN categorized y ON y.account_key=p.peer AND y.id=p.peer_id
 WHERE (x.source='Unmatched' OR lower(x.category) IN ('transfer','transfers'))
 AND (y.source='Unmatched' OR lower(y.category) IN ('transfer','transfers'))
 AND NOT EXISTS(SELECT 1 FROM allocations s WHERE (s.account_key=p.account_key AND s.id=p.id) OR (s.account_key=p.peer AND s.id=p.peer_id));
CREATE VIEW IF NOT EXISTS entries AS
 SELECT t.account_key,t.id,t.posted,t.transacted_at,coalesce(s.amount,t.amount) amount,t.amount original,
 t.description,t.pending,
 coalesce(s.category,CASE WHEN p.peer IS NOT NULL THEN 'Transfers' ELSE coalesce(ac.category,t.category) END) category,
 CASE WHEN s.category IS NOT NULL THEN 'Split' WHEN p.peer IS NOT NULL AND t.source='Unmatched' THEN 'Paired' WHEN ac.id IS NOT NULL THEN 'Automatic' ELSE t.source END source,
 CASE WHEN s.category IS NULL THEN CASE WHEN t.source='Unmatched' THEN p.counterpart ELSE t.matched END END matched
 FROM categorized t LEFT JOIN allocations s USING(account_key,id) LEFT JOIN matched_pairs p USING(account_key,id)
 LEFT JOIN automatic_categories ac ON t.source='Unmatched' AND ac.account_key=t.account_key AND ac.id=t.id;
CREATE INDEX IF NOT EXISTS transactions_posted ON transactions(posted DESC);
CREATE TABLE IF NOT EXISTS net_worth_snapshots (
	id INTEGER PRIMARY KEY,
	captured_at INTEGER NOT NULL,
	reason TEXT NOT NULL,
	included INTEGER NOT NULL,
	unclassified INTEGER NOT NULL,
	excluded INTEGER NOT NULL,
	invalid INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS net_worth_snapshot_totals (
	snapshot_id INTEGER NOT NULL REFERENCES net_worth_snapshots(id),
	currency TEXT NOT NULL,
	net_worth TEXT NOT NULL,
	assets TEXT NOT NULL,
	liabilities TEXT NOT NULL,
	account_count INTEGER NOT NULL,
	PRIMARY KEY (snapshot_id, currency)
);
CREATE TABLE IF NOT EXISTS net_worth_snapshot_accounts (
	snapshot_id INTEGER NOT NULL REFERENCES net_worth_snapshots(id),
	account_key TEXT NOT NULL,
	name TEXT NOT NULL,
	source TEXT NOT NULL,
	currency TEXT NOT NULL,
	reported_balance TEXT NOT NULL,
	balance_date INTEGER NOT NULL,
	balance_override TEXT,
	account_type TEXT NOT NULL,
	included INTEGER NOT NULL,
	sign_mode TEXT,
	PRIMARY KEY (snapshot_id, account_key)
);
CREATE TABLE IF NOT EXISTS partial_imports (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 start INTEGER NOT NULL,
 end INTEGER NOT NULL,
 kind TEXT NOT NULL,
 completed_at INTEGER NOT NULL,
 UNIQUE(start,end)
);
CREATE TABLE IF NOT EXISTS imports (
	id INTEGER PRIMARY KEY,
	start INTEGER NOT NULL,
	end INTEGER NOT NULL,
	kind TEXT NOT NULL,
	completed_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS card_links (
 account_key TEXT PRIMARY KEY REFERENCES accounts(key) ON DELETE CASCADE,
 product TEXT NOT NULL,
 owner TEXT NOT NULL DEFAULT '',
 anniversary INTEGER NOT NULL DEFAULT 1 CHECK(anniversary BETWEEN 1 AND 12),
 fee TEXT
);
CREATE TABLE IF NOT EXISTS card_benefit_settings (
 account_key TEXT NOT NULL REFERENCES card_links(account_key) ON DELETE CASCADE,
 benefit TEXT NOT NULL,
 amount TEXT,
 hidden INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(account_key,benefit)
);
CREATE TABLE IF NOT EXISTS card_custom_benefits (
 id INTEGER PRIMARY KEY,
 account_key TEXT NOT NULL REFERENCES card_links(account_key) ON DELETE CASCADE,
 name TEXT NOT NULL,
 amount TEXT NOT NULL,
 period TEXT NOT NULL,
 pattern TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS card_benefit_uses (
 id INTEGER PRIMARY KEY,
 account_key TEXT NOT NULL REFERENCES card_links(account_key) ON DELETE CASCADE,
 benefit TEXT NOT NULL,
 used_on INTEGER NOT NULL,
 amount TEXT NOT NULL,
 note TEXT NOT NULL DEFAULT ''
);
CREATE TABLE IF NOT EXISTS card_credit_rules (
 account_key TEXT NOT NULL REFERENCES card_links(account_key) ON DELETE CASCADE,
 description TEXT NOT NULL COLLATE NOCASE,
 benefit TEXT NOT NULL,
 PRIMARY KEY(account_key,description)
);
CREATE TABLE IF NOT EXISTS subscription_marks (
 account_key TEXT NOT NULL,
 id TEXT NOT NULL,
 status TEXT NOT NULL CHECK(status IN ('confirmed','dismissed')),
 cadence TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(account_key,id),
 FOREIGN KEY(account_key,id) REFERENCES transactions(account_key,id) ON DELETE CASCADE
);
`

// Open opens (and initializes if needed) a SQLite database at path (or ":memory:").
func Open(ctx context.Context, path string) (*sql.DB, string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		trimmed = "data/ledger.sqlite"
	}

	isMemory := trimmed == ":memory:"
	var resolved string
	var dsn string

	if isMemory {
		resolved = ":memory:"
		dsn = "file::memory:?_pragma=foreign_keys(1)&_pragma=busy_timeout(10000)&_txlock=immediate"
	} else {
		abs, err := filepath.Abs(trimmed)
		if err != nil {
			return nil, "", fmt.Errorf("resolve database path %q: %w", trimmed, err)
		}
		resolved = abs
		if err := os.MkdirAll(filepath.Dir(resolved), 0o700); err != nil {
			return nil, "", fmt.Errorf("create database directory: %w", err)
		}
		q := url.Values{}
		q.Add("_pragma", "foreign_keys(1)")
		q.Add("_pragma", "busy_timeout(10000)")
		q.Add("_pragma", "journal_mode(WAL)")
		q.Add("_pragma", "synchronous(NORMAL)")
		q.Add("_txlock", "immediate")
		dsn = "file:" + filepath.ToSlash(resolved) + "?" + q.Encode()
	}

	sqlDB, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, "", fmt.Errorf("open sqlite %q: %w", resolved, err)
	}

	// Single connection for in-memory DBs; small pool for file-backed WAL DBs.
	if isMemory {
		sqlDB.SetMaxOpenConns(1)
		sqlDB.SetMaxIdleConns(1)
	} else {
		sqlDB.SetMaxOpenConns(4)
		sqlDB.SetMaxIdleConns(4)
	}

	if err := sqlDB.PingContext(ctx); err != nil {
		_ = sqlDB.Close()
		return nil, "", fmt.Errorf("ping sqlite %q: %w", resolved, err)
	}

	if !isMemory {
		// Best-effort owner-only permissions matching the Node server; ignores
		// filesystems (e.g. certain bind mounts) that disallow chmod.
		_ = os.Chmod(resolved, 0o600)
		if _, err := sqlDB.ExecContext(ctx, "PRAGMA journal_mode = WAL"); err != nil {
			_ = sqlDB.Close()
			return nil, "", fmt.Errorf("enable WAL mode: %w", err)
		}
	}
	if _, err := sqlDB.ExecContext(ctx, "PRAGMA foreign_keys = ON"); err != nil {
		_ = sqlDB.Close()
		return nil, "", fmt.Errorf("enable foreign_keys: %w", err)
	}
	if err := initializeSchema(ctx, sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, "", fmt.Errorf("initialize schema: %w", err)
	}

	if err := ensurePendingColumn(ctx, sqlDB); err != nil {
		_ = sqlDB.Close()
		return nil, "", err
	}

	return sqlDB, resolved, nil
}

// ensurePendingColumn migrates databases created before pending transactions were stored.
func ensurePendingColumn(ctx context.Context, sqlDB *sql.DB) error {
	rows, err := sqlDB.QueryContext(ctx, "PRAGMA table_info(transactions)")
	if err != nil {
		return fmt.Errorf("inspect transactions columns: %w", err)
	}
	hasPending := false
	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan table_info: %w", err)
		}
		if name == "pending" {
			hasPending = true
		}
	}
	if err := rows.Close(); err != nil {
		return fmt.Errorf("close table_info: %w", err)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("iterate table_info: %w", err)
	}
	if !hasPending {
		if _, err := sqlDB.ExecContext(ctx, "ALTER TABLE transactions ADD COLUMN pending INTEGER NOT NULL DEFAULT 0"); err != nil {
			return fmt.Errorf("add pending column: %w", err)
		}
	}
	return nil
}

// Replace both dependent views together when upgrading a pre-automation
// ledger or one that labels paired transfers with the singular "Transfer".
func initializeSchema(ctx context.Context, d *sql.DB) error {
	tx, err := d.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var legacy bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM sqlite_schema WHERE name='entries' AND type='view' AND (sql NOT LIKE '%automatic_categories%' OR sql LIKE '%THEN ''Transfer'' ELSE%'))").Scan(&legacy); err != nil {
		return err
	}
	if legacy {
		if _, err := tx.ExecContext(ctx, "DROP VIEW entries; DROP VIEW IF EXISTS matched_pairs"); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, schemaSQL); err != nil {
		return err
	}
	return tx.Commit()
}
