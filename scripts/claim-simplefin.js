import 'dotenv/config'
import { mkdirSync, writeFileSync } from 'node:fs'
import { dirname } from 'node:path'
import { setDefaultResultOrder } from 'node:dns'
import { createInterface } from 'node:readline'
import { Writable } from 'node:stream'
import { validateAccessUrl } from '../server/simplefin.js'

// Match the server's address preference when contacting SimpleFIN.
setDefaultResultOrder('ipv4first')

async function promptForToken() {
  if (!process.stdin.isTTY || !process.stdout.isTTY) {
    throw new Error('Run this command in a terminal, or set SIMPLEFIN_SETUP_TOKEN in the environment.')
  }
  // Readline handles terminal editing; its output is discarded so the token is never echoed.
  const hiddenOutput = new Writable({ write(_chunk, _encoding, callback) { callback() } })
  const input = createInterface({ input: process.stdin, output: hiddenOutput, terminal: true })
  process.stdout.write('Paste your SimpleFIN setup token (input is hidden), then press Enter: ')
  try {
    return await new Promise((resolve, reject) => {
      input.question('', resolve)
      input.once('SIGINT', () => reject(new Error('Setup cancelled.')))
      input.once('close', () => reject(new Error('Setup cancelled.')))
    })
  } finally {
    input.close()
    process.stdout.write('\n')
  }
}
const path = process.env.SIMPLEFIN_ACCESS_FILE || '.local/simplefin-access'
try {
  const { existsSync } = await import('node:fs')
  if (existsSync(path)) throw new Error(`An access file already exists at ${path}. Move it aside before claiming a new token.`)
  const token = process.env.SIMPLEFIN_SETUP_TOKEN || await promptForToken()
  if (!token.trim()) throw new Error('No setup token was entered. Run the command again to try.')
  let claim
  try { claim = new URL(Buffer.from(token.trim(), 'base64').toString('utf8')) }
  catch { throw new Error('The setup token is invalid. Copy the whole token from SimpleFIN Bridge and try again.') }
  if (claim.protocol !== 'https:' || claim.username || claim.password) throw new Error('The setup token is not a valid HTTPS claim URL.')
  // Ensure we never consume a one-time token if saving the result would overwrite a credential.
  mkdirSync(dirname(path), { recursive: true, mode: 0o700 })
  const response = await fetch(claim, { method: 'POST', redirect: 'error', signal: AbortSignal.timeout(30000) })
  if (!response.ok) throw new Error(`Claim failed (HTTP ${response.status}). The setup token may have been used or compromised; check and disable it in SimpleFIN Bridge if necessary.`)
  const value = (await response.text()).trim()
  validateAccessUrl(value)
  try { writeFileSync(path, `${value}\n`, { mode: 0o600, flag: 'wx' }) }
  catch { throw new Error(`The token was claimed, but the access URL could not be saved to ${path}. Generate a new setup token and try again.`) }
  console.log(`SimpleFIN access saved to ${path}. You can now start DDBY.`)
} catch (error) { console.error(error.message); process.exitCode = 1 }
