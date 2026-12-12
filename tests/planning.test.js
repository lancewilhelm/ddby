import test from 'node:test'
import assert from 'node:assert/strict'
import { cashBalance, occurrence, scenario, upcoming } from '../src/planning.js'

test('calendar preserves the anchor date when February is shorter', () => {
  const last = Date.UTC(2028, 0, 31)
  assert.equal(occurrence(last, 'Monthly', 1), Date.UTC(2028, 1, 29))
  assert.equal(occurrence(last, 'Monthly', 2), Date.UTC(2028, 2, 31))
})
test('projection ignores stale series, other currencies and charges beyond the horizon', () => {
  const now = Date.UTC(2026, 11, 12)
  const item = { currency: 'USD', cadence: 'Monthly', amount: '40', last: Date.UTC(2026, 11, 1) / 1000 }
  const events = upcoming(
    { recurring: [item, { ...item, currency: 'EUR' }, { ...item, last: 1234 }], paychecks: [{ ...item, amount: '500' }] },
    'USD',
    now,
  )
  assert.deepEqual(
    events.map((e) => e.change),
    [-40, 500, -40, 500, -40, 500],
  )
})
test('scenario separates the purchase from ongoing income and savings', () => {
  const p = scenario({
    cash: 6000,
    income: 3000,
    spending: 2500,
    investments: 5000,
    target: 17000,
    purchase: 1000,
    raise: 200,
    cut: 300,
  })
  assert.equal(p.months, 12)
  assert.equal(p.baseline, 12000)
  assert.equal(p.projected, 17000)
  assert.equal(p.runway, 5000 / 2200)
  assert.equal(
    scenario({ cash: 0, income: 0, spending: 200, investments: 0, target: 500, purchase: 0, raise: 0, cut: 0 }).months,
    null,
  )
})
test('cash includes only tracked liquid accounts with overrides', () => {
  const base = { currency: 'USD', account_type: 'cash', included: true, balance: '12' }
  assert.equal(
    cashBalance(
      [
        base,
        { ...base, included: false },
        { ...base, account_type: 'investment' },
        { ...base, currency: 'EUR' },
        { ...base, balance_override: '42' },
      ],
      'USD',
    ),
    54,
  )
})
