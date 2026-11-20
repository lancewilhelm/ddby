import test from 'node:test'
import assert from 'node:assert/strict'
import { openDatabase } from '../server/db.js'
import { calculateNetWorth, listAccounts, updateAccountSettings, createManualAccount, updateManualAccount, deleteManualAccount } from '../server/accounts.js'
import { saveImport } from '../server/simplefin.js'

function insert(db, key, balance, currency = 'USD') {
  db.prepare('INSERT INTO accounts VALUES (?,?,?,?,?,?,?)').run(key, key, 'Bank', currency, balance, null, 100)
}
function settings(db, key, accountType, signMode, balanceOverride = null, included = true) {
  updateAccountSettings(db, { accountKey: key, accountType, signMode, balanceOverride, included })
}

test('net worth uses reviewed signed contributions, overrides, and separate currencies', () => {
  const db = openDatabase(':memory:')
  insert(db, 'checking', '1200.20'); insert(db, 'card', '300.10'); insert(db, 'investing', '1.00')
  insert(db, 'foreign', '90.55', 'EUR'); insert(db, 'unknown', '999'); insert(db, 'excluded', '111')
  settings(db, 'checking', 'checking', 'as_reported')
  settings(db, 'card', 'credit_card', 'inverted')
  settings(db, 'investing', 'investment', 'as_reported', '1300.05')
  settings(db, 'foreign', 'savings', 'as_reported')
  settings(db, 'excluded', 'credit_card', null, null, false)
  const totals = calculateNetWorth(listAccounts(db))
  const usd = totals.groups.find(g => g.currency === 'USD')
  assert.deepEqual([usd.assets, usd.liabilities, usd.netWorth], ['2500.25', '-300.1', '2200.15'])
  assert.equal(totals.groups.find(g => g.currency === 'EUR').netWorth, '90.55')
  assert.deepEqual([totals.included, totals.unclassified, totals.excluded], [4, 1, 1])
  settings(db, 'card', 'credit_card', 'inverted', '25.00')
  assert.equal(calculateNetWorth(listAccounts(db)).groups.find(g => g.currency === 'USD').netWorth, '2525.25')
  db.close()
})

test('settings survive provider refresh, and invalid or incomplete settings are rejected', () => {
  const db = openDatabase(':memory:')
  const data = { accounts: [{ id: 'a', name: 'Account', org: { domain: 'bank' }, currency: 'USD', balance: '25.00', 'balance-date': 100 }] }
  saveImport(db, data, 1, 2, 'sync')
  const key = listAccounts(db)[0].key
  assert.throws(() => settings(db, key, 'credit_card', null), /interpreted/)
  assert.throws(() => settings(db, key, 'investment', 'as_reported', '12xyz'), /valid manual balance/)
  settings(db, key, 'investment', 'as_reported', '50.00')
  data.accounts[0].balance = '30.00'; data.accounts[0]['balance-date'] = 101
  saveImport(db, data, 2, 3, 'sync')
  const account = listAccounts(db)[0]
  assert.equal(account.balance, '30.00'); assert.equal(account.balance_override, '50.00')
  assert.equal(calculateNetWorth([account]).groups[0].netWorth, '50')
  settings(db, key, 'investment', 'as_reported')
  assert.equal(calculateNetWorth(listAccounts(db)).groups[0].netWorth, '30')
  db.close()
})

test('credit balances and overdrafts contribute with their actual signed value', () => {
  const db = openDatabase(':memory:')
  insert(db, 'credit', '-5.25'); insert(db, 'overdraft', '-10.10'); insert(db, 'invalid', 'not-a-number')
  settings(db, 'credit', 'credit_card', 'inverted')
  settings(db, 'overdraft', 'checking', 'as_reported')
  settings(db, 'invalid', 'investment', 'as_reported')
  const total = calculateNetWorth(listAccounts(db))
  assert.deepEqual([total.groups[0].assets, total.groups[0].liabilities, total.groups[0].netWorth], ['5.25', '-10.1', '-4.85'])
  assert.equal(total.invalid, 1)
  db.close()
})


test('manual accounts are separate, editable, and survive SimpleFIN imports', () => {
  const db = openDatabase(':memory:')
  const values = { name: 'Net liquidation', institution: 'tastytrade', currency: 'USD', balance: '1234.56', accountType: 'investment', included: true }
  const key = createManualAccount(db, values, 100)
  let account = listAccounts(db)[0]
  assert.equal(account.source, 'manual')
  assert.equal(calculateNetWorth([account]).groups[0].netWorth, '1234.56')
  const data = { accounts: [{ id: 'a', name: 'Provider account', org: { domain: 'bank' }, currency: 'USD', balance: '25.00', 'balance-date': 101 }] }
  saveImport(db, data, 1, 2, 'sync')
  updateManualAccount(db, { ...values, accountKey: key, balance: '1300.00' }, 102)
  account = listAccounts(db).find(item => item.key === key)
  assert.equal(account.balance, '1300.00'); assert.equal(account.balance_date, 102)
  assert.equal(calculateNetWorth(listAccounts(db)).groups[0].netWorth, '1300')
  deleteManualAccount(db, key)
  assert.equal(listAccounts(db).length, 1)
  assert.equal(listAccounts(db)[0].source, 'simplefin')
  db.close()
})

test('manual account validation prevents bad entries and deletion of imported accounts', () => {
  const db = openDatabase(':memory:')
  const values = { name: 'Savings', institution: '', currency: 'USD', balance: '50', accountType: 'savings', included: true }
  assert.throws(() => createManualAccount(db, { ...values, name: ' ' }), /account name/)
  assert.throws(() => createManualAccount(db, { ...values, currency: 'US' }), /currency/)
  assert.throws(() => createManualAccount(db, { ...values, balance: 'oops' }), /balance/)
  assert.throws(() => createManualAccount(db, { ...values, accountType: 'unclassified' }), /account type/)
  assert.equal(listAccounts(db).length, 0)
  insert(db, 'imported', '10')
  assert.throws(() => updateManualAccount(db, { ...values, accountKey: 'imported' }), /not found/)
  assert.throws(() => deleteManualAccount(db, 'imported'), /not found/)
  assert.equal(listAccounts(db).length, 1)
  db.close()
})

test('a manual account with linked transactions cannot be deleted', () => {
  const db = openDatabase(':memory:')
  const key = createManualAccount(db, { name: 'Manual', institution: '', currency: 'USD', balance: '10', accountType: 'checking', included: true })
  db.prepare('INSERT INTO transactions (account_key,id,posted,transacted_at,amount,description) VALUES (?,?,?,?,?,?)').run(key, 't1', 100, null, '-1', 'Example')
  assert.throws(() => deleteManualAccount(db, key), /has transactions/)
  assert.equal(listAccounts(db).length, 1)
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM transactions').get().n, 1)
  db.close()
})
