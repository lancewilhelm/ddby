import test from 'node:test'
import assert from 'node:assert/strict'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { DatabaseSync } from 'node:sqlite'
import { openDatabase } from '../server/db.js'
import { fetchAccounts, importOlder, monthBefore, saveImport, syncLatest } from '../server/simplefin.js'

const access = 'https://user:secret@example.com/simplefin'
const now = Date.UTC(2026, 10, 16) / 1000
const fixture = () => ({ errors: [], accounts: [{ id: 'checking', name: 'Checking', org: { domain: 'example.bank' }, currency: 'USD', balance: '123.45', 'balance-date': now, transactions: [{ id: 't1', posted: now - 100, amount: '-12.34', description: 'Coffee' }] }] })
const response = data => async () => new Response(JSON.stringify(data), { status: 200 })

test('initial sync, repeat sync, and previous month keep contiguous recorded coverage and deduplicate transactions', async () => {
  const db = openDatabase(':memory:')
  const requests = []
  const fetcher = async (url, options) => { requests.push({ url: new URL(url), options }); return new Response(JSON.stringify(fixture())) }
  await syncLatest(db, access, now, fetcher)
  let imports = db.prepare('SELECT * FROM imports').all()
  assert.equal(imports[0].start, monthBefore(now))
  assert.equal(imports[0].end, now + 1)
  assert.equal(requests[0].url.username, '')
  assert.equal(requests[0].options.headers.Authorization, `Basic ${Buffer.from('user:secret').toString('base64')}`)
  await importOlder(db, access, now, fetcher)
  imports = db.prepare('SELECT * FROM imports ORDER BY start').all()
  assert.equal(imports[0].end, imports[1].start + 5 * 86400)
  assert.equal(imports[0].start, monthBefore(monthBefore(now)))
  await syncLatest(db, access, now + 86400, fetcher)
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM transactions').get().n, 1)
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM accounts').get().n, 1)
  db.close()
})

test('long catch-up requests stay under Bridge limit and cover the gap', async () => {
  const db = openDatabase(':memory:')
  await syncLatest(db, access, now, response(fixture()))
  const windows = []
  await syncLatest(db, access, now + 240 * 86400, async url => { windows.push([Number(url.searchParams.get('start-date')), Number(url.searchParams.get('end-date'))]); return new Response(JSON.stringify(fixture())) })
  assert.ok(windows.length > 1)
  for (const [start, end] of windows) assert.ok(end - start <= 90 * 86400)
  for (let i = 1; i < windows.length; i++) assert.equal(windows[i][0], windows[i - 1][1])
  db.close()
})

test('provider errors with no accounts and malformed data do not mark a range as imported', async () => {
  const db = openDatabase(':memory:')
  await assert.rejects(syncLatest(db, access, now, response({ errors: ['<b>Reconnect</b>'], accounts: [] })), /Reconnect/)
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM imports').get().n, 0)
  await assert.rejects(syncLatest(db, access, now, response({ errlist: [{ code: 'con.auth', msg: 'Reconnect bank' }], accounts: [] })), /Reconnect bank/)
  const bad = fixture(); bad.accounts[0].transactions.push({ id: 'bad' })
  assert.throws(() => saveImport(db, bad, 1, 2, 'history'), /invalid transaction/)
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM accounts').get().n, 0)
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM imports').get().n, 0)
  db.close()
})

test('partial provider errors save healthy accounts and a snapshot but leave the range to be fetched again', async () => {
  const db = openDatabase(':memory:')
  await syncLatest(db, access, now, response(fixture()))
  const partial = fixture()
  partial.accounts[0].balance = '200.00'; partial.accounts[0]['balance-date'] = now + 86400
  partial.accounts[0].transactions.push({ id: 't2', posted: now + 3600, amount: '-5.00', description: 'Lunch' })
  partial.connections = [{ conn_id: 'c2', name: 'Other Bank' }]
  partial.errlist = [{ code: 'con.auth', msg: 'Reauthentication required', conn_id: 'c2' }]
  const snapshotsBefore = db.prepare('SELECT COUNT(*) AS n FROM net_worth_snapshots').get().n
  const warnings = await syncLatest(db, access, now + 86400, response(partial))
  assert.deepEqual(warnings, ['Other Bank: Reauthentication required'])
  assert.equal(db.prepare('SELECT balance FROM accounts').get().balance, '200.00')
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM transactions').get().n, 2)
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM net_worth_snapshots').get().n, snapshotsBefore + 1)
  assert.equal(db.prepare('SELECT MAX(end) AS end FROM imports').get().end, now + 1)
  // Once the connection is fixed, the next sync starts from the last complete import again.
  const windows = []
  const clean = await syncLatest(db, access, now + 2 * 86400, async url => { windows.push(Number(url.searchParams.get('start-date'))); return new Response(JSON.stringify(fixture())) })
  assert.deepEqual(clean, [])
  assert.equal(windows[0], now + 2 * 86400 - 14 * 86400)
  assert.equal(db.prepare('SELECT MAX(end) AS end FROM imports').get().end, now + 2 * 86400 + 1)
  db.close()
})

test('a partial chunk keeps later chunks from being marked imported', async () => {
  const db = openDatabase(':memory:')
  await syncLatest(db, access, now, response(fixture()))
  let calls = 0
  const warnings = await syncLatest(db, access, now + 240 * 86400, async () => {
    const data = fixture()
    if (++calls === 1) data.errors = ['Reconnect']
    return new Response(JSON.stringify(data))
  })
  assert.ok(calls > 1)
  assert.deepEqual(warnings, ['Reconnect'])
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM imports').get().n, 1)
  db.close()
})

test('same transaction ID in different accounts is retained; stale balances cannot overwrite newer ones', () => {
  const db = openDatabase(':memory:'); const data = fixture()
  data.accounts.push({ ...data.accounts[0], id: 'savings', name: 'Savings', transactions: [...data.accounts[0].transactions] })
  saveImport(db, data, 1, 2, 'sync')
  data.accounts[0].balance = '1.00'; data.accounts[0]['balance-date'] = now - 1
  saveImport(db, data, 0, 1, 'history')
  assert.equal(db.prepare('SELECT COUNT(*) AS n FROM transactions').get().n, 2)
  assert.equal(db.prepare("SELECT balance FROM accounts WHERE name='Checking'").get().balance, '123.45')
  db.close()
})

test('invalid URLs and revoked credentials return useful errors', async () => {
  await assert.rejects(fetchAccounts('http://user:pass@example.com', 1, 2), /HTTPS/)
  await assert.rejects(fetchAccounts(access, 1, 2, async () => new Response('', { status: 403 })), /rejected/)
  await assert.rejects(fetchAccounts(access, 1, 2, async () => new Response('', { status: 524 })), /timed out.*524/)
  assert.equal(new Date(monthBefore(Date.UTC(2024, 2, 31) / 1000) * 1000).toISOString(), '2024-02-29T00:00:00.000Z')
})

test('follows same-origin SimpleFIN redirects without exposing credentials to another host', async () => {
  const visited = []
  const data = await fetchAccounts(access, 1, 2, async (url, options) => {
    visited.push({ url: String(url), authorization: options.headers.Authorization })
    return visited.length === 1
      ? new Response('', { status: 307, headers: { Location: '/simplefin/accounts?continue=abc' } })
      : new Response(JSON.stringify(fixture()))
  })
  assert.equal(data.accounts.length, 1)
  assert.equal(visited.length, 2)
  assert.equal(visited[1].url, 'https://example.com/simplefin/accounts?continue=abc')
  assert.equal(visited[1].authorization, visited[0].authorization)
  let calls = 0
  await assert.rejects(fetchAccounts(access, 1, 2, async () => {
    calls++
    return new Response('', { status: 307, headers: { Location: 'https://other.example/accounts' } })
  }), /redirect/)
  assert.equal(calls, 1)
})

const pendingRows = db => db.prepare('SELECT id, posted, amount, pending FROM transactions ORDER BY id').all().map(row => ({ ...row }))

test('syncs request pending transactions and store them flagged, dated by when they happened', async () => {
  const db = openDatabase(':memory:')
  const data = fixture()
  data.accounts[0].transactions.push({ id: 'p1', posted: 0, transacted_at: now - 50, amount: '-40.00', description: 'Gas hold', pending: true })
  const requests = []
  await syncLatest(db, access, now, async url => { requests.push(new URL(url)); return new Response(JSON.stringify(data)) })
  assert.equal(requests.at(-1).searchParams.get('pending'), '1')
  assert.deepEqual(pendingRows(db), [{ id: 'p1', posted: now - 50, amount: '-40.00', pending: 1 }, { id: 't1', posted: now - 100, amount: '-12.34', pending: 0 }])
  db.close()
})

test('pending transactions reconcile when they post under the same or a new ID', async () => {
  const db = openDatabase(':memory:')
  const first = fixture()
  first.accounts[0].transactions.push(
    { id: 'same', posted: 0, transacted_at: now - 50, amount: '-40.00', description: 'Gas hold', pending: true },
    { id: 'old-id', posted: 0, transacted_at: now - 40, amount: '-9.00', description: 'Coffee shop', pending: true },
  )
  await syncLatest(db, access, now, response(first))
  const second = fixture()
  second.accounts[0].transactions.push(
    { id: 'same', posted: now + 100, amount: '-35.50', description: 'Gas station' },
    { id: 'new-id', posted: now + 200, amount: '-9.75', description: 'Coffee shop' },
  )
  await syncLatest(db, access, now + 86400, response(second))
  assert.deepEqual(pendingRows(db), [
    { id: 'new-id', posted: now + 200, amount: '-9.75', pending: 0 },
    { id: 'same', posted: now + 100, amount: '-35.50', pending: 0 },
    { id: 't1', posted: now - 100, amount: '-12.34', pending: 0 },
  ])
  db.close()
})

test('a pending copy never overwrites a posted transaction, and history imports leave pending rows alone', async () => {
  const db = openDatabase(':memory:')
  await syncLatest(db, access, now, response(fixture()))
  const stale = fixture()
  stale.accounts[0].transactions = [{ id: 't1', posted: 0, amount: '-99.00', description: 'Coffee', pending: true }, { id: 'p1', posted: 0, transacted_at: now, amount: '-1.00', description: 'Hold', pending: true }]
  await syncLatest(db, access, now + 60, response(stale))
  assert.deepEqual(pendingRows(db), [{ id: 'p1', posted: now, amount: '-1.00', pending: 1 }, { id: 't1', posted: now - 100, amount: '-12.34', pending: 0 }])
  const requests = []
  const history = fixture(); history.accounts[0].transactions = [{ id: 'p2', posted: 0, amount: '-2.00', description: 'Other hold', pending: true }]
  await importOlder(db, access, now + 60, async url => { requests.push(new URL(url)); return new Response(JSON.stringify(history)) })
  assert.equal(requests[0].searchParams.get('pending'), null)
  assert.deepEqual(pendingRows(db).map(row => row.id), ['p1', 't1'])
  db.close()
})

test('existing databases gain the pending column', () => {
  const dir = mkdtempSync(join(tmpdir(), 'ddby-'))
  try {
    const path = join(dir, 'old.sqlite')
    const old = new DatabaseSync(path)
    old.exec(`CREATE TABLE transactions (account_key TEXT NOT NULL, id TEXT NOT NULL, posted INTEGER NOT NULL, transacted_at INTEGER, amount TEXT NOT NULL, description TEXT NOT NULL, PRIMARY KEY (account_key, id));
      INSERT INTO transactions VALUES ('a', 't1', 1, NULL, '1.00', 'Old')`)
    old.close()
    const db = openDatabase(path)
    assert.equal(db.prepare('SELECT pending FROM transactions').get().pending, 0)
    db.close()
    openDatabase(path).close()
  } finally { rmSync(dir, { recursive: true, force: true }) }
})
