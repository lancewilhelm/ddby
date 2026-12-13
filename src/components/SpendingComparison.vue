<script setup>
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { money } from '../format.js'
import { comparisonDay, monthName, previousMonth, series, plotSeries } from '../spending.js'

const props = defineProps({ row: Object, rows: Array, imports: Array, canImport: Boolean, busy: String })
defineEmits(['select', 'history'])
const compare = ref('')
const cursor = ref(null)
const previous = computed(() => previousMonth(props.row.month))
const other = computed(() => props.rows.find((m) => m.month === (compare.value || previous.value)))
const currentRange = computed(() => series(props.row, props.imports))
const previousRange = computed(() => other.value && series(other.value, props.imports))
const elapsed = computed(
  () => !!previousRange.value && (currentRange.value.first > 1 || previousRange.value.first > 1),
)
const main = computed(() => plotSeries(currentRange.value, elapsed.value))
const prior = computed(() => plotSeries(previousRange.value, elapsed.value))
function label(row, data) {
  const name = new Date(row.month + '-01T00:00Z').toLocaleString('en-US', { month: 'short', timeZone: 'UTC' })
  const start = data.offset + 1
  const end = data.offset + Math.min(cursor.value ?? data.last, data.last)
  return name + ' ' + start + (end > start ? '–' + end : '')
}
watch(
  () => [props.row.month, props.row.currency],
  () => {
    compare.value = ''
  },
)
watch([main, prior], () => {
  cursor.value = null
})
const days = computed(() => Math.max(main.value.length, prior.value?.length ?? 0))
const maxDay = computed(() => Math.max(main.value.last, prior.value?.last ?? 0))
const format = (value) => money(value, props.row.currency)
const shown = (data, day) => (data && day >= data.first && day <= data.last ? data.values[day] : null)
const comparison = computed(() => comparisonDay(currentRange.value, previousRange.value))
const selected = computed(() => cursor.value ?? comparison.value?.[0] ?? main.value.last)
const primaryTotal = computed(() => shown(main.value, selected.value))
const otherTotal = computed(() => shown(prior.value, cursor.value ?? comparison.value?.[1] ?? prior.value?.last))
const delta = computed(() => {
  if (!comparison.value || !primaryTotal.value || !otherTotal.value) return null
  return primaryTotal.value.minus(otherTotal.value)
})
const scale = computed(() => {
  const peak = Math.max(1, Number(props.row.spending), Number(other.value?.spending ?? 0))
  const unit = 10 ** Math.floor(Math.log10(peak / 4))
  return Math.ceil(peak / 4 / unit) * unit * 4
})
const tick = computed(
  () =>
    new Intl.NumberFormat('en-US', {
      ...(/^[a-z]{3}$/i.test(props.row.currency) ? { style: 'currency', currency: props.row.currency } : {}),
      notation: 'compact',
      maximumFractionDigits: 2,
    }),
)
const x = (day) => (day / days.value) * 100
const y = (value) => 100 - (Number(value) / scale.value) * 100
function points(data) {
  return data.values.map((v, i) => (i >= data.first - 1 ? x(i) + ',' + y(v) : '')).join(' ')
}
function inspect(event) {
  const rect = event.currentTarget.getBoundingClientRect()
  cursor.value = Math.min(
    maxDay.value,
    Math.max(1, Math.round(((event.clientX - rect.left) * days.value) / rect.width)),
  )
}
const valueText = computed(() =>
  [primaryTotal.value, otherTotal.value].map((v) => (v ? format(v) : 'No data')).join(' versus '),
)
</script>

<template>
  <div class="grid grid-cols-2 gap-3 sm:gap-6">
    <div class="flex min-w-0 flex-wrap items-start justify-between gap-1 border-l-4 border-emerald-600 pl-2.5">
      <select
        class="max-w-full cursor-pointer bg-card font-semibold"
        aria-label="Spending month"
        :value="row.month"
        @change="$emit('select', $event.target.value)"
      >
        <option v-for="m in rows" :key="m.month" :value="m.month">{{ monthName(m.month) }}</option>
      </select>
      <div class="grid gap-1 sm:text-right">
        <span v-if="elapsed" class="text-xs text-muted-foreground">{{ label(row, main) }}</span>
        <strong>{{ primaryTotal ? format(primaryTotal) : 'No data' }}</strong>
        <span v-if="delta" :class="delta.gt(0) ? 'text-destructive' : 'text-positive'">
          {{ delta.gt(0) ? '+' : '' }}{{ format(delta) }}
        </span>
      </div>
    </div>
    <div class="flex min-w-0 flex-wrap items-start justify-between gap-1 border-l-4 border-zinc-400 pl-2.5">
      <select
        v-model="compare"
        class="max-w-full cursor-pointer bg-card font-semibold"
        aria-label="Compare spending with"
      >
        <option value="">Previous month</option>
        <option
          v-for="m in rows.filter((item) => item.month !== row.month && item.month !== previous)"
          :key="m.month"
          :value="m.month"
        >
          {{ monthName(m.month) }}
        </option>
      </select>
      <div class="grid gap-1 sm:text-right">
        <span v-if="elapsed" class="text-xs text-muted-foreground">{{ label(other, prior) }}</span>
        <strong>{{ otherTotal ? format(otherTotal) : 'No data' }}</strong>
      </div>
    </div>
  </div>
  <div class="flex items-center gap-2 py-1">
    <div
      class="relative h-48 min-w-0 flex-1 cursor-crosshair touch-pan-y rounded-sm focus-visible:outline-ring sm:h-60"
      tabindex="0"
      role="slider"
      aria-label="Cumulative spending by day"
      :aria-valuemin="1"
      :aria-valuemax="maxDay"
      :aria-valuenow="selected"
      :aria-valuetext="'Day ' + selected + ', ' + valueText"
      @pointerdown="inspect"
      @pointermove="inspect"
      @pointerleave="
        (event) => {
          if (event.pointerType === 'mouse') cursor = null
        }
      "
      @keydown.left.prevent="cursor = Math.max(1, selected - 1)"
      @keydown.right.prevent="cursor = Math.min(maxDay, selected + 1)"
      @keydown.home.prevent="cursor = 1"
      @keydown.end.prevent="cursor = maxDay"
      @blur="cursor = null"
    >
      <svg
        viewBox="0 0 100 100"
        preserveAspectRatio="none"
        class="size-full overflow-visible text-emerald-600 dark:text-emerald-400"
        aria-hidden="true"
      >
        <defs>
          <linearGradient id="spending-fill" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0%" stop-color="currentColor" stop-opacity=".25" />
            <stop offset="100%" stop-color="currentColor" stop-opacity=".015" />
          </linearGradient>
        </defs>
        <line
          v-for="i in 5"
          :key="i"
          x1="0"
          x2="100"
          :y1="(i - 1) * 25"
          :y2="(i - 1) * 25"
          class="chart-gridline"
          stroke-dasharray="3 4"
        />
        <polygon
          :points="x(main.first - 1) + ',100 ' + points(main) + ' ' + x(main.last) + ',100'"
          fill="url(#spending-fill)"
        />
        <polyline
          v-if="prior"
          :points="points(prior)"
          fill="none"
          class="stroke-zinc-400 dark:stroke-zinc-500"
          vector-effect="non-scaling-stroke"
          stroke-width="2"
        />
        <polyline
          :points="points(main)"
          fill="none"
          stroke="currentColor"
          vector-effect="non-scaling-stroke"
          stroke-width="2.4"
          stroke-linejoin="round"
        />
      </svg>
      <div
        class="pointer-events-none absolute inset-y-0 w-px bg-foreground/20"
        :style="{ left: x(selected) + '%' }"
      >
        <template v-for="(s, i) in [prior, main]" :key="i">
          <span
            v-if="shown(s, selected) && (i || cursor !== null)"
            class="absolute size-2.5 -translate-x-1/2 -translate-y-1/2 rounded-full border-2 border-card"
            :class="i ? 'bg-emerald-600' : 'bg-zinc-400'"
            :style="{ top: y(s.values[selected]) + '%' }"
          />
        </template>
      </div>
    </div>
    <div class="flex h-48 flex-col justify-between text-[11px] text-muted-foreground sm:h-60">
      <span v-for="i in 5" :key="i" class="leading-none">{{ tick.format((scale * (5 - i)) / 4) }}</span>
    </div>
  </div>
  <div v-if="elapsed" class="flex flex-wrap items-center justify-between gap-3 text-xs text-muted-foreground">
    <p class="min-w-48 flex-1">
      Partial history. Both lines start on the first available day of each month.
      <template v-if="canImport">Import earlier transactions to compare the same calendar days.</template>
    </p>
    <Button v-if="canImport" variant="outline" size="sm" :disabled="!!busy" @click="$emit('history')">
      {{ busy === 'history' ? 'Importing…' : 'Import previous month' }}
    </Button>
  </div>
  <p v-else class="min-h-4 text-xs text-muted-foreground">
    <template v-if="cursor !== null">Cumulative spending through day {{ cursor }}</template>
    <template v-else-if="!prior"
      >No posted activity for {{ monthName(previous) }}. Select another month to compare.</template
    >
    <template v-else
      >Spending
      {{
        comparison[0] === main.length && comparison[1] === prior.length
          ? 'for the full months'
          : 'through day ' + comparison[0]
      }}
      compared with {{ monthName(other.month) }}.</template
    >
  </p>
</template>
