// Icon names are Lucide icon names. Standard categories get a fixed icon, and
// a custom category borrows one from keywords in its name.
const standard = {
  financial: 'banknote',
  entertainment: 'clapperboard',
  'dining & drinks': 'utensils',
  groceries: 'shopping-cart',
  shopping: 'shopping-bag',
  'gifts & donations': 'gift',
  pets: 'paw-print',
  transportation: 'car',
  'family & kids': 'baby',
  services: 'wrench',
  education: 'graduation-cap',
  housing: 'house',
  income: 'hand-coins',
  transfer: 'arrow-left-right',
  transfers: 'arrow-left-right',
  'health & wellness': 'heart-pulse',
  other: 'tag',
  'bills & utilities': 'receipt',
  travel: 'plane',
}
const keywords = [
  [/coffee|cafe|café/, 'coffee'],
  [/\bgas\b|fuel|petrol/, 'fuel'],
  [/subscri|stream/, 'repeat'],
  [/grocer|supermarket/, 'shopping-cart'],
  [/restaurant|dining|\bfood|\bbars?\b|drink/, 'utensils'],
  [/\brent|mortgage|\bhome|\bhous/, 'house'],
  [/\bcars?\b|\bauto|parking|\bride|taxi|transit/, 'car'],
  [/flight|hotel|travel|vacation|trip/, 'plane'],
  [/bill|utilit|electric|water|internet|phone/, 'receipt'],
  [/health|medical|doctor|pharmacy|dental|gym|fitness/, 'heart-pulse'],
  [/\bpets?\b|\bdogs?\b|\bcats?\b|\bvet/, 'paw-print'],
  [/kid|child|baby|family/, 'baby'],
  [/school|tuition|book|course|education/, 'graduation-cap'],
  [/gift|donat|charity/, 'gift'],
  [/salary|payroll|paycheck|income|wage/, 'hand-coins'],
  [/movie|music|game|concert|entertain/, 'clapperboard'],
  [/shop|cloth|amazon/, 'shopping-bag'],
  [/\bfees?\b|interest|\bbank|\btax|\bloan|invest/, 'banknote'],
]

export const uncategorized = (category) => !category?.trim() || category.trim().toLowerCase() === 'uncategorized'

export function categoryIcon(category) {
  if (uncategorized(category)) return 'circle-dashed'
  const name = category.trim().toLowerCase()
  return standard[name] || keywords.find(([pattern]) => pattern.test(name))?.[1] || 'tag'
}

// The colour shows the type of money rather than the category itself.
export function categoryTone(category) {
  if (uncategorized(category)) return 'none'
  const name = category.trim().toLowerCase()
  if (name === 'income') return 'income'
  if (name === 'transfer' || name === 'transfers') return 'transfer'
  return 'spending'
}
