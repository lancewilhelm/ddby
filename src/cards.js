import { money } from './format.js'

export const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']

const PERIODS = {
  monthly: 'Monthly',
  quarterly: 'Quarterly',
  semiannual: 'Every 6 months',
  annual: 'Calendar year',
  cardmember: 'Cardmember year',
}

export const periodLabel = (b) => (b.period === 'multiyear' ? `Every ${b.years || 1} years` : PERIODS[b.period] || b.period)

// Whole-dollar amounts drop the cents, so "$25" rather than "$25.00".
export function dollars(value, currency = 'USD') {
  const text = money(value, currency)
  return Number.isInteger(Number(value)) ? text.replace(/\.00(?=\D*$)/, '') : text
}

const DAY = 86400
const shortDate = (seconds) => new Date(seconds * 1000).toLocaleDateString('en-US', { month: 'short', day: 'numeric', timeZone: 'UTC' })

export function daysLeft(end, now = Date.now() / 1000) {
  return Math.max(0, Math.ceil((end - now) / DAY))
}

// Period ends are exclusive (the first of the next month), so the last day to use it is one day earlier.
export const useBy = (end) => shortDate(end - DAY)

export function amountText(b, value, currency) {
  if (b.unit === 'night') return `${Number(value)} ${Number(value) === 1 ? 'night' : 'nights'}`
  return dollars(value, currency)
}

// benefitStatus describes one benefit row: how full its bar is and what the note under its name says.
export function benefitStatus(b, card, now = Date.now() / 1000) {
  const total = Number(b.amount)
  const used = Number(b.used)
  const done = total > 0 && Number(b.remaining) === 0
  const pct = total > 0 ? Math.min(100, Math.round((used / total) * 100)) : 0
  const left = b.end ? daysLeft(b.end, now) : null
  // Monthly credits only turn urgent in their last week, or they would be urgent half the time.
  const urgent = !done && left !== null && left <= (b.period === 'monthly' ? 7 : 21) && used < total
  const manual = !b.patterns.length
  let note
  if (b.period === 'multiyear' && !b.end) note = 'Available now'
  else if (done) note = `Used · resets ${useBy(b.end + DAY)}`
  else if (urgent) note = `Use by ${useBy(b.end)} · ${left} ${left === 1 ? 'day' : 'days'} left`
  else if (manual) note = `Log uses by hand · resets ${useBy(b.end + DAY)}`
  else if (b.partialHistory && used === 0 && card?.historyStart) note = `History starts ${shortDate(card.historyStart)} · import more to fill the period`
  else if (b.lastUsed) note = `Last credit ${shortDate(b.lastUsed)} · resets ${useBy(b.end + DAY)}`
  else note = `Resets ${useBy(b.end + DAY)}`
  return { done, pct, urgent, manual, note }
}

// Unfinished benefits come first, soonest reset first; used ones sink to the bottom.
export function sortBenefits(benefits, now = Date.now() / 1000) {
  const rank = (b) => (benefitStatus(b, null, now).done ? 2 : b.end ? 0 : 1)
  return benefits
    .filter((b) => b.tracked)
    .slice()
    .sort((a, b) => rank(a) - rank(b) || (a.end || 0) - (b.end || 0) || Number(b.remaining) - Number(a.remaining))
}

export function feeCoverage(card) {
  const fee = Number(card.fee)
  const captured = Number(card.captured)
  if (fee <= 0) return { pct: captured > 0 ? 100 : 0, covered: true, label: 'No annual fee' }
  const pct = Math.min(100, Math.round((captured / fee) * 100))
  return { pct, covered: captured >= fee, label: captured >= fee ? 'Fee covered' : `${pct}% of fee` }
}

export const cardLabel = (card) => {
  const digits = /\((\d{4,5})\)\s*$/.exec(card.name)?.[1]
  return digits ? `•• ${digits}` : card.name
}
