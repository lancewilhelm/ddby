import test from 'node:test'
import assert from 'node:assert/strict'
import { dailySnapshots, chartData } from '../src/net-worth-chart.js'

const at = (day, hour = 12) => new Date(2026, 0, day, hour).getTime()
const snapshot = (id, day, amount, hour = 12) => ({ id, captured_at: at(day, hour), totals: amount === null ? [] : [{ currency: 'USD', net_worth: amount }] })

test('chart keeps the last snapshot per day and uses dates for horizontal spacing', () => {
  const data = [snapshot(1, 1, '10', 8), snapshot(2, 1, '20', 18), snapshot(3, 2, '30'), snapshot(4, 4, '50')]
  assert.deepEqual(dailySnapshots(data).map(s => s.id), [2, 3, 4])
  const chart = chartData(data, 'USD')
  assert.deepEqual(chart.points.map(p => p.value), [20, 30, 50])
  assert.ok(chart.points[1].x < (chart.points[0].x + chart.points[2].x) / 2)
  assert.ok(chart.points[0].y > chart.points[2].y)
})

test('missing currency breaks the line; a single point does not fabricate history', () => {
  const chart = chartData([snapshot(1, 1, '5'), snapshot(2, 2, null), snapshot(3, 3, '-3')], 'USD')
  assert.deepEqual(chart.segments.map(segment => segment.length), [1, 1])
  assert.equal(chart.points.length, 2)
  const single = chartData([snapshot(1, 1, '5')], 'USD')
  assert.equal(single.points[0].x, 500)
  assert.equal(single.segments[0].length, 1)
  assert.ok(single.ticks[0] > single.ticks[2])
  assert.equal(chartData([snapshot(1, 1, null)], 'USD').points.length, 0)
})
