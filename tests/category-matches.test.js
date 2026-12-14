import test from 'node:test'
import assert from 'node:assert/strict'
import { categoryMatches } from '../src/category-matches.js'

const names = [
  'Gifts & Donations',
  'Groceries',
  'Dining & Drinks',
  'Education',
  'Health & Wellness',
  'Café',
  'Pet Care',
  'Pets',
]
test('matches misspellings, incomplete words, abbreviations and accents', () => {
  for (const [input, category] of [
    ['grocereis', 'Groceries'],
    ['grocies', 'Groceries'],
    ['dinnig', 'Dining & Drinks'],
    ['drin', 'Dining & Drinks'],
    ['educaton', 'Education'],
    ['hlth', 'Health & Wellness'],
    ['hw', 'Health & Wellness'],
    ['weln', 'Health & Wellness'],
    ['CAFE', 'Café'],
  ])
    assert.equal(categoryMatches(names, input)[0], category, input)
})
test('prioritizes exact matches and preserves all options for browsing', () => {
  assert.deepEqual(categoryMatches(names, ''), names)
  assert.equal(categoryMatches(names, 'Pets')[0], 'Pets')
  assert.deepEqual(categoryMatches(names, 'new custom budget'), [])
})
