import Decimal from 'decimal.js'

const dayMs = 86400000
export function monthName(month) {
  return new Date(month + '-01T00:00Z').toLocaleDateString('en-US', {
    month: 'long',
    year: 'numeric',
    timeZone: 'UTC',
  })
}

export function previousMonth(month) {
  return new Date(Date.parse(month + '-01T00:00Z') - dayMs).toISOString().slice(0, 7)
}

// Use the same UTC boundaries as Insights. Don't extend the line beyond the
// last import, or present missing days at the start as zero spending.
export function series(row, imports, now = Date.now()) {
  const start = Date.parse(row.month + '-01T00:00Z')
  const end = new Date(start)
  end.setUTCMonth(end.getUTCMonth() + 1, 0)
  const length = end.getUTCDate()
  const day = (ms) => Math.floor((ms - start) / dayMs) + 1
  const daily = row.dailySpending ?? {}
  const known = Object.keys(daily).map(Number)
  for (const range of imports) {
    const first = Math.max(1, day(range.start * 1000))
    const last = Math.min(length, day(range.end * 1000 - 1))
    if (last >= first) known.push(first, last)
  }
  const first = known.length ? Math.min(...known) : 1
  const last = Math.min(length, Math.max(1, day(now)), known.length ? Math.max(...known) : length)
  const values = [new Decimal(0)]
  for (let i = 1; i <= last; i++) values.push(values[i - 1].plus(daily[i] ?? 0))
  return { first, last, length, values, partial: first > 1 || last < Math.min(length, day(now)) }
}

export function comparisonDay(a, b) {
  if (!b || a.first !== 1 || b.first !== 1) return null
  if (a.last === a.length && b.last === b.length) return [a.last, b.last]
  const day = Math.min(a.last, b.last)
  return [day, day]
}

// A late start means we cannot compare calendar dates. Use elapsed days
// since each import began, keeping the original dates for labels.
export function plotSeries(data, elapsed) {
  if (!data) return null
  const offset = elapsed ? data.first - 1 : 0
  return {
    ...data,
    first: data.first - offset,
    last: data.last - offset,
    length: elapsed ? data.last - offset : data.length,
    values: data.values.slice(offset),
    offset,
  }
}

// The 12 calendar months ending with the current UTC month, oldest first.
// Months without posted activity stay in the list with a null row.
export function pastYear(rows, imports, now = Date.now()) {
  const current = new Date(now).toISOString().slice(0, 7)
  const months = [current]
  while (months.length < 12) months.unshift(previousMonth(months[0]))
  return months.map((month) => {
    const row = rows.find((item) => item.month === month) ?? null
    return { month, row, current: month === current, coverage: row && series(row, imports, now) }
  })
}

// Round a chart's top value up so that its four gridlines land on short numbers.
export function axisTop(peak) {
  const step = Math.max(1, peak) / 4
  const unit = 10 ** Math.floor(Math.log10(step))
  return Math.ceil(step / unit) * unit * 4
}
