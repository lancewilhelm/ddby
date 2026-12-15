import { test } from 'node:test'
import assert from 'node:assert/strict'
import { categoryIcon, categoryTone } from '../src/categories.js'

test('standard categories get fixed icons regardless of case', () => {
  assert.equal(categoryIcon('Groceries'), 'shopping-cart')
  assert.equal(categoryIcon('dining & drinks'), 'utensils')
  assert.equal(categoryIcon('Transfer'), 'arrow-left-right')
})
test('custom categories borrow icons from keywords and fall back to a tag', () => {
  assert.equal(categoryIcon('Coffee shops'), 'coffee')
  assert.equal(categoryIcon('Gas'), 'fuel')
  assert.equal(categoryIcon('Gasket supplies'), 'tag')
  assert.equal(categoryIcon('Kayak club'), 'tag')
})
test('missing categories read as uncategorized', () => {
  for (const value of ['', '  ', 'Uncategorized', undefined]) {
    assert.equal(categoryIcon(value), 'circle-dashed')
    assert.equal(categoryTone(value), 'none')
  }
})
test('tone follows the type of money', () => {
  assert.equal(categoryTone('Income'), 'income')
  assert.equal(categoryTone('Transfers'), 'transfer')
  assert.equal(categoryTone('Groceries'), 'spending')
})
test('keywords match whole words where a substring would mislead', () => {
  assert.equal(categoryIcon('Parenting'), 'tag')
  assert.equal(categoryIcon('Carpet cleaning'), 'tag')
  assert.equal(categoryIcon('Taxi'), 'car')
  assert.equal(categoryIcon('Bank fees'), 'banknote')
})
