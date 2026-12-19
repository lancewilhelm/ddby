import { test } from 'node:test'
import assert from 'node:assert/strict'
import { costNote, groupSubscriptions, nextCharge, reasonText, renewalText } from '../src/subscriptions.js'

const at = (y, m, d) => Date.UTC(y, m - 1, d) / 1000
const base = { merchant: 'Netflix', currency: 'USD', yearly: '240', cadence: 'Monthly', status: 'confirmed', active: true, charges: 1, reason: 'service', last: at(2026, 12, 1), next: at(2027, 1, 1) }

test('groups one currency by status, with stopped subscriptions last', () => {
  const groups = groupSubscriptions(
    {
      subscriptions: [
        { ...base, merchant: 'Cheap', yearly: '60' },
        { ...base, merchant: 'Stopped', yearly: '900', active: false },
        { ...base, merchant: 'Costly', yearly: '1200' },
        { ...base, merchant: 'Euro', currency: 'EUR' },
        { ...base, merchant: 'Maybe', status: 'possible' },
      ],
    },
    'USD',
  )
  assert.deepEqual(groups.confirmed.map((s) => s.merchant), ['Costly', 'Cheap', 'Stopped'])
  assert.deepEqual(groups.possible.map((s) => s.merchant), ['Maybe'])
  assert.deepEqual(groups.dismissed, [])
})

test('row text explains the renewal, the evidence and the monthly cost', () => {
  assert.equal(renewalText(base), 'Last paid Dec 1 · next about Jan 1, 2027')
  assert.equal(renewalText({ ...base, active: false }), 'Last paid Dec 1 · no charge since')
  assert.equal(reasonText(base), 'Often a subscription · one charge so far')
  assert.equal(reasonText({ ...base, reason: 'regular', charges: 4 }), '4 charges at regular intervals')
  assert.equal(costNote(base), '')
  assert.equal(costNote({ ...base, cadence: 'Yearly', yearly: '120' }), '$10.00 a month')
})

test('the next charge skips stopped and overdue subscriptions', () => {
  const now = at(2026, 12, 19)
  const list = [
    { ...base, merchant: 'Overdue', next: at(2026, 12, 12) },
    { ...base, merchant: 'Stopped', next: at(2026, 12, 20), active: false },
    { ...base, merchant: 'Later' },
    { ...base, merchant: 'Soon', next: at(2026, 12, 22) },
  ]
  assert.equal(nextCharge(list, now).merchant, 'Soon')
  assert.equal(nextCharge([], now), undefined)
})
