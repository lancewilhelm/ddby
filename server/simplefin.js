import { readFileSync } from 'node:fs'
import { recordNetWorthSnapshot } from './accounts.js'

const DAY = 86400
// Card holds can stay pending for over a week, so syncs always look back at least this far to see them.
const PENDING_LOOKBACK = 14 * DAY
export function accessUrl() {
  if (process.env.SIMPLEFIN_ACCESS_URL) return process.env.SIMPLEFIN_ACCESS_URL.trim()
  try { return readFileSync(process.env.SIMPLEFIN_ACCESS_FILE || '.local/simplefin-access', 'utf8').trim() } catch (error) {
    if (error.code === 'ENOENT') return ''
    throw error
  }
}
export function validateAccessUrl(value) {
  let url
  try { url = new URL(value) } catch { throw new Error('The SimpleFIN access URL is invalid.') }
  if (url.protocol !== 'https:' || !url.username || !url.password || url.search || url.hash) throw new Error('The SimpleFIN access URL must be an HTTPS URL with credentials and no query or fragment.')
  return url
}
export function monthBefore(seconds) {
  const date = new Date(seconds * 1000)
  const day = date.getUTCDate()
  date.setUTCDate(1)
  date.setUTCMonth(date.getUTCMonth() - 1)
  const lastDay = new Date(Date.UTC(date.getUTCFullYear(), date.getUTCMonth() + 1, 0)).getUTCDate()
  date.setUTCDate(Math.min(day, lastDay))
  return Math.floor(date.getTime() / 1000)
}
export async function fetchAccounts(value, start, end, fetcher = fetch, { pending = false } = {}) {
  const url = validateAccessUrl(value)
  const credentials = `${decodeURIComponent(url.username)}:${decodeURIComponent(url.password)}`
  url.username = ''; url.password = ''
  url.pathname = `${url.pathname.replace(/\/$/, '')}/accounts`
  url.searchParams.set('start-date', String(start))
  url.searchParams.set('end-date', String(end))
  if (pending) url.searchParams.set('pending', '1')
  // A version is not forced: older SimpleFIN servers may implement v1 only.
  let response
  let requestUrl = url
  const signal = AbortSignal.timeout(5 * 60 * 1000)
  for (let redirects = 0; ; redirects++) {
    try {
      response = await fetcher(requestUrl, { headers: { Authorization: `Basic ${Buffer.from(credentials).toString('base64')}` }, redirect: 'manual', signal })
    } catch (error) {
      if (error.name === 'TimeoutError') throw new Error('SimpleFIN did not respond within 5 minutes. Try syncing again later.')
      throw new Error('Could not reach SimpleFIN. Check your connection and try again.')
    }
    if (![301, 302, 303, 307, 308].includes(response.status)) break
    const location = response.headers.get('location')
    let next
    try { next = new URL(location, requestUrl) } catch { throw new Error('SimpleFIN returned an invalid redirect.') }
    if (!location || redirects >= 10 || next.protocol !== 'https:' || next.origin !== url.origin || next.username || next.password) {
      throw new Error('SimpleFIN returned an unsafe or unsupported redirect.')
    }
    requestUrl = next
  }
  if (response.status === 403) throw new Error('SimpleFIN rejected the access URL. It may have been revoked; check your connection in SimpleFIN Bridge.')
  if (response.status === 524) throw new Error('SimpleFIN timed out while preparing your data (HTTP 524). Check your bank connections in SimpleFIN Bridge, then try again later.')
  if (!response.ok) throw new Error(`SimpleFIN returned an error (HTTP ${response.status}).`)
  let data
  try { data = await response.json() } catch { throw new Error('SimpleFIN returned an invalid response.') }
  if (!data || !Array.isArray(data.accounts)) throw new Error('SimpleFIN returned an invalid account list.')
  const warnings = providerWarnings(data)
  // SimpleFIN still returns healthy accounts when some connections fail. Only a response with nothing usable is fatal.
  if (warnings.length && !data.accounts.length) throw new Error(`SimpleFIN reported: ${warnings.join('; ')}`)
  return { ...data, warnings }
}
export function providerWarnings(data) {
  const connections = new Map((Array.isArray(data.connections) ? data.connections : []).map(connection => [connection.conn_id, connection]))
  const errors = [...(Array.isArray(data.errors) ? data.errors : []), ...(Array.isArray(data.errlist) ? data.errlist : [])]
  return errors.map(error => {
    const text = typeof error === 'string' ? error : (error?.msg || error?.message || error?.description || JSON.stringify(error))
    const message = String(text).replace(/<[^>]*>/g, '').trim().slice(0, 400)
    const connection = typeof error === 'object' && error ? connections.get(error.conn_id) : null
    const name = connection?.org_name || connection?.name
    return name && !message.includes(name) ? `${name}: ${message}` : message
  })
}

function accountKey(account) {
  // v1 account ids are unique within their organization; v2 ids within a connection.
  return JSON.stringify([account.conn_id || account.org?.['sfin-url'] || account.org?.domain || 'unknown', account.id])
}
// recordRange=false saves accounts and transactions without marking the range imported, so a later
// request covers it again once failing connections are fixed.
// replacePending=true treats the response as each returned account's complete current pending list: pending rows
// it no longer contains have posted (possibly under a new ID) or been dropped by the bank, so they are removed.
export function saveImport(db, data, start, end, kind, { now = Math.floor(Date.now() / 1000), recordRange = true, replacePending = false } = {}) {
  const connections = new Map((data.connections || []).map(connection => [connection.conn_id, connection]))
  const accountStmt = db.prepare(`INSERT INTO accounts VALUES (?, ?, ?, ?, ?, ?, ?)
    ON CONFLICT(key) DO UPDATE SET name=excluded.name, institution=excluded.institution, currency=excluded.currency,
    balance=CASE WHEN excluded.balance_date >= balance_date THEN excluded.balance ELSE balance END,
    available_balance=CASE WHEN excluded.balance_date >= balance_date THEN excluded.available_balance ELSE available_balance END,
    balance_date=MAX(balance_date, excluded.balance_date)`)
  // A pending copy never overwrites a transaction that has already posted.
  const transactionStmt = db.prepare(`INSERT INTO transactions (account_key,id,posted,transacted_at,amount,description,pending) VALUES (?, ?, ?, ?, ?, ?, ?)
    ON CONFLICT(account_key,id) DO UPDATE SET posted=excluded.posted, transacted_at=excluded.transacted_at, amount=excluded.amount, description=excluded.description, pending=excluded.pending
    WHERE excluded.pending = 0 OR transactions.pending = 1`)
  const clearPendingStmt = db.prepare('DELETE FROM transactions WHERE account_key = ? AND pending = 1')
  db.exec('BEGIN')
  try {
    for (const account of data.accounts) {
      if (typeof account.id !== 'string' || typeof account.name !== 'string' || typeof account.currency !== 'string' || typeof account.balance !== 'string' || !Number.isFinite(account['balance-date'])) throw new Error('SimpleFIN returned an invalid account.')
      const key = accountKey(account)
      const connection = connections.get(account.conn_id)
      const institution = connection?.org_name || connection?.name || account.org?.name || account.org?.domain || 'Connected account'
      accountStmt.run(key, account.name, institution, account.currency, account.balance, account['available-balance'] ?? null, account['balance-date'])
      if (replacePending) clearPendingStmt.run(key)
      for (const transaction of account.transactions || []) {
        const pending = Boolean(transaction.pending)
        if (pending && !replacePending) continue
        if (typeof transaction.id !== 'string' || typeof transaction.description !== 'string' || typeof transaction.amount !== 'string' || !Number.isFinite(transaction.posted) || (!pending && transaction.posted <= 0)) throw new Error('SimpleFIN returned an invalid transaction.')
        const transactedAt = Number.isFinite(transaction.transacted_at) && transaction.transacted_at > 0 ? transaction.transacted_at : null
        // Pending transactions may have posted=0; date them by when they happened so they sort and filter sensibly.
        const date = transaction.posted > 0 ? transaction.posted : (transactedAt ?? now)
        transactionStmt.run(key, transaction.id, date, transaction.transacted_at ?? null, transaction.amount, transaction.description, pending ? 1 : 0)
      }
    }
    if (recordRange) db.prepare('INSERT INTO imports (start,end,kind,completed_at) VALUES (?,?,?,?)').run(start, end, kind, now)
    recordNetWorthSnapshot(db, kind === 'sync' ? 'sync' : 'history_import')
    db.exec('COMMIT')
  } catch (error) { db.exec('ROLLBACK'); throw error }
}

export async function importRange(db, value, start, end, kind, fetcher = fetch) {
  // Bridge limits each request to 90 days. Five days of overlap catches late postings.
  // Imported coverage must stay contiguous, so after a partial chunk no later chunk is recorded either.
  const warnings = new Set()
  let cursor = start
  while (cursor < end) {
    const chunkEnd = Math.min(cursor + 85 * DAY, end)
    // Only a sync's final chunk reaches the present, so it alone asks for (and reconciles) pending transactions.
    const pending = kind === 'sync' && chunkEnd === end
    const data = await fetchAccounts(value, cursor, chunkEnd, fetcher, { pending })
    data.warnings.forEach(warning => warnings.add(warning))
    saveImport(db, data, cursor, chunkEnd, kind, { recordRange: !warnings.size, replacePending: pending })
    cursor = chunkEnd
  }
  return [...warnings]
}
export async function syncLatest(db, value, now = Math.floor(Date.now() / 1000), fetcher = fetch) {
  const latest = db.prepare('SELECT MAX(end) AS end FROM imports').get().end
  const start = latest == null ? monthBefore(now) : Math.min(latest - 5 * DAY, now - PENDING_LOOKBACK)
  return importRange(db, value, start, now + 1, 'sync', fetcher)
}
export async function importOlder(db, value, now = Math.floor(Date.now() / 1000), fetcher = fetch) {
  const oldest = db.prepare('SELECT MIN(start) AS start FROM imports').get().start
  if (oldest == null) throw new Error('Sync your accounts before importing older history.')
  return importRange(db, value, monthBefore(oldest), Math.min(oldest + 5 * DAY, now + 1), 'history', fetcher)
}
