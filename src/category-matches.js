const normalize = (text) =>
  text
    .normalize('NFKD')
    .replace(/\p{M}/gu, '')
    .toLowerCase()
    .replace(/[^\p{L}\p{N}]+/gu, ' ')
    .trim()

// Adjacent swapped letters count as one typo. Compare against prefixes so a
// suggestion can appear before the user finishes typing the word.
function prefixDistance(query, text, tolerance) {
  const width = Math.min(text.length, query.length + tolerance)
  let previous = Array.from({ length: width + 1 }, (_, i) => i)
  let earlier
  for (let i = 1; i <= query.length; i++) {
    const row = [i]
    for (let j = 1; j <= width; j++) {
      row[j] = Math.min(previous[j] + 1, row[j - 1] + 1, previous[j - 1] + Number(query[i - 1] !== text[j - 1]))
      if (i > 1 && j > 1 && query[i - 2] === text[j - 1] && query[i - 1] === text[j - 2]) {
        row[j] = Math.min(row[j], earlier[j - 2] + 1)
      }
    }
    earlier = previous
    previous = row
  }
  return Math.min(...previous.slice(query.length - tolerance))
}

function rank(name, query) {
  const text = normalize(name)
  const words = text.split(' ')
  const compact = words.join('')
  if (compact === query) return 0
  if (compact.startsWith(query)) return 1
  if (words.some((word) => word.startsWith(query))) return 2
  if (compact.includes(query)) return 3
  if (
    query.length > 1 &&
    words
      .map((word) => word[0])
      .join('')
      .startsWith(query)
  )
    return 4
  if (query.length < 3) return Infinity
  const tolerance = query.length >= 6 ? 2 : 1
  const distance = Math.min(...[compact, ...words].map((word) => prefixDistance(query, word, tolerance)))
  if (distance <= tolerance) return 4 + distance
  let matched = 0
  for (const letter of compact) if (query[matched] === letter) matched++
  return matched === query.length ? 7 : Infinity
}

export function categoryMatches(names, input) {
  const query = normalize(input).replaceAll(' ', '')
  if (!query) return names
  return names
    .map((name) => ({ name, score: rank(name, query) }))
    .filter((item) => Number.isFinite(item.score))
    .sort((a, b) => a.score - b.score)
    .map((item) => item.name)
}
