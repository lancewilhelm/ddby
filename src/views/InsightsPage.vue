<script setup>
import { computed, ref, watch } from 'vue'
import { Card } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
import BriefingsPanel from '../components/BriefingsPanel.vue'
import { date, money, amount } from '../format.js'

const props = defineProps({ overview: Object })
const report = ref({ months: [], recurring: [] })
const snapshots = ref([])
const currency = ref('')
const from = ref(null),
  to = ref(null)
const loading = ref(true),
  error = ref(''),
  compareError = ref('')
const changes = ref([])
const currencies = computed(() => [...new Set(report.value.months.map((m) => m.currency))])
const months = computed(() => report.value.months.filter((m) => m.currency === currency.value))
const peak = computed(() => Math.max(1, ...months.value.flatMap((m) => [Number(m.income), Number(m.spending)])))
const stamp = (s) => new Date(s.captured_at).toLocaleString() + ' · ' + s.reason.replaceAll('_', ' ') + ' #' + s.id
async function read(path, signal) {
  const response = await fetch('/api/' + path, { signal })
  if (!response.ok) throw new Error('Could not load this report. Try refreshing.')
  return response.json()
}
watch(
  () => props.overview,
  async (_, __, cleanup) => {
    const controller = new AbortController()
    cleanup(() => controller.abort())
    const { signal } = controller
    try {
      const [flow, history] = await Promise.all([read('insights', signal), read('net-worth-history', signal)])
      if (signal.aborted) return
      report.value = flow
      if (!currencies.value.includes(currency.value)) currency.value = currencies.value[0]
      snapshots.value = history.snapshots.reverse()
      from.value = snapshots.value[1]?.id
      to.value = snapshots.value[0]?.id
      error.value = ''
    } catch (e) {
      if (!signal.aborted) error.value = e.message
    } finally {
      if (!signal.aborted) loading.value = false
    }
  },
  { immediate: true },
)
watch([from, to], async ([a, b], _, cleanup) => {
  changes.value = []
  compareError.value = ''
  if (!a || !b || a === b) return
  const controller = new AbortController()
  cleanup(() => controller.abort())
  try {
    const result = await read(`changes?from=${a}&to=${b}`, controller.signal)
    if (!controller.signal.aborted) changes.value = result
  } catch (e) {
    if (!controller.signal.aborted) compareError.value = e.message
  }
})
</script>
<template>
  <section class="grid min-w-0 gap-5 text-sm">
    <div>
      <div class="kicker">The big picture</div>
      <h1 class="mt-1 text-[28px] font-bold tracking-tight">Insights</h1>
    </div>
    <BriefingsPanel :overview="overview" />
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-else-if="loading">Loading reports…</p>
    <template v-else>
      <Card class="min-w-0 gap-4 p-5">
        <header class="flex items-center justify-between gap-3">
          <h2>Monthly cash flow</h2>
          <select v-if="currencies.length > 1" v-model="currency" aria-label="Currency">
            <option v-for="c in currencies" :key="c">{{ c }}</option>
          </select>
        </header>
        <p class="text-muted-foreground">
          Posted activity across all accounts by UTC month. Mark internal payments as Transfers to omit them. Missing months
          and partial imports can affect totals.
        </p>
        <p v-if="!months.length">No posted activity to show yet.</p>
        <template v-else>
          <div class="grid grid-cols-3 gap-2 sm:grid-cols-4 text-xs font-bold">
            <span class="hidden sm:block">Month</span><span>Income</span><span>Spending</span><span>Savings</span>
          </div>
          <details v-for="m in months" :key="m.month" class="border-t pt-3">
            <summary class="cursor-pointer">
              <span class="inline-grid w-full grid-cols-3 gap-2 font-mono text-xs sm:grid-cols-4 lg:text-sm">
                <strong class="col-span-full sm:col-span-1">{{ m.month }} ▾</strong>
                <span class="break-all"
                  >{{ money(m.income, currency)
                  }}<i class="mt-2 block h-2 rounded bg-violet" :style="{ width: (100 * m.income) / peak + '%' }"
                /></span>
                <span class="break-all"
                  >{{ money(m.spending, currency)
                  }}<i class="mt-2 block h-2 rounded bg-pink" :style="{ width: (100 * m.spending) / peak + '%' }"
                /></span>
                <strong class="break-all" :class="Number(m.savings) >= 0 ? 'text-positive' : 'text-destructive'">{{
                  amount(m.savings, currency)
                }}</strong>
              </span>
            </summary>
            <div class="mt-3 grid gap-2 rounded-lg bg-muted p-3">
              <strong>Spending by category</strong>
              <p v-if="!Object.keys(m.categories).length">No spending this month.</p>
              <RouterLink
                v-for="(cost, name) in m.categories"
                :key="name"
                class="flex justify-between gap-2 underline"
                :to="{ name: 'transactions', query: { currency, month: m.month, category: name, direction: 'spending' } }"
                ><span class="break-all">{{ name }}</span
                >{{ money(cost, currency) }}</RouterLink
              >
            </div>
          </details>
        </template>
      </Card>
      <Card class="min-w-0 gap-3 p-5">
        <h2>Possible subscriptions & recurring expenses</h2>
        <p class="text-muted-foreground">
          Three charges at regular intervals share a merchant and account, with at least two consecutive equal amounts. Check the last date for
          payments that may have stopped.
        </p>
        <p v-if="!report.recurring.length">No repeating charges found yet.</p>
        <div
          v-for="(r, i) in report.recurring"
          :key="i"
          class="flex flex-wrap items-center justify-between gap-2 border-t pt-3"
        >
          <div class="min-w-0">
            <strong class="break-words">{{ r.merchant }}</strong>
            <p class="text-xs text-muted-foreground">{{ r.account }} · Last paid {{ date(r.last) }}</p>
          </div>
          <Badge variant="violet">{{ r.cadence }}</Badge><strong>{{ money(r.amount, r.currency) }} {{ r.currency }}</strong>
        </div>
      </Card>
      <Card class="min-w-0 gap-3 p-5">
        <header class="flex flex-wrap justify-between gap-2">
          <h2>What changed in net worth?</h2>
          <a class="font-semibold underline" href="/api/net-worth.csv">Export history CSV</a>
        </header>
        <p v-if="snapshots.length < 2">Record two snapshots to compare account contributions.</p>
        <template v-else>
          <p class="text-muted-foreground">
            An account contributes zero when missing or excluded. Changes include edits to account settings.
          </p>
          <div class="grid gap-3 lg:grid-cols-2">
            <label
              >From<select v-model="from">
                <option v-for="s in snapshots" :key="s.id" :value="s.id">{{ stamp(s) }}</option>
              </select></label
            >
            <label
              >To<select v-model="to">
                <option v-for="s in snapshots" :key="s.id" :value="s.id">{{ stamp(s) }}</option>
              </select></label
            >
          </div>
          <p v-if="compareError">{{ compareError }}</p>
          <p v-else-if="from === to">Choose different snapshots.</p>
          <p v-else-if="!changes.length">No tracked contributions.</p>
          <div v-for="(c, i) in changes" :key="i" class="flex flex-wrap items-center justify-between gap-2 border-t pt-3">
            <div>
              <strong>{{ c.name }} · {{ c.currency }}</strong>
              <p class="text-xs text-muted-foreground">
                {{ money(c.before, c.currency) }} → {{ money(c.after, c.currency) }}
              </p>
            </div>
            <strong class="font-mono">{{ amount(c.delta, c.currency) }}</strong>
          </div>
        </template>
      </Card>
    </template>
  </section>
</template>
<style scoped>
@reference "../style.css";
h2 {
  @apply text-lg font-bold tracking-tight;
}
label {
  @apply grid min-w-0 gap-1 text-xs font-semibold;
}
select {
  @apply w-full min-w-0 rounded-md border-2 border-border bg-card p-2;
}
header select {
  @apply w-auto;
}
summary {
  list-style: none;
}
</style>
