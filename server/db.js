import { DatabaseSync } from 'node:sqlite'
import { mkdirSync, chmodSync } from 'node:fs'
import { dirname, resolve } from 'node:path'

export function openDatabase(path = process.env.DATABASE_PATH || 'data/ledger.sqlite') {
  if (path !== ':memory:') {
    path = resolve(path)
    mkdirSync(dirname(path), { recursive: true, mode: 0o700 })
  }
  const db = new DatabaseSync(path)
  if (path !== ':memory:') chmodSync(path, 0o600)
  db.exec(`PRAGMA journal_mode=WAL; PRAGMA foreign_keys=ON;
    CREATE TABLE IF NOT EXISTS accounts (
      key TEXT PRIMARY KEY, name TEXT NOT NULL, institution TEXT NOT NULL,
      currency TEXT NOT NULL, balance TEXT NOT NULL, available_balance TEXT,
      balance_date INTEGER NOT NULL
    );
    CREATE TABLE IF NOT EXISTS manual_accounts (
      account_key TEXT PRIMARY KEY REFERENCES accounts(key)
    );
    CREATE TABLE IF NOT EXISTS account_settings (
      account_key TEXT PRIMARY KEY REFERENCES accounts(key),
      account_type TEXT NOT NULL DEFAULT 'unclassified',
      included INTEGER NOT NULL DEFAULT 1,
      sign_mode TEXT,
      balance_override TEXT
    );
    CREATE TABLE IF NOT EXISTS transactions (
      account_key TEXT NOT NULL REFERENCES accounts(key), id TEXT NOT NULL,
      posted INTEGER NOT NULL, transacted_at INTEGER, amount TEXT NOT NULL,
      description TEXT NOT NULL, pending INTEGER NOT NULL DEFAULT 0, PRIMARY KEY (account_key, id)
    );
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
    CREATE TABLE IF NOT EXISTS imports (
      id INTEGER PRIMARY KEY, start INTEGER NOT NULL, end INTEGER NOT NULL,
      kind TEXT NOT NULL, completed_at INTEGER NOT NULL
    );`)
  // Databases created before pending transactions were stored lack the column.
  if (!db.prepare('PRAGMA table_info(transactions)').all().some(column => column.name === 'pending')) {
    db.exec('ALTER TABLE transactions ADD COLUMN pending INTEGER NOT NULL DEFAULT 0')
  }
  return db
}
