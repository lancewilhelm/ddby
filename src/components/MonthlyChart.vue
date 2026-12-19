<script setup>
import { computed, ref, watch } from 'vue'
import { Card } from '@/components/ui/card'
import { amount, compactMoney, money } from '../format.js'
import { axisTop, monthName, pastYear } from '../spending.js'

const props = defineProps({ months: Array, imports: Array, error: String })
const currency = ref('')
const currencies = computed(() => [...new Set(props.months?.map((m) => m.currency))])
watch(
  currencies,
  (list) => {
    if (!list.includes(currency.value)) currency.value = list.includes('USD') ? 'USD' : list[0]
  },
  { immediate: true },
)
const year = computed(() =>
  pastYear(props.months?.filter((m) => m.currency === currency.value) ?? [], props.imports),
)
const active = computed(() => year.value.filter((m) => m.row))
const scale = computed(() =>
  axisTop(Math.max(0, ...active.value.flatMap((m) => [Number(m.row.income), Number(m.row.spending)]))),
)
const flows = [
  { key: 'income', label: 'Income', color: 'bg-chart-income' },
  { key: 'spending', label: 'Spending', color: 'bg-chart-spending' },
]
// Pointing previews a month. Selecting one keeps it, so its link stays reachable.
const hovered = ref(null)
const chosen = ref(null)
watch(currency, () => {
  chosen.value = null
})
const index = computed(() => {
  const i = year.value.findIndex((m) => m.month === (hovered.value ?? chosen.value))
  return i < 0 ? year.value.length - 1 : i
})
const selected = computed(() => year.value[index.value])
const status = computed(() => {
  const { row, current, coverage } = selected.value
  if (!row) return 'No posted activity'
  if (coverage.partial) return `Partial month · days ${coverage.first}–${coverage.last}`
  return current ? 'Month in progress' : ''
})
const valueText = computed(() => {
  const { month, row } = selected.value
  const values = row && flows.map((f) => f.label + ' ' + money(row[f.key], currency.value))
  return [monthName(month), ...(values ?? []), status.value].filter(Boolean).join(', ')
})
const short = (month) =>
  new Date(month + '-01T00:00Z').toLocaleDateString('en-US', { month: 'short', timeZone: 'UTC' })
const height = (value) => (Number(value) / scale.value) * 100 + '%'
function monthAt(event) {
  const rect = event.currentTarget.getBoundingClientRect()
  const i = Math.floor(((event.clientX - rect.left) / rect.width) * year.value.length)
  return year.value[Math.min(year.value.length - 1, Math.max(0, i))].month
}
function point(event) {
  if (event.pointerType === 'mouse') hovered.value = monthAt(event)
  else chosen.value = monthAt(event)
}
function choose(i) {
  hovered.value = null
  chosen.value = year.value[Math.min(year.value.length - 1, Math.max(0, i))].month
}
</script>

<template>
  <Card
    class="min-w-0 gap-4 p-4 text-sm tabular-nums sm:p-6"
    role="region"
    aria-label="Monthly activity"
  >
    <header class="flex flex-wrap items-start justify-between gap-2 border-b pb-4">
      <div class="grid gap-1">
        <h2 class="font-heading text-[19px] font-bold">Monthly activity</h2>
        <p class="text-xs text-muted-foreground">Income and spending over the past 12 months</p>
      </div>
      <select
        v-if="currencies.length > 1"
        v-model="currency"
        class="rounded-md border bg-card p-1"
        aria-label="Monthly activity currency"
      >
        <option v-for="c in currencies" :key="c">{{ c }}</option>
      </select>
    </header>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-else-if="!months" class="text-muted-foreground">Loading monthly activity…</p>
    <p v-else-if="!active.length" class="text-muted-foreground">No posted activity in the past 12 months.</p>
    <template v-else>
      <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-3">
        <div class="grid gap-1">
          <strong>{{ monthName(selected.month) }}</strong>
          <span class="min-h-4 text-xs text-muted-foreground">{{ status }}</span>
        </div>
        <dl class="flex flex-wrap gap-x-6 gap-y-2">
          <div v-for="f in flows" :key="f.key" class="grid gap-1">
            <dt class="flex items-center gap-1.5 text-xs text-muted-foreground">
              <span class="size-2.5 rounded-[3px]" :class="f.color" />{{ f.label }}
            </dt>
            <dd class="font-semibold">{{ selected.row ? money(selected.row[f.key], currency) : '—' }}</dd>
          </div>
          <div class="grid gap-1">
            <dt class="text-xs text-muted-foreground">Net</dt>
            <dd class="font-semibold">{{ selected.row ? amount(selected.row.savings, currency) : '—' }}</dd>
          </div>
        </dl>
      </div>
      <div class="flex gap-2">
        <div
          class="min-w-0 flex-1 cursor-pointer touch-pan-y rounded-sm focus-visible:outline-ring"
          tabindex="0"
          role="slider"
          aria-label="Income and spending by month"
          aria-valuemin="1"
          :aria-valuemax="year.length"
          :aria-valuenow="index + 1"
          :aria-valuetext="valueText"
          @pointermove="point"
          @pointerleave="hovered = null"
          @click="chosen = monthAt($event)"
          @keydown.left.prevent="choose(index - 1)"
          @keydown.right.prevent="choose(index + 1)"
          @keydown.home.prevent="choose(0)"
          @keydown.end.prevent="choose(year.length - 1)"
        >
          <div class="relative flex h-48 sm:h-60">
            <div
              v-for="i in 5"
              :key="i"
              class="absolute inset-x-0 h-px bg-border"
              :style="{ top: (i - 1) * 25 + '%' }"
            />
            <div
              v-for="(m, i) in year"
              :key="m.month"
              class="relative flex min-w-0 flex-1 items-end justify-center gap-0.5 rounded-t-sm"
              :class="{ 'bg-foreground/6': i === index }"
            >
              <template v-if="m.row">
                <div
                  v-for="f in flows"
                  :key="f.key"
                  class="w-[36%] max-w-5 rounded-t-[4px]"
                  :class="[f.color, { 'opacity-50': m.current || m.coverage.partial }]"
                  :style="{ height: height(m.row[f.key]) }"
                />
              </template>
            </div>
          </div>
          <div class="mt-2 flex text-center text-[10px] leading-tight text-muted-foreground sm:text-[11px]">
            <span
              v-for="(m, i) in year"
              :key="m.month"
              class="min-w-0 flex-1"
              :class="{ 'font-bold text-foreground': i === index }"
              >{{ short(m.month)[0]
              }}<span class="hidden min-[360px]:inline">{{ short(m.month).slice(1) }}</span
              ><span v-if="!i || m.month.endsWith('-01')" class="block">{{ m.month.slice(0, 4) }}</span></span
            >
          </div>
        </div>
        <div class="flex h-48 flex-col justify-between text-[11px] text-muted-foreground sm:h-60" aria-hidden="true">
          <span v-for="i in 5" :key="i" class="leading-none">{{ compactMoney((scale * (5 - i)) / 4, currency) }}</span>
        </div>
      </div>
      <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-2 text-xs text-muted-foreground">
        <p class="min-w-48 flex-1">
          Posted activity across all accounts, excluding transfers. Faded columns are months in progress or partly
          imported.
        </p>
        <RouterLink
          v-if="selected.row"
          :to="{ name: 'transactions', query: { month: selected.month, currency } }"
          class="font-semibold text-violet-ink underline"
          >View {{ monthName(selected.month) }} transactions</RouterLink
        >
      </div>
    </template>
  </Card>
</template>
