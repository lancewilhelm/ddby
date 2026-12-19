import test from 'node:test'
import assert from 'node:assert/strict'
import { axisTop, pastYear, series, comparisonDay, previousMonth, plotSeries } from '../src/spending.js'

const now = Date.parse('2026-12-13T12:00Z')
const imports = [{ start: Date.parse('2024-02-01') / 1000, end: now / 1000 }]
const sample = (month) => series({ month, dailySpending: { 1: '0.1', 3: '0.2' } }, imports, now)
test('spending accumulates exact posted amounts and stops at today', () => {
  const dec = sample('2026-12')
  assert.equal(dec.last, 13)
  assert.equal(dec.values[2].toString(), '0.1')
  assert.equal(dec.values[13].toString(), '0.3')
  assert.deepEqual(comparisonDay(dec, sample('2026-11')), [13, 13])
  assert.equal(previousMonth('2026-01'), '2025-12')
})
test('completed months compare totals even with unequal lengths', () => {
  assert.deepEqual(comparisonDay(sample('2024-03'), sample('2024-02')), [31, 29])
  assert.deepEqual(comparisonDay(sample('2026-02'), sample('2026-01')), [28, 31])
})
test('partial imports do not imply a full month of data', () => {
  const incomplete = series(
    { month: '2026-11', dailySpending: { 17: '20' } },
    [{ start: Date.parse('2026-11-10') / 1000, end: Date.parse('2026-11-22') / 1000 }],
    now,
  )
  assert.equal(incomplete.first, 10)
  assert.equal(incomplete.last, 21)
  assert.equal(incomplete.partial, true)
  assert.equal(comparisonDay(sample('2026-12'), incomplete), null)
  assert.equal(comparisonDay(sample('2026-12'), null), null)
})

test('December 1–11 overlaps November 13–30 without creating zero-spend dates', () => {
  const ranges = [{ start: Date.parse('2026-11-13') / 1000, end: Date.parse('2026-12-12') / 1000 }]
  const dec = series({ month: '2026-12', dailySpending: { 11: '100' } }, ranges, now)
  const nov = series({ month: '2026-11', dailySpending: { 13: '10', 23: '20', 30: '5' } }, ranges, now)
  assert.equal(comparisonDay(dec, nov), null)
  const a = plotSeries(dec, true)
  const b = plotSeries(nov, true)
  assert.equal(a.first, b.first)
  assert.equal(b.last, 18)
  assert.equal(b.values[a.last].toString(), '30')
  assert.equal(a.last + b.offset, 23)
  assert.equal(nov.first, 13)
  ranges.push({ start: Date.parse('2026-10-13') / 1000, end: Date.parse('2026-11-14') / 1000 })
  const restored = series({ month: '2026-11', dailySpending: { 3: '10', 13: '20' } }, ranges, now)
  assert.deepEqual(comparisonDay(dec, restored), [11, 11])
  assert.equal(plotSeries(restored, false).values[11].toString(), '10')
})

test('the past year ends with the current month and keeps empty months', () => {
  const rows = ['2026-12', '2026-10', '2026-01', '2025-12'].map((month) => ({ month }))
  const year = pastYear(rows, [{ start: Date.parse('2026-01-15') / 1000, end: now / 1000 }], now)
  assert.equal(year.length, 12)
  assert.deepEqual([year[0].month, year[11].month], ['2026-01', '2026-12'])
  assert.deepEqual(year.filter((m) => m.row).map((m) => m.month), ['2026-01', '2026-10', '2026-12'])
  assert.deepEqual(year.filter((m) => m.coverage?.partial).map((m) => m.month), ['2026-01'])
  assert.deepEqual(year.filter((m) => m.current).map((m) => m.month), ['2026-12'])
})
test('axis tops cover the peak in four round steps', () => {
  assert.equal(axisTop(5123), 8000)
  assert.equal(axisTop(4000), 4000)
  assert.ok(axisTop(0) > 0)
})
