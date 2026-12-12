import { test } from 'node:test'
import assert from 'node:assert/strict'
import { effectScope, ref, nextTick } from 'vue'
import { watchTransactions } from '../src/transactions.js'

function setup(t) {
  const scope = effectScope(),
    search = ref(''),
    offset = ref(50),
    overview = ref({}),
    calls = []
  t.after(() => scope.stop())
  scope.run(() => watchTransactions([search], offset, overview, (signal) => calls.push({ offset: offset.value, signal })))
  return { scope, search, offset, overview, calls }
}
test('filtering from page two issues one debounced request on page one', (t) => {
  t.mock.timers.enable({ apis: ['setTimeout'] })
  const { search, offset, calls } = setup(t)
  search.value = 'a'
  search.value = 'ab'
  assert.equal(offset.value, 0)
  assert.equal(calls[0].signal.aborted, true)
  t.mock.timers.tick(200)
  assert.deepEqual(
    calls.map((c) => c.offset),
    [50, 0],
  )
})
test('sync refreshes the current page and disposal cancels stale requests', async (t) => {
  const { scope, overview, calls } = setup(t)
  overview.value = { revision: 2 }
  await nextTick()
  assert.deepEqual(
    calls.map((c) => c.offset),
    [50, 50],
  )
  assert.equal(calls[0].signal.aborted, true)
  scope.stop()
  assert.equal(calls[1].signal.aborted, true)
})
