import { test } from 'node:test'
import assert from 'node:assert/strict'
import { benefitStatus, cardLabel, dollars, feeCoverage, periodLabel, sortBenefits } from '../src/cards.js'

const now = Date.UTC(2026, 11, 16, 15) / 1000
const jan1 = Date.UTC(2027, 0, 1) / 1000
const base = { tracked: true, unit: 'usd', patterns: ['resy credit'], period: 'quarterly', amount: '100', used: '0', remaining: '100', end: jan1, lastUsed: 0, partialHistory: false }

test('dollars drops whole cents only', () => {
  assert.equal(dollars('25'), '$25')
  assert.equal(dollars('12.95'), '$12.95')
  assert.equal(dollars('1284'), '$1,284')
})

test('benefit status flags credits about to reset', () => {
  const s = benefitStatus(base, null, now)
  assert.equal(s.urgent, true)
  assert.equal(s.note, 'Use by Dec 31 · 16 days left')
  const done = benefitStatus({ ...base, used: '100', remaining: '0' }, null, now)
  assert.deepEqual([done.done, done.pct, done.urgent, done.note], [true, 100, false, 'Used · resets Jan 1'])
  assert.equal(benefitStatus({ ...base, period: 'multiyear', years: 4, end: 0 }, null, now).note, 'Available now')
})

test('short history is called out instead of showing an unused benefit as missed', () => {
  const card = { historyStart: Date.UTC(2026, 9, 17) / 1000 }
  const s = benefitStatus({ ...base, period: 'annual', end: Date.UTC(2027, 1, 1) / 1000, partialHistory: true }, card, now)
  assert.equal(s.note, 'History starts Oct 17 · import more to fill the period')
})

test('sorting puts unused benefits first and hides untracked ones', () => {
  const rows = sortBenefits(
    [
      { ...base, id: 'done', used: '100', remaining: '0' },
      { ...base, id: 'hidden', tracked: false },
      { ...base, id: 'later', end: jan1 + 86400 * 90 },
      { ...base, id: 'soon' },
      { ...base, id: 'anytime', period: 'multiyear', end: 0 },
    ],
    now,
  )
  assert.deepEqual(rows.map((r) => r.id), ['soon', 'later', 'anytime', 'done'])
})

test('fee coverage and labels', () => {
  assert.deepEqual(feeCoverage({ fee: '895', captured: '447.5' }), { pct: 50, covered: false, label: '50% of fee' })
  assert.equal(feeCoverage({ fee: '325', captured: '400' }).label, 'Fee covered')
  assert.equal(feeCoverage({ fee: '0', captured: '0' }).label, 'No annual fee')
  assert.equal(periodLabel({ period: 'multiyear', years: 4 }), 'Every 4 years')
  assert.equal(cardLabel({ name: 'Platinum Card® (1006)' }), '•• 1006')
})
