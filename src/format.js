export const date = (seconds, options = { month: 'short', day: 'numeric', year: 'numeric' }) => new Date(seconds * 1000).toLocaleDateString('en-US', { ...options, timeZone: 'UTC' })
export function money(value, currency = 'USD') {
  const number = Number(value)
  try { return new Intl.NumberFormat('en-US', { style: 'currency', currency }).format(value) }
  catch { return `${number.toLocaleString('en-US', { maximumFractionDigits: 2 })} ${currency}` }
}
export function amount(value, currency) { return `${Number(value) > 0 ? '+' : Number(value) < 0 ? '−' : ''}${money(Math.abs(Number(value)), currency)}` }
export function compactMoney(value, currency) {
  return new Intl.NumberFormat('en-US', {
    ...(/^[a-z]{3}$/i.test(currency) ? { style: 'currency', currency } : {}),
    notation: 'compact',
    maximumFractionDigits: 2,
  }).format(value)
}
