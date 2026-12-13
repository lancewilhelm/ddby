<script setup>
import TastytradeSetup from './TastytradeSetup.vue'
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { date, money } from '../format.js'

const props = defineProps({ overview: Object, refresh: Function })
const investments = computed(() => props.overview.accounts.filter(a =>
  a.source === 'manual' && a.account_type === 'investment' && a.currency === 'USD'))
const linked = computed(() => props.overview.accounts.filter(a => a.source === 'tastytrade'))
const options = ref(null)
const choices = ref({})
const busy = ref(false)
const showHistory = ref(false)
const error = ref('')
const selected = ref('')
const account = computed(() => linked.value.find(a => a.key === selected.value) || linked.value[0])
const points = ref([])
const cursor = ref(0)
const historyError = ref('')
const current = computed(() => points.value[cursor.value])
const line = computed(() => {
  const values = points.value.map(p => Number(p.close))
  const low = Math.min(...values)
  const span = Math.max(...values) - low
  const start = points.value[0].stamp
  const duration = points.value.at(-1).stamp - start
  return points.value.map((p, i) => ({
    x: duration ? (p.stamp - start) / duration * 600 : 300,
    y: span ? 122 - (values[i] - low) / span * 114 : 65,
  }))
})
function inspect(event) {
  const box = event.currentTarget.getBoundingClientRect()
  const x = (event.clientX - box.left) / box.width * 600
  cursor.value = line.value.reduce((best, p, i) =>
    Math.abs(p.x - x) < Math.abs(line.value[best].x - x) ? i : best, 0)
}
watch([() => showHistory.value && account.value?.key, () => props.overview.revision], async ([key], _, onCleanup) => {
  let cancelled = false
  onCleanup(() => { cancelled = true })
  points.value = []
  historyError.value = ''
  if (!key) return
  try {
    const response = await fetch('/api/tastytrade/history?key=' + encodeURIComponent(key))
    if (!response.ok) throw new Error()
    const data = await response.json()
    if (!cancelled) {
      points.value = data
      cursor.value = Math.max(0, data.length - 1)
    }
  } catch { if (!cancelled) historyError.value = 'Could not load saved history.' }
}, { immediate: true })

async function run(action, body) {
  error.value = ''
  busy.value = true
  try {
    const response = await fetch('/api/tastytrade/' + action, {
      method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(body),
    })
    const data = await response.json()
    if (!response.ok) throw new Error(data.error)
    if (action === 'preview') options.value = data
    else {
      options.value = null
      if (body?.key) selected.value = body.key
      if (data.warnings?.length) error.value = data.warnings.join(' ')
      await props.refresh()
    }
    choices.value = {}
  } catch (e) { error.value = e.message }
  finally { busy.value = false }
}
watch(() => props.overview.tastytrade, configured => {
  // Existing connections may predate account discovery.
  if (configured && !linked.value.length) run('sync')
}, { immediate: true })

function unlink() {
  if (confirm('Stop syncing this account and use the last Net Liq as its manual balance? This clears any manual override and sign reversal.')) {
    run('unlink', { key: account.value.key })
  }
}
</script>

<template>
  <p v-if="overview.tastytradeConfigError" role="alert" class="text-sm text-destructive">
    Could not read tastytrade credentials. Check the server configuration and access file.
  </p>
  <TastytradeSetup v-else-if="overview.tastytrade === false" :refresh="refresh" />
  <Card v-if="overview.tastytrade || linked.length" class="gap-4 p-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <h2 class="font-bold">tastytrade</h2>
      <div class="flex flex-wrap gap-2">
        <Button v-if="linked.length" variant="outline" size="sm" :aria-expanded="showHistory" @click="showHistory = !showHistory">
          {{ showHistory ? 'Hide history' : 'Net Liq history' }}
        </Button>
        <Button v-if="overview.tastytrade && investments.length" variant="outline" size="sm" :disabled="busy" @click="run('preview')">
          Match manual accounts
        </Button>
        <Button v-if="overview.tastytrade" variant="outline" size="sm" :disabled="busy" @click="run('sync')">
          {{ busy ? 'Connecting…' : 'Sync tastytrade' }}
        </Button>
      </div>
    </div>
    <p v-if="!overview.tastytrade" class="text-sm">Sync paused. Reconnect with the same tastytrade login to resume.</p>
    <p v-else-if="!busy && !linked.length && !error" class="text-sm text-muted-foreground">No active accounts found. Sync again to check for new accounts.</p>
    <p v-else-if="linked.some(a => a.account_type === 'unclassified' && a.included)" class="text-sm text-muted-foreground">
      Choose Edit on each account marked Needs review. Only classified, included balances count toward net worth.
      <template v-if="investments.length">If you already track an account manually, match it before reviewing to avoid counting it twice.</template>
    </p>
    <p v-if="error" role="alert" class="text-sm text-destructive">{{ error }}</p>
    <template v-if="options">
      <p v-if="!options.length">No accounts available to match.</p>
      <p v-else class="text-sm">Link a matching manual investment to keep its name and settings and replace its balance with Net Liq.</p>
      <div v-for="item in options" :key="item.id" class="flex flex-wrap items-center gap-3 border-t pt-4 text-sm">
        <div class="mr-auto grid gap-1">
          <strong>{{ item.label }}</strong>
          <span v-if="item.error">{{ item.error }}</span>
          <template v-else>
            <span>Net Liq {{ money(item.net) }}</span>
            <span v-if="item.available != null">Available to withdraw {{ money(item.available) }}</span>
            <span class="text-xs text-muted-foreground">{{ new Date(item.updated).toLocaleString() }}</span>
          </template>
        </div>
        <template v-if="!item.error && investments.length">
          <select v-model="choices[item.id]" :aria-label="'Match ' + item.label" class="max-w-full rounded-lg border bg-background p-2">
            <option :value="undefined" disabled>Choose investment</option>
            <option v-for="a in investments" :key="a.key" :value="a.key">{{ a.name }} · {{ money(a.balance) }}</option>
          </select>
          <Button :disabled="busy || !choices[item.id]" size="sm" @click="run('link', { id: item.id, key: choices[item.id] })">Link account</Button>
        </template>
      </div>
      <Button variant="ghost" size="sm" class="self-start" @click="options = null">Close preview</Button>
    </template>
    <template v-if="account && showHistory">
      <div class="flex flex-wrap gap-2">
        <Button v-for="a in linked" :key="a.key" size="sm" :variant="account.key === a.key ? 'default' : 'outline'"
          :disabled="busy" :aria-pressed="account.key === a.key" @click="selected = a.key">{{ a.name }}</Button>
      </div>
      <div v-if="current" class="grid gap-2">
        <div class="flex flex-wrap items-baseline justify-between gap-2">
          <strong class="text-xl tabular-nums">{{ money(current.close) }}</strong>
          <span class="text-sm text-muted-foreground">Close · {{ date(current.stamp) }}</span>
        </div>
        <svg viewBox="0 0 600 130" preserveAspectRatio="none" aria-hidden="true"
          class="h-36 w-full touch-pan-y text-violet-ink" @pointermove="inspect" @pointerdown="inspect">
          <polyline :points="line.map(p => [p.x, p.y].join(',')).join(' ')" fill="none" stroke="currentColor" stroke-width="2" vector-effect="non-scaling-stroke" />
          <line :x1="line[cursor].x" :x2="line[cursor].x" y1="0" y2="130" stroke="currentColor" stroke-dasharray="4" />
          <circle :cx="line[cursor].x" :cy="line[cursor].y" r="4" fill="currentColor" />
        </svg>
        <input v-model.number="cursor" type="range" min="0" :max="points.length - 1" aria-label="Inspect Net Liq history"
          :aria-valuetext="date(current.stamp) + ' ' + money(current.close)" class="w-full accent-violet" />
        <div class="flex justify-between text-xs text-muted-foreground"><span>{{ date(points[0].stamp) }}</span><span>{{ date(points.at(-1).stamp) }}</span></div>
      </div>
      <p v-else class="text-sm">{{ historyError || 'No saved closes yet. Sync accounts to refresh history.' }}</p>
      <div class="flex flex-wrap items-center justify-between gap-2">
        <p class="text-xs text-muted-foreground">Broker history includes deposits and withdrawals.</p>
        <Button v-if="account.account_type !== 'unclassified'" variant="ghost" size="sm" :disabled="busy" @click="unlink">Switch to manual</Button>
      </div>
    </template>
  </Card>
</template>
