export function dailySnapshots(snapshots) {
  const days = new Map()
  for (const snapshot of [...snapshots].sort((a, b) => a.captured_at - b.captured_at || a.id - b.id)) {
    const date = new Date(snapshot.captured_at)
    if (!Number.isFinite(date.getTime())) continue
    const key = `${date.getFullYear()}-${date.getMonth()}-${date.getDate()}`
    days.set(key, snapshot)
  }
  return [...days.values()]
}

export function chartData(snapshots, currency) {
  const days = dailySnapshots(snapshots)
  const rows = days.map(snapshot => {
    const total = snapshot.totals.find(item => item.currency === currency)
    const value = total ? Number(total.net_worth) : NaN
    return { snapshot, total, value: Number.isFinite(value) ? value : null }
  })
  const values = rows.filter(row => row.value !== null).map(row => row.value)
  if (!values.length) return { rows, segments: [], points: [], ticks: [] }
  const min = Math.min(...values), max = Math.max(...values)
  const pad = min === max ? Math.max(Math.abs(min) * 0.05, 1) : (max - min) * 0.1
  const low = min - pad, high = max + pad
  const first = days[0].captured_at, last = days[days.length - 1].captured_at
  const points = [], segments = []; let current = []
  for (const row of rows) {
    if (row.value === null) { if (current.length) segments.push(current); current = []; continue }
    const point = { ...row, x: first === last ? 500 : 12 + ((row.snapshot.captured_at - first) / (last - first)) * 976, y: 12 + (1 - (row.value - low) / (high - low)) * 196 }
    points.push(point); current.push(point)
  }
  if (current.length) segments.push(current)
  return { rows, points, segments, ticks: [high, (high + low) / 2, low] }
}
