import Decimal from 'decimal.js'
import { randomUUID } from 'node:crypto'

// More than enough precision for the supported amount and account-count limits.
Decimal.set({ precision: 40 })
export const ACCOUNT_TYPES = ['unclassified', 'checking', 'savings', 'cash', 'investment', 'credit_card', 'loan', 'other_asset', 'other_liability']
const AMOUNT = /^-?\d{1,15}(?:\.\d{1,8})?$/

export function listAccounts(db) {
  return db.prepare(`SELECT a.*, COALESCE(s.account_type, 'unclassified') AS account_type,
    COALESCE(s.included, 1) AS included, s.sign_mode, s.balance_override,
    CASE WHEN m.account_key IS NULL THEN 'simplefin' ELSE 'manual' END AS source
    FROM accounts a LEFT JOIN account_settings s ON s.account_key = a.key
    LEFT JOIN manual_accounts m ON m.account_key = a.key
    ORDER BY a.institution, a.name`).all().map(account => ({ ...account, included: !!account.included }))
}

export function updateAccountSettings(db, input) {
  if (!input || typeof input.accountKey !== 'string' || !ACCOUNT_TYPES.includes(input.accountType) || typeof input.included !== 'boolean') throw new Error('Choose a valid account and account type.')
  if (!db.prepare('SELECT 1 FROM accounts WHERE key = ?').get(input.accountKey)) throw new Error('Account not found.')
  const signMode = input.signMode || null
  if (signMode !== null && !['as_reported', 'inverted'].includes(signMode)) throw new Error('Choose a valid balance direction.')
  if (input.included && input.accountType !== 'unclassified' && !signMode) throw new Error('Choose how the reported balance should be interpreted.')
  const override = input.balanceOverride === null ? null : input.balanceOverride
  if (override !== null && (typeof override !== 'string' || !AMOUNT.test(override))) throw new Error('Enter a valid manual balance using digits and a decimal point.')
  db.prepare(`INSERT INTO account_settings (account_key,account_type,included,sign_mode,balance_override) VALUES (?,?,?,?,?)
    ON CONFLICT(account_key) DO UPDATE SET account_type=excluded.account_type,included=excluded.included,sign_mode=excluded.sign_mode,balance_override=excluded.balance_override`).run(input.accountKey, input.accountType, Number(input.included), signMode, override)
}

function validateManualAccount(input) {
  if (!input || typeof input.name !== 'string' || !input.name.trim() || input.name.trim().length > 120) throw new Error('Enter an account name (up to 120 characters).')
  if (typeof input.institution !== 'string' || input.institution.trim().length > 120) throw new Error('Enter an institution name of up to 120 characters.')
  if (typeof input.currency !== 'string' || !/^[A-Z]{3}$/.test(input.currency)) throw new Error('Enter a three-letter currency code, such as USD.')
  if (typeof input.balance !== 'string' || !AMOUNT.test(input.balance)) throw new Error('Enter a valid balance using digits and a decimal point.')
  if (!ACCOUNT_TYPES.includes(input.accountType) || typeof input.included !== 'boolean') throw new Error('Choose a valid account type.')
  if (input.included && input.accountType === 'unclassified') throw new Error('Choose an account type before including it in net worth.')
}

export function createManualAccount(db, input, now = Math.floor(Date.now() / 1000)) {
  validateManualAccount(input)
  const key = `manual:${randomUUID()}`
  db.exec('BEGIN')
  try {
    db.prepare('INSERT INTO accounts VALUES (?,?,?,?,?,?,?)').run(key, input.name.trim(), input.institution.trim(), input.currency, input.balance, null, now)
    db.prepare('INSERT INTO manual_accounts (account_key) VALUES (?)').run(key)
    updateAccountSettings(db, { accountKey: key, accountType: input.accountType, included: input.included, signMode: input.accountType === 'unclassified' ? null : 'as_reported', balanceOverride: null })
    recordNetWorthSnapshot(db, 'account_added')
    db.exec('COMMIT')
  } catch (error) { db.exec('ROLLBACK'); throw error }
  return key
}

export function updateManualAccount(db, input, now = Math.floor(Date.now() / 1000)) {
  validateManualAccount(input)
  if (typeof input.accountKey !== 'string' || !db.prepare('SELECT 1 FROM manual_accounts WHERE account_key = ?').get(input.accountKey)) throw new Error('Manual account not found.')
  db.exec('BEGIN')
  try {
    db.prepare('UPDATE accounts SET name=?, institution=?, currency=?, balance=?, balance_date=? WHERE key=?').run(input.name.trim(), input.institution.trim(), input.currency, input.balance, now, input.accountKey)
    updateAccountSettings(db, { accountKey: input.accountKey, accountType: input.accountType, included: input.included, signMode: input.accountType === 'unclassified' ? null : 'as_reported', balanceOverride: null })
    recordNetWorthSnapshot(db, 'account_updated')
    db.exec('COMMIT')
  } catch (error) { db.exec('ROLLBACK'); throw error }
}

export function deleteManualAccount(db, key) {
  if (typeof key !== 'string' || !db.prepare('SELECT 1 FROM manual_accounts WHERE account_key = ?').get(key)) throw new Error('Manual account not found.')
  if (db.prepare('SELECT 1 FROM transactions WHERE account_key = ? LIMIT 1').get(key)) throw new Error('This account has transactions and cannot be deleted here.')
  db.exec('BEGIN')
  try {
    db.prepare('DELETE FROM account_settings WHERE account_key = ?').run(key)
    db.prepare('DELETE FROM manual_accounts WHERE account_key = ?').run(key)
    db.prepare('DELETE FROM accounts WHERE key = ?').run(key)
    recordNetWorthSnapshot(db, 'account_removed')
    db.exec('COMMIT')
  } catch (error) { db.exec('ROLLBACK'); throw error }
}

export function calculateNetWorth(accounts) {
  const currencies = new Map()
  let unclassified = 0
  let excluded = 0
  let invalid = 0
  let included = 0
  for (const account of accounts) {
    if (!account.included) { excluded++; continue }
    if (account.account_type === 'unclassified' || !ACCOUNT_TYPES.includes(account.account_type) || !account.sign_mode) { unclassified++; continue }
    let value
    try {
      value = new Decimal(account.balance_override ?? account.balance)
      if (!value.isFinite()) throw new Error('Invalid balance')
      // Manual amounts are entered as signed contributions, independent of the provider's sign convention.
      if (account.balance_override === null && account.sign_mode === 'inverted') value = value.negated()
    } catch { invalid++; continue }
    const group = currencies.get(account.currency) || { currency: account.currency, assets: new Decimal(0), liabilities: new Decimal(0), count: 0 }
    if (value.isNegative() && !value.isZero()) group.liabilities = group.liabilities.plus(value)
    else group.assets = group.assets.plus(value)
    group.count++; included++
    currencies.set(account.currency, group)
  }
  return {
    groups: [...currencies.values()].map(group => ({ currency: group.currency, assets: group.assets.toFixed(), liabilities: group.liabilities.toFixed(), netWorth: group.assets.plus(group.liabilities).toFixed(), count: group.count })),
    included, unclassified, excluded, invalid,
  }
}


// Called inside the same transaction as the change, so the snapshot is never partial.
export function recordNetWorthSnapshot(db, reason, capturedAt = Date.now()) {
  const accounts = listAccounts(db)
  const totals = calculateNetWorth(accounts)
  const result = db.prepare('INSERT INTO net_worth_snapshots (captured_at,reason,included,unclassified,excluded,invalid) VALUES (?,?,?,?,?,?)')
    .run(capturedAt, reason, totals.included, totals.unclassified, totals.excluded, totals.invalid)
  const snapshotId = result.lastInsertRowid
  const insertTotal = db.prepare('INSERT INTO net_worth_snapshot_totals VALUES (?,?,?,?,?,?)')
  for (const group of totals.groups) insertTotal.run(snapshotId, group.currency, group.netWorth, group.assets, group.liabilities, group.count)
  const insertAccount = db.prepare('INSERT INTO net_worth_snapshot_accounts VALUES (?,?,?,?,?,?,?,?,?,?,?)')
  for (const account of accounts) insertAccount.run(snapshotId, account.key, account.name, account.source, account.currency, account.balance, account.balance_date, account.balance_override, account.account_type, Number(account.included), account.sign_mode)
  return snapshotId
}

export function saveAccountSettings(db, input) {
  db.exec('BEGIN')
  try {
    updateAccountSettings(db, input)
    recordNetWorthSnapshot(db, 'settings_changed')
    db.exec('COMMIT')
  } catch (error) { db.exec('ROLLBACK'); throw error }
}

export function initializeNetWorthHistory(db) {
  if (db.prepare('SELECT 1 FROM net_worth_snapshots LIMIT 1').get() || !db.prepare('SELECT 1 FROM accounts LIMIT 1').get()) return
  db.exec('BEGIN')
  try { recordNetWorthSnapshot(db, 'history_started'); db.exec('COMMIT') }
  catch (error) { db.exec('ROLLBACK'); throw error }
}

export function listNetWorthHistory(db) {
  const snapshots = db.prepare('SELECT id, captured_at, reason, included, unclassified, excluded, invalid FROM net_worth_snapshots ORDER BY captured_at, id').all()
  const totals = db.prepare('SELECT snapshot_id, currency, net_worth, assets, liabilities, account_count FROM net_worth_snapshot_totals ORDER BY snapshot_id, currency').all()
  const byId = new Map(snapshots.map(snapshot => [snapshot.id, { ...snapshot, totals: [] }]))
  for (const total of totals) byId.get(total.snapshot_id)?.totals.push(total)
  return [...byId.values()]
}
