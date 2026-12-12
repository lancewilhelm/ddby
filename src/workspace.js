export async function read(path, body, method = 'POST', signal) {
  const response = await fetch('/api/' + path, {
    signal,
    ...(body === undefined ? {} : { method, headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body) }),
  })
  const data = await response.json()
  if (!response.ok) throw new Error(data.error || 'Request failed.')
  return data
}
