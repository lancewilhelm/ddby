<script setup>
import { computed, onUnmounted, ref, watch } from 'vue'
import { ChevronLeft, ChevronRight } from '@lucide/vue'
import { chartData } from '../net-worth-chart.js'
import { money } from '../format.js'
import { Button } from '@/components/ui/button'
import { Card, CardAction, CardContent, CardDescription, CardFooter, CardHeader, CardTitle } from '@/components/ui/card'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'

const props = defineProps({ revision: { type: Object, required: true } })
const snapshots = ref([])
const loading = ref(true)
const error = ref('')
const currency = ref('')
const selectedId = ref(null)
let requestNumber = 0

async function loadHistory() {
  const request = ++requestNumber
  try {
    const response = await fetch('/api/net-worth-history')
    if (!response.ok) throw new Error('Could not load net worth history.')
    const data = await response.json()
    if (request === requestNumber) { snapshots.value = data.snapshots; error.value = '' }
  } catch {
    if (request === requestNumber) error.value = 'Could not load net worth history. Refresh the page to try again.'
  } finally { if (request === requestNumber) loading.value = false }
}
watch(() => props.revision, loadHistory, { immediate: true })
onUnmounted(() => { requestNumber++ })
const currencies = computed(() => [...new Set(snapshots.value.flatMap(snapshot => snapshot.totals.map(total => total.currency)))].sort())
watch(currencies, values => { if (!values.includes(currency.value)) currency.value = values[0] || ''; selectedId.value = null }, { immediate: true })
watch(currency, () => { selectedId.value = null })
const chart = computed(() => chartData(snapshots.value, currency.value))
const selected = computed(() => chart.value.points.find(point => point.snapshot.id === selectedId.value) || chart.value.points.at(-1))
const selectedIndex = computed(() => chart.value.points.findIndex(point => point.snapshot.id === selected.value?.snapshot.id))
const dateLabel = timestamp => new Date(timestamp).toLocaleDateString(undefined, { month: 'short', day: 'numeric', year: 'numeric' })
const timeLabel = timestamp => new Date(timestamp).toLocaleString(undefined, { month: 'short', day: 'numeric', year: 'numeric', hour: 'numeric', minute: '2-digit' })
const linePoints = segment => segment.map(point => `${point.x},${point.y}`).join(' ')
function choose(point) { selectedId.value = point.snapshot.id }
// Hovering or tapping anywhere on the plot selects the nearest day, so the small dots needn't be hit exactly.
function chooseNearest(event) {
  const rect = event.currentTarget.getBoundingClientRect()
  if (!rect.width || !chart.value.points.length) return
  const x = ((event.clientX - rect.left) / rect.width) * 1000
  choose(chart.value.points.reduce((best, point) => Math.abs(point.x - x) < Math.abs(best.x - x) ? point : best))
}
function move(direction) {
  const index = Math.min(chart.value.points.length - 1, Math.max(0, selectedIndex.value + direction))
  if (chart.value.points[index]) choose(chart.value.points[index])
}
</script>

<template>
  <Card role="region" aria-labelledby="net-chart-title" class="gap-5">
    <CardHeader>
      <CardTitle id="net-chart-title" class="text-[19px]">Net worth over time</CardTitle>
      <CardDescription class="text-xs">One point per day, using the last recorded snapshot.</CardDescription>
      <CardAction v-if="currencies.length > 1">
        <Select v-model="currency">
          <SelectTrigger size="sm" aria-label="Currency" class="min-w-24"><SelectValue /></SelectTrigger>
          <SelectContent><SelectItem v-for="item in currencies" :key="item" :value="item">{{ item }}</SelectItem></SelectContent>
        </Select>
      </CardAction>
    </CardHeader>

    <CardContent>
      <p v-if="error" class="py-4 text-xs text-muted-foreground" role="status">{{ error }}</p>
      <p v-else-if="loading" class="py-4 text-xs text-muted-foreground">Loading history…</p>
      <div v-else-if="!chart.points.length" class="py-4">
        <strong class="text-sm">Your history starts here.</strong>
        <p class="mt-1.5 max-w-md text-xs leading-relaxed text-muted-foreground">Include a reviewed account to record a net worth value. Earlier balances weren’t saved, so we can’t show the past yet.</p>
      </div>
      <template v-else>
        <div class="mb-4 flex items-center justify-between gap-3">
          <div class="grid gap-1">
            <strong class="font-heading text-[23px] font-bold tracking-[-0.03em]">{{ money(selected.total.net_worth, currency) }}</strong>
            <span class="text-[11px] text-muted-foreground">{{ timeLabel(selected.snapshot.captured_at) }} · {{ selected.total.account_count }} included {{ selected.total.account_count === 1 ? 'account' : 'accounts' }}<template v-if="selected.snapshot.unclassified || selected.snapshot.invalid"> · {{ selected.snapshot.unclassified + selected.snapshot.invalid }} need review</template></span>
          </div>
          <div class="flex gap-2">
            <Button variant="outline" size="icon" :disabled="selectedIndex <= 0" aria-label="Previous recorded day" @click="move(-1)"><ChevronLeft /></Button>
            <Button variant="outline" size="icon" :disabled="selectedIndex >= chart.points.length - 1" aria-label="Next recorded day" @click="move(1)"><ChevronRight /></Button>
          </div>
        </div>

        <div class="flex gap-2 sm:gap-3">
          <div class="flex h-[180px] w-[68px] flex-col items-end justify-between py-1 text-right font-mono text-[9px] text-muted-foreground [overflow-wrap:anywhere] sm:h-[220px] sm:w-[94px] sm:text-[10px]" aria-hidden="true">
            <span v-for="(tick, index) in chart.ticks" :key="index">{{ money(tick, currency) }}</span>
          </div>
          <div class="min-w-0 flex-1">
            <div class="relative h-[180px] touch-pan-y sm:h-[220px]" @pointermove="chooseNearest" @pointerdown="chooseNearest">
              <!-- The SVG stretches to fit, which is fine for lines (non-scaling strokes) but would squash circles,
                   so the dots are HTML elements positioned in the same 1000×220 coordinate space. -->
              <svg viewBox="0 0 1000 220" preserveAspectRatio="none" aria-hidden="true" class="absolute inset-0 block size-full overflow-visible">
                <line v-for="y in [12, 110, 208]" :key="y" x1="0" :y1="y" x2="1000" :y2="y" class="chart-gridline" />
                <polyline v-for="(segment, index) in chart.segments" :key="index" :points="linePoints(segment)" class="chart-line" />
              </svg>
              <span
                v-for="point in chart.points" :key="point.snapshot.id" aria-hidden="true"
                :class="['chart-dot', { selected: selected.snapshot.id === point.snapshot.id }]"
                :style="{ left: `${point.x / 10}%`, top: `${(point.y / 220) * 100}%` }"
              />
            </div>
            <div class="mt-2 flex justify-between gap-2.5 font-mono text-[9px] text-muted-foreground sm:text-[10px]">
              <span>{{ dateLabel(chart.rows[0].snapshot.captured_at) }}</span>
              <span v-if="chart.rows.length > 1">{{ dateLabel(chart.rows.at(-1).snapshot.captured_at) }}</span>
            </div>
          </div>
        </div>

        <p class="mt-5 text-[11px] leading-relaxed text-muted-foreground">Values use the last balances and account settings saved at each snapshot. Unreviewed and excluded accounts aren’t counted. Changes to included accounts can move the line. The line connects recorded days; what happened between them is unknown.</p>

      </template>
    </CardContent>

    <CardFooter>
      <p class="text-[11px] leading-relaxed text-muted-foreground">History begins when DDBY first recorded a snapshot; earlier balances can’t be reconstructed from the saved data.</p>
    </CardFooter>
  </Card>
</template>
