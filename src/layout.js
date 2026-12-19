// Keep a saved order when new sections are added. Each missing section goes
// right after the section that precedes it by default, not at the end.
export function restoreOrder(saved, labels) {
  const keys = Object.keys(labels)
  const order = [...new Set(Array.isArray(saved) ? saved.filter((key) => keys.includes(key)) : [])]
  keys.forEach((key, i) => {
    if (!order.includes(key)) order.splice(i ? order.indexOf(keys[i - 1]) + 1 : 0, 0, key)
  })
  return order
}
