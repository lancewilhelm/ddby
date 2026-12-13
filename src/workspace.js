// This random identifier authorizes only this browser's DDBY plan record.
// OpenAI access and refresh tokens never leave the server.
export function planBrowser(create = false) {
  if (location.hostname !== '127.0.0.1' || location.protocol !== 'http:') return ''
  try {
    let id = localStorage.getItem('ddby-plan-browser')
    if (!id && create) {
      id = Array.from(crypto.getRandomValues(new Uint8Array(32)), b => b.toString(16).padStart(2, '0')).join('')
      localStorage.setItem('ddby-plan-browser', id)
    }
    return id || ''
  } catch { return '' }
}

export async function read(path, body, method = 'POST', signal) {
  const headers = {}
  if (path === 'review' || path === 'assistant' || path.startsWith('settings')) {
    const id = planBrowser()
    if (id) headers['X-DDBY-Browser'] = id
  }
  if (body !== undefined) headers['Content-Type'] = 'application/json'
  const response = await fetch('/api/' + path, {
    signal, headers, redirect: 'error',
    ...(body === undefined ? {} : { method, body: JSON.stringify(body) }),
  })
  const data = await response.json()
  if (!response.ok) throw new Error(data.error || 'Request failed.')
  return data
}
