import 'dotenv/config'
import express from 'express'
import { resolve } from 'node:path'
import { createServer } from 'node:http'
import { setDefaultResultOrder } from 'node:dns'
import { openDatabase } from './db.js'
import { listAccounts, saveAccountSettings, calculateNetWorth, createManualAccount, updateManualAccount, deleteManualAccount, initializeNetWorthHistory, listNetWorthHistory } from './accounts.js'
import { accessUrl, importOlder, syncLatest } from './simplefin.js'

// Prefer IPv4 when both families are available; IPv6 remains a fallback.
setDefaultResultOrder('ipv4first')

const app = express()
const db = openDatabase()
initializeNetWorthHistory(db)
let syncing = false
app.disable('x-powered-by')
app.use(express.json({ limit: '4kb' }))
app.use('/api', (req, res, next) => {
  res.set('Cache-Control', 'no-store')
  // Local services without login must not accept browser requests from other sites.
  const host = req.get('host') || ''
  if (!/^(localhost|127\.0\.0\.1)(:\d+)?$/i.test(host)) return res.status(403).json({ error: 'Local access only.' })
  const origin = req.get('origin')
  if (origin) {
    let parsed
    try { parsed = new URL(origin) } catch { return res.status(403).json({ error: 'Invalid origin.' }) }
    if (!['localhost', '127.0.0.1'].includes(parsed.hostname) || !['http:', 'https:'].includes(parsed.protocol)) return res.status(403).json({ error: 'Local access only.' })
  }
  next()
})
app.get('/api/overview', (_req, res) => {
  const accounts = listAccounts(db)
  const imports = db.prepare('SELECT start, end, kind, completed_at FROM imports ORDER BY start DESC').all()
  const count = db.prepare('SELECT COUNT(*) AS count FROM transactions').get().count
  res.json({ configured: Boolean(accessUrl()), accounts, imports, transactionCount: count, netWorth: calculateNetWorth(accounts) })
})
app.get('/api/net-worth-history', (_req, res) => res.json({ snapshots: listNetWorthHistory(db) }))
app.post('/api/manual-accounts', (req, res) => {
  try { res.status(201).json({ key: createManualAccount(db, req.body) }) }
  catch (error) { res.status(400).json({ error: error.message }) }
})
app.put('/api/manual-accounts', (req, res) => {
  try { updateManualAccount(db, req.body); res.json({ ok: true }) }
  catch (error) { res.status(error.message === 'Manual account not found.' ? 404 : 400).json({ error: error.message }) }
})
app.delete('/api/manual-accounts', (req, res) => {
  try { deleteManualAccount(db, req.body?.accountKey); res.json({ ok: true }) }
  catch (error) { res.status(error.message === 'Manual account not found.' ? 404 : 400).json({ error: error.message }) }
})
app.put('/api/account-settings', (req, res) => {
  try {
    if (db.prepare('SELECT 1 FROM manual_accounts WHERE account_key = ?').get(req.body?.accountKey ?? '')) throw new Error('Edit manual accounts using the manual account form.')
    saveAccountSettings(db, req.body)
    res.json({ ok: true })
  } catch (error) {
    res.status(error.message === 'Account not found.' ? 404 : 400).json({ error: error.message })
  }
})
app.get('/api/transactions', (req, res) => {
  const where = []; const params = []
  if (req.query.account) { where.push('t.account_key = ?'); params.push(String(req.query.account)) }
  if (req.query.search) { where.push("LOWER(t.description) LIKE ? ESCAPE '\\'"); params.push(`%${String(req.query.search).toLowerCase().replace(/[\\%_]/g, '\\$&')}%`) }
  if (req.query.direction === 'in') where.push('CAST(t.amount AS REAL) > 0')
  if (req.query.direction === 'out') where.push('CAST(t.amount AS REAL) < 0')
  if (/^\d{4}-\d{2}$/.test(req.query.month || '')) {
    const start = Date.parse(`${req.query.month}-01T00:00:00Z`) / 1000
    if (Number.isFinite(start)) { const end = new Date(start * 1000); end.setUTCMonth(end.getUTCMonth() + 1); where.push('t.posted >= ? AND t.posted < ?'); params.push(start, end.getTime() / 1000) }
  }
  const clause = where.length ? `WHERE ${where.join(' AND ')}` : ''
  const count = db.prepare(`SELECT COUNT(*) AS count FROM transactions t ${clause}`).get(...params).count
  const offset = Math.max(0, Math.min(Number.parseInt(req.query.offset, 10) || 0, 1000000))
  const rows = db.prepare(`SELECT t.*, a.name AS account_name, a.institution, a.currency FROM transactions t JOIN accounts a ON a.key=t.account_key ${clause} ORDER BY t.pending DESC, t.posted DESC, t.id DESC LIMIT 50 OFFSET ?`).all(...params, offset)
  res.json({ transactions: rows, count, offset })
})
app.post('/api/:action(sync|history)', async (req, res) => {
  if (syncing) return res.status(409).json({ error: 'An import is already in progress.' })
  const value = accessUrl()
  if (!value) return res.status(400).json({ error: 'SimpleFIN is not configured. Follow the setup instructions in the README.' })
  syncing = true
  try {
    const warnings = req.params.action === 'sync' ? await syncLatest(db, value) : await importOlder(db, value)
    res.json({ ok: true, warnings })
  } catch (error) { res.status(502).json({ error: error.message || 'Import failed.' }) }
  finally { syncing = false }
})
const server = createServer(app)
if (process.argv.includes('--dev')) {
  const { createServer: createViteServer } = await import('vite')
  const vite = await createViteServer({ server: { middlewareMode: true, hmr: { server } }, appType: 'spa' })
  app.use(vite.middlewares)
} else {
  app.use(express.static(resolve('dist')))
  app.get(['/transactions', '/accounts'], (_req, res) => res.sendFile(resolve('dist/index.html')))
}
server.listen(Number(process.env.PORT || 3001), '127.0.0.1', () => console.log(`DDBY is available at http://127.0.0.1:${process.env.PORT || 3001}`))
