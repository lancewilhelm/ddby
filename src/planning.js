const day = 86400000
export const iso = (t) => new Date(t).toISOString().slice(0, 10)
export function occurrence(last, cadence, n) {
  if (cadence === 'Weekly' || cadence === 'Every two weeks') return last + n * day * (cadence === 'Weekly' ? 7 : 14)
  const d = new Date(last)
  const month = d.getUTCMonth() + n * ({ Monthly: 1, Quarterly: 3, Yearly: 12 }[cadence] || 1)
  const end = new Date(Date.UTC(d.getUTCFullYear(), month + 1, 0)).getUTCDate()
  return Date.UTC(d.getUTCFullYear(), month, Math.min(end, d.getUTCDate()))
}
export function upcoming(report, currency, now = Date.now()) {
  const today = Math.floor(now / day) * day
  const events = []
  for (const [list, sign] of [
    [report.paychecks, 1],
    [report.recurring, -1],
  ]) {
    for (const item of list) {
      if (item.currency !== currency) continue
      const last = Math.floor((item.last * 1000) / day) * day
      // Once a full expected payment has been missed, stop projecting the series.
      if (occurrence(last, item.cadence, 1) < today) continue
      for (let n = 1; n <= 14; n++) {
        const when = occurrence(last, item.cadence, n)
        if (when >= today + 90 * day) break
        events.push({ ...item, when, change: sign * Number(item.amount) })
      }
    }
  }
  return events.sort((a, b) => a.when - b.when || a.change - b.change)
}
export function scenario(input) {
  const { income, spending, cash, investments, purchase, raise, cut, target } = Object.fromEntries(
    Object.entries(input).map(([k, v]) => [k, Number(v) || 0]),
  )
  const cost = Math.max(0, spending - cut)
  const net = income + raise - cost
  const gap = Math.max(0, target - investments)
  return {
    net,
    rate: income + raise > 0 ? (100 * net) / (income + raise) : null,
    runway: cost > 0 ? Math.max(0, cash - purchase) / cost : null,
    months: gap === 0 ? 0 : net > 0 ? Math.ceil(gap / net) : null,
    baseline: cash + 12 * (income - spending),
    projected: cash - purchase + 12 * net,
  }
}
export function cashBalance(accounts, currency) {
  return accounts
    .filter((a) => a.currency === currency && a.included && ['checking', 'savings', 'cash'].includes(a.account_type))
    .reduce((sum, a) => sum + Number(a.balance_override ?? (a.sign_mode === 'inverted' ? -a.balance : a.balance)), 0)
}
