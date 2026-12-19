import { date, money } from './format.js'

export const perMonth = (yearly) => Number(yearly) / 12

const short = (seconds) => date(seconds, { month: 'short', day: 'numeric' })

// Active subscriptions come first, then the most expensive.
const byCost = (a, b) => b.active - a.active || Number(b.yearly) - Number(a.yearly) || a.merchant.localeCompare(b.merchant)

export function groupSubscriptions(report, currency) {
  const groups = { confirmed: [], possible: [], dismissed: [] }
  for (const s of report?.subscriptions || []) if (s.currency === currency) groups[s.status].push(s)
  for (const list of Object.values(groups)) list.sort(byCost)
  return groups
}

export function reasonText(s) {
  if (s.reason === 'regular') return `${s.charges} charges at regular intervals`
  if (s.reason === 'repeat') return 'The same price twice, one period apart'
  if (s.reason === 'service') return s.charges === 1 ? 'Often a subscription · one charge so far' : `Often a subscription · ${s.charges} charges so far`
  return 'You added this'
}

export function renewalText(s) {
  const last = `Last paid ${short(s.last)}`
  if (!s.active) return `${last} · no charge since`
  return `${last} · next about ${date(s.next)}`
}

// Other cadences show what they add to an average month.
export const costNote = (s) => (s.cadence === 'Monthly' ? '' : `${money(perMonth(s.yearly), s.currency)} a month`)

export function nextCharge(confirmed, now = Date.now() / 1000) {
  return confirmed.filter((s) => s.active && s.next >= now - 86400).sort((a, b) => a.next - b.next)[0]
}
