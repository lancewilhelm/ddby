<script setup>
import { computed, ref, watch } from 'vue'
import {
  Car,
  ChevronDown,
  CircleHelp,
  HeartPulse,
  House,
  ReceiptText,
  ShoppingBag,
  ShoppingCart,
  Utensils,
  Zap,
  Tv,
} from '@lucide/vue'
import { Card } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { money } from '../format.js'
import { monthName, series } from '../spending.js'
import SpendingComparison from './SpendingComparison.vue'

const props = defineProps({
  categories: Boolean,
  months: Array,
  imports: Array,
  error: String,
  canImport: Boolean,
  busy: String,
})
defineEmits(['history'])
const title = computed(() => (props.categories ? 'Spend by category' : 'Spending'))
const currency = ref('')
const month = ref('')
const expanded = ref(false)
const currencies = computed(() => [...new Set(props.months?.map((m) => m.currency))])
const rows = computed(() => props.months?.filter((m) => m.currency === currency.value) ?? [])
const row = computed(() => rows.value.find((m) => m.month === month.value) ?? rows.value[0])
watch(
  currencies,
  (list) => {
    if (!list.includes(currency.value)) currency.value = list.includes('USD') ? 'USD' : list[0]
  },
  { immediate: true },
)
watch(currency, () => {
  month.value = ''
})
watch(
  () => row.value?.month,
  () => {
    expanded.value = false
  },
)
const colors = [
  '#059946',
  '#39c47b',
  '#80dca9',
  '#afe9d1',
  '#8dcaff',
  '#5aafff',
  '#278eff',
  '#086bec',
  '#4655db',
  '#9058ec',
  '#cb70d5',
  '#eb86ac',
]
const icons = {
  housing: House,
  groceries: ShoppingCart,
  shopping: ShoppingBag,
  subscriptions: Tv,
  dining: Utensils,
  transport: Car,
  utilities: Zap,
  health: HeartPulse,
  'health & wellness': HeartPulse,
  uncategorized: CircleHelp,
}
const groups = computed(() =>
  Object.entries(row.value?.categories ?? {})
    .sort((a, b) => Number(b[1]) - Number(a[1]) || a[0].localeCompare(b[0]))
    .map(([name, cost], i) => ({
      name,
      cost,
      icon: Object.hasOwn(icons, name.toLowerCase()) ? icons[name.toLowerCase()] : ReceiptText,
      color: colors[i % colors.length],
    })),
)
const coverage = computed(() => row.value && series(row.value, props.imports))
</script>

<template>
  <Card class="min-w-0 gap-4 p-4 text-sm tabular-nums sm:p-6" role="region" :aria-label="title">
    <header class="flex flex-wrap items-start justify-between gap-2 border-b pb-4">
      <div class="grid gap-1">
        <h2 class="font-heading text-[19px] font-bold">{{ title }}</h2>
        <label v-if="row && categories" class="relative flex w-fit items-center">
          <select
            class="cursor-pointer appearance-none bg-card pr-5 font-medium"
            :value="row.month"
            aria-label="Category month"
            @change="month = $event.target.value"
          >
            <option v-for="m in rows" :key="m.month" :value="m.month">{{ monthName(m.month) }}</option>
          </select>
          <ChevronDown class="pointer-events-none absolute right-0 size-4" />
        </label>
      </div>
      <div v-if="row" class="flex flex-wrap items-center gap-3">
        <select
          v-if="currencies.length > 1"
          v-model="currency"
          class="rounded-md border bg-card p-1"
          :aria-label="title + ' currency'"
        >
          <option v-for="c in currencies" :key="c">{{ c }}</option>
        </select>
        <strong v-if="categories" class="font-heading text-xl">{{ money(row.spending, currency) }}</strong>
      </div>
    </header>
    <p v-if="error" role="alert">{{ error }}</p>
    <p v-else-if="!months" class="text-muted-foreground">Loading spending…</p>
    <p v-else-if="!row" class="text-muted-foreground">
      No posted activity yet. Sync accounts to import transactions.
    </p>
    <template v-else-if="categories">
      <template v-if="groups.length">
        <div class="mt-1 flex h-9 overflow-hidden rounded-lg sm:h-10" aria-hidden="true">
          <div
            v-for="g in groups"
            :key="g.name"
            :title="g.name + ' · ' + money(g.cost, currency)"
            class="border-r border-card last:border-0"
            :style="{ flex: (Number(g.cost) / Number(row.spending)) * 100 + ' 1 0%', backgroundColor: g.color }"
          />
        </div>
        <div class="divide-y">
          <RouterLink
            v-for="g in expanded ? groups : groups.slice(0, 4)"
            :key="g.name"
            :to="{
              name: 'transactions',
              query: { category: g.name, month: row.month, currency, direction: 'spending' },
            }"
            class="flex items-center gap-3 py-3 hover:bg-muted focus-visible:outline-ring sm:py-4"
          >
            <span class="relative grid size-9 shrink-0 place-items-center rounded-full border bg-muted">
              <component :is="g.icon" class="size-[18px]" />
              <span
                class="absolute right-0 bottom-0 size-2.5 rounded-full ring-2 ring-card"
                :style="{ backgroundColor: g.color }"
              />
            </span>
            <span class="min-w-0 flex-1 [overflow-wrap:anywhere]">{{ g.name }}</span>
            <span class="font-medium">{{ money(g.cost, currency) }}</span>
          </RouterLink>
        </div>
        <Button
          v-if="groups.length > 4"
          variant="outline"
          class="w-full rounded-full shadow-none"
          :aria-expanded="expanded"
          @click="expanded = !expanded"
        >
          {{ expanded ? 'Show less' : 'Show more' }}
        </Button>
      </template>
      <p v-else>No posted spending this month.</p>
      <p class="text-xs text-muted-foreground">
        Posted spending across all accounts, excluding transfers.
        <span v-if="coverage.partial">Partial month · days {{ coverage.first }}–{{ coverage.last }}.</span>
      </p>
    </template>
    <SpendingComparison
      v-else
      :can-import="canImport"
      :busy="busy"
      @history="$emit('history')"
      :row="row"
      :rows="rows"
      :imports="imports"
      @select="month = $event"
    />
  </Card>
</template>
