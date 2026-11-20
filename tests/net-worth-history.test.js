import test from 'node:test'
import assert from 'node:assert/strict'
import { openDatabase } from '../server/db.js'
import { createManualAccount, updateManualAccount, deleteManualAccount, initializeNetWorthHistory, listNetWorthHistory, saveAccountSettings } from '../server/accounts.js'
import { saveImport } from '../server/simplefin.js'

const manual = { name: 'Portfolio', institution: 'Example', currency: 'USD', balance: '100.50', accountType: 'investment', included: true }

test('snapshot history starts once with current data and never invents older values', () => {
  const db = openDatabase(':memory:')
  db.prepare('INSERT INTO accounts VALUES (?,?,?,?,?,?,?)').run('a', 'Checking', 'Bank', 'USD', '100.00', null, 100)
  db.prepare('INSERT INTO account_settings VALUES (?,?,?,?,?)').run('a', 'checking', 1, 'as_reported', null)
  const before = Date.now()
  initializeNetWorthHistory(db); initializeNetWorthHistory(db)
  const history = listNetWorthHistory(db)
  assert.equal(history.length, 1); assert.equal(history[0].reason, 'history_started')
  assert.ok(history[0].captured_at >= before)
  assert.equal(history[0].totals[0].net_worth, '100')
  const saved = db.prepare('SELECT reported_balance, balance_date FROM net_worth_snapshot_accounts').get()
  assert.equal(saved.reported_balance, '100.00'); assert.equal(saved.balance_date, 100)
  db.close()
})

test('snapshots preserve amounts and inclusion at the time, including deletion', () => {
  const db = openDatabase(':memory:')
  const key = createManualAccount(db, manual, 100)
  updateManualAccount(db, { ...manual, accountKey: key, balance: '150.00' }, 101)
  updateManualAccount(db, { ...manual, accountKey: key, balance: '160.00', included: false }, 102)
  deleteManualAccount(db, key)
  const history = listNetWorthHistory(db)
  assert.deepEqual(history.map(s => s.reason), ['account_added', 'account_updated', 'account_updated', 'account_removed'])
  assert.deepEqual(history.map(s => s.totals[0]?.net_worth ?? null), ['100.5', '150', null, null])
  const amounts = db.prepare('SELECT reported_balance, included FROM net_worth_snapshot_accounts ORDER BY snapshot_id').all()
  assert.deepEqual(amounts.map(row => [row.reported_balance, row.included]), [['100.50', 1], ['150.00', 1], ['160.00', 0]])
  db.close()
})

test('sync and settings changes record snapshots, failed saves roll back', () => {
  const db = openDatabase(':memory:')
  const data = { accounts: [{ id: 'a', name: 'Account', org: { domain: 'bank' }, currency: 'USD', balance: '50', 'balance-date': 100 }] }
  saveImport(db, data, 1, 2, 'sync')
  const key = db.prepare('SELECT key FROM accounts').get().key
  saveAccountSettings(db, { accountKey: key, accountType: 'checking', signMode: 'as_reported', included: true, balanceOverride: null })
  data.accounts[0].balance = '75'; data.accounts[0]['balance-date'] = 101
  saveImport(db, data, 2, 3, 'sync')
  assert.deepEqual(listNetWorthHistory(db).map(s => s.totals[0]?.net_worth ?? null), [null, '50', '75'])
  assert.throws(() => saveAccountSettings(db, { accountKey: key, accountType: 'checking', signMode: 'invalid', included: true, balanceOverride: null }))
  assert.equal(listNetWorthHistory(db).length, 3)
  const bad = { accounts: [{ ...data.accounts[0], transactions: [{ id: 'invalid' }] }] }
  assert.throws(() => saveImport(db, bad, 3, 4, 'sync'))
  assert.equal(listNetWorthHistory(db).length, 3)
  db.close()
})
