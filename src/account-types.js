export const accountTypes = [
  { value: 'unclassified', label: 'Needs review' },
  { value: 'checking', label: 'Checking' },
  { value: 'savings', label: 'Savings' },
  { value: 'cash', label: 'Cash' },
  { value: 'investment', label: 'Investment' },
  { value: 'credit_card', label: 'Credit card' },
  { value: 'loan', label: 'Loan' },
  { value: 'other_asset', label: 'Other asset' },
  { value: 'other_liability', label: 'Other liability' },
]
export const accountTypeLabel = value => accountTypes.find(type => type.value === value)?.label || 'Needs review'
export const isLiability = type => ['credit_card', 'loan', 'other_liability'].includes(type)
