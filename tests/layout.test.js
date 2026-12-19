import test from 'node:test'
import assert from 'node:assert/strict'
import { restoreOrder } from '../src/layout.js'

const labels = { totals: '', spending: '', monthly: '', accounts: '' }
test('a section added later follows its default neighbor in a saved order', () => {
  assert.deepEqual(restoreOrder(['accounts', 'spending', 'totals'], labels), [
    'accounts',
    'spending',
    'monthly',
    'totals',
  ])
})
test('saved orders keep their positions and drop unknown or repeated sections', () => {
  const saved = ['monthly', 'accounts', 'gone', 'totals', 'spending', 'totals', 7]
  assert.deepEqual(restoreOrder(saved, labels), ['monthly', 'accounts', 'totals', 'spending'])
})
test('missing or damaged orders use the default', () => {
  for (const saved of [undefined, null, 'totals', []]) assert.deepEqual(restoreOrder(saved, labels), Object.keys(labels))
})
