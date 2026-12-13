import test from 'node:test'
import assert from 'node:assert/strict'
import { series, comparisonDay, previousMonth } from '../src/spending.js'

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
