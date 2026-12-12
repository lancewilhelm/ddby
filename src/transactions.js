import { watch, onScopeDispose } from 'vue'

export function watchTransactions(filters, offset, overview, load) {
  let resetting = false
  let timer
  let controller
  function refresh(delay = 0) {
    clearTimeout(timer)
    controller?.abort()
    controller = new AbortController()
    const signal = controller.signal
    if (delay) timer = setTimeout(() => load(signal), delay)
    else load(signal)
  }
  watch(
    filters,
    () => {
      resetting = true
      offset.value = 0
      resetting = false
      refresh(200)
    },
    { flush: 'sync' },
  )
  watch(
    offset,
    () => {
      if (!resetting) refresh()
    },
    { flush: 'sync' },
  )
  watch(overview, () => refresh())
  onScopeDispose(() => {
    clearTimeout(timer)
    controller?.abort()
  })
  refresh()
  return refresh
}
