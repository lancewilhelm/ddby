import { ref } from 'vue'
import { toast } from 'vue-sonner'
import { read } from './workspace.js'

const emptyStatus = () => ({
  id: 0,
  running: false,
  audit: false,
  completed: 0,
  total: 0,
  done: false,
  stopped: false,
  error: '',
})

export const suggestState = ref(emptyStatus())
export const suggestTick = ref(0)

let timer = null
let announcedId = 0

function clearTimer() {
  if (timer) {
    clearTimeout(timer)
    timer = null
  }
}

function schedulePoll(delay = 1500) {
  clearTimer()
  timer = setTimeout(pollSuggest, delay)
}

export function syncSuggest(next, { initialDelay = 1500 } = {}) {
  const prev = suggestState.value
  const normalized = { ...emptyStatus(), ...(next || {}) }
  suggestState.value = normalized

  if (prev.running && !normalized.running) {
    clearTimer()
    suggestTick.value++
    if (normalized.id && announcedId !== normalized.id) {
      announcedId = normalized.id
      if (normalized.error) toast.error(normalized.error)
      else if (normalized.done && !normalized.stopped) toast.success('Suggestions ready for review.')
    }
    return normalized
  }

  if (normalized.running) {
    if (normalized.id === prev.id && normalized.completed > prev.completed) {
      suggestTick.value++
    }
    if (!timer) schedulePoll(initialDelay)
  } else {
    clearTimer()
  }
  return normalized
}

export async function pollSuggest() {
  timer = null
  try {
    const status = await read('review/suggest')
    syncSuggest(status)
  } catch {
    if (suggestState.value.running) schedulePoll(3000)
  }
}

export async function checkSuggestStatus() {
  const status = await read('review/suggest')
  return syncSuggest(status)
}

export async function startSuggest({ items, provider, audit }) {
  const status = await read('review/suggest', { items, provider, audit }, 'POST')
  clearTimer()
  return syncSuggest(status, { initialDelay: 350 })
}

export async function stopSuggest() {
  const status = await read('review/suggest', {}, 'DELETE')
  return syncSuggest(status)
}

export async function clearAISuggestions(audit) {
  await read(audit ? 'review/suggestions?audit=1' : 'review/suggestions', {}, 'DELETE')
  if (!suggestState.value.running && suggestState.value.audit === audit) {
    suggestState.value = emptyStatus()
  }
}
