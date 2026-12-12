<script setup>
import { computed, ref, watch, reactive } from 'vue'
import { Card } from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { money, amount } from '../format.js'
import { read } from '../workspace.js'
import { cashBalance, upcoming, scenario, iso } from '../planning.js'
const props = defineProps({ overview: Object })
const tab = ref('Calendar'),
  currency = ref('USD'),
  month = ref(iso(Date.now()).slice(0, 7))
const report = ref({ months: [], recurring: [], paychecks: [] }),
  targets = ref([]),
  error = ref(''),
  busy = ref(false)
const currencies = computed(() => [
  ...new Set(['USD', ...props.overview.accounts.map((a) => a.currency), ...targets.value.map((a) => a.currency)]),
])
const fmt = (value) => money(value, currency.value)
const current = computed(() => report.value.months.find((m) => m.currency === currency.value && m.month === month.value))
const starting = ref(0)
const selected = ref('')
const events = computed(() => {
  let balance = Number(starting.value)
  return upcoming(report.value, currency.value).map((e) => ({ ...e, balance: (balance += e.change) }))
})
const periods = computed(() => [
  ...new Set([iso(Date.now()).slice(0, 7), ...events.value.map((e) => iso(e.when).slice(0, 7))]),
])
const period = ref(periods.value[0])
function showNextPayment() {
  period.value = events.value.length ? iso(events.value[0].when).slice(0, 7) : periods.value[0]
}
const days = computed(() => {
  const [y, m] = period.value.split('-').map(Number)
  const first = Date.UTC(y, m - 1, 1)
  return Array.from({ length: new Date(Date.UTC(y, m, 0)).getUTCDate() }, (_, i) => {
    const key = iso(first + i * 86400000)
    return { key, number: i + 1, events: events.value.filter((e) => iso(e.when) === key) }
  })
})
const active = computed(() =>
  events.value.filter((e) => (selected.value ? iso(e.when) === selected.value : iso(e.when).startsWith(period.value))),
)
watch(period, () => (selected.value = ''))
const form = reactive({ kind: 'budget', name: '', target: '', saved: '' })
const visible = computed(() => targets.value.filter((t) => t.currency === currency.value))
function progress(t) {
  if (t.kind === 'goal') return Number(t.saved)
  return Object.entries(current.value?.categories || {}).reduce(
    (sum, [k, v]) => sum + (k.toLowerCase() === t.name.toLowerCase() ? Number(v) : 0),
    0,
  )
}
async function save(t, remove = false) {
  busy.value = true
  error.value = ''
  try {
    await read(
      'targets',
      { ...t, target: String(t.target), saved: String(t.saved), currency: currency.value },
      remove ? 'DELETE' : 'PUT',
    )
    targets.value = await read('targets')
    Object.assign(form, { name: '', target: '', saved: '' })
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
const inputs = reactive({ cash: 0, income: 0, spending: 0, investments: 0, target: 0, purchase: 0, raise: 0, cut: 0 })
const fields = {
  cash: 'Liquid savings',
  income: 'Monthly income',
  spending: 'Monthly spending',
  investments: 'Invested balance',
  target: 'Independence target',
  purchase: 'One-time purchase',
  raise: 'Extra income / month',
  cut: 'Spending cut / month',
}
const plan = computed(() => scenario(inputs))
const baselineMonth = computed(() =>
  report.value.months.find((m) => m.currency === currency.value && m.month < iso(Date.now()).slice(0, 7)),
)
function reset() {
  const cash = cashBalance(props.overview.accounts, currency.value)
  starting.value = cash
  Object.assign(inputs, {
    cash,
    income: Number(baselineMonth.value?.income || 0),
    spending: Number(baselineMonth.value?.spending || 0),
    investments: 0,
    target: 0,
    purchase: 0,
    raise: 0,
    cut: 0,
  })
}
watch(currency, () => {
  reset()
  selected.value = ''
  showNextPayment()
})
let initialized = false
watch(
  () => props.overview,
  async (_, __, cleanup) => {
    const controller = new AbortController()
    cleanup(() => controller.abort())
    try {
      const [data, list] = await Promise.all(
        ['insights', 'targets'].map((p) => read(p, undefined, undefined, controller.signal)),
      )
      if (controller.signal.aborted) return
      report.value = data
      targets.value = list
      if (!initialized || !props.overview.revision) {
        reset()
        showNextPayment()
        initialized = props.overview.revision !== undefined
      }
    } catch (e) {
      if (!controller.signal.aborted) error.value = e.message
    }
  },
  { immediate: true },
)
</script>
<template>
  <section class="grid min-w-0 gap-5 text-sm">
    <header class="flex items-center justify-between">
      <div>
        <div class="kicker">Looking ahead</div>
        <h1 class="text-[28px] font-bold tracking-tight">Planning</h1>
      </div>
      <select v-model="currency" aria-label="Planning currency">
        <option v-for="c in currencies" :key="c">{{ c }}</option>
      </select>
    </header>
    <div class="flex flex-wrap gap-2">
      <Button
        v-for="t in ['Calendar', 'Budgets & goals', 'What if?']"
        :key="t"
        size="sm"
        :variant="t === tab ? 'default' : 'outline'"
        :aria-pressed="tab === t"
        @click="tab = t"
        >{{ t }}</Button
      >
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <template v-if="tab === 'Calendar'">
      <Card class="min-w-0 gap-4 p-5">
        <div class="flex flex-wrap items-end justify-between gap-3">
          <div>
            <div class="kicker">Projected in 90 days</div>
            <h2 class="text-3xl!">{{ fmt(events.at(-1)?.balance ?? starting) }}</h2>
          </div>
          <label>Starting cash<Input type="number" step="any" v-model="starting" /></label>
        </div>
        <p class="text-muted-foreground">
          Starting cash includes tracked cash, checking and savings. The projection applies recurring activity across all
          accounts in {{ currency }} and excludes one-time purchases.
        </p>
        <p v-if="!events.length">
          No recent recurring activity to project yet. Three payments at a regular interval are needed.
        </p>
        <div class="flex flex-wrap items-center justify-between gap-2">
          <select v-model="period" aria-label="Calendar month">
            <option v-for="p in periods" :key="p" :value="p">
              {{ new Date(p + '-01').toLocaleDateString('en-US', { month: 'long', year: 'numeric', timeZone: 'UTC' }) }}
            </option></select
          ><span class="text-xs">+ Income · − Bills · UTC</span>
        </div>
        <div class="grid grid-cols-7 gap-1 text-center text-xs">
          <span v-for="d in ['Sun', 'Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat']" :key="d">{{ d }}</span>
          <button
            v-for="day in days"
            :key="day.key"
            :style="day.number === 1 ? { gridColumnStart: new Date(day.key).getUTCDay() + 1 } : {}"
            class="grid min-h-12 place-items-center rounded-md border sm:min-h-16"
            :class="
              selected === day.key
                ? 'bg-lime text-black'
                : day.events.length
                  ? 'bg-violet-soft text-violet-ink'
                  : 'text-muted-foreground'
            "
            :disabled="!day.events.length"
            :aria-label="day.key + ' · ' + day.events.length + ' events'"
            @click="selected = selected === day.key ? '' : day.key"
          >
            {{ day.number
            }}<strong v-if="day.events.length"
              >{{ day.events.some((e) => e.change > 0) ? '+' : ''
              }}{{ day.events.some((e) => e.change < 0) ? '−' : '' }}</strong
            >
          </button>
        </div>
        <Button v-if="selected" variant="outline" size="sm" @click="selected = ''">Show whole month</Button>
        <div v-for="(e, i) in active" :key="i" class="flex flex-wrap justify-between gap-2 border-t pt-3">
          <div>
            <strong>{{ e.merchant }}</strong>
            <p>{{ iso(e.when) }} · {{ e.account }}</p>
          </div>
          <div class="text-right">
            <strong>{{ amount(e.change, currency) }}</strong>
            <p>Balance {{ fmt(e.balance) }}</p>
          </div>
        </div>
      </Card>
    </template>
    <template v-else-if="tab === 'Budgets & goals'">
      <Card class="gap-4 p-5">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h2>Monthly limits & savings goals</h2>
          <Input class="w-fit" type="month" aria-label="Budget month" v-model="month" />
        </div>
        <p class="text-muted-foreground">
          Budgets repeat each month. Savings goals use your latest manual update. Save the same name to update a target.
        </p>
        <div v-for="t in visible" :key="t.kind + t.name" class="grid gap-2 border-t pt-3">
          <div class="flex flex-wrap justify-between gap-1">
            <strong>{{ t.name }} · {{ t.kind }}</strong
            ><span>{{ fmt(progress(t)) }} {{ t.kind === 'goal' ? 'saved' : 'spent' }} of {{ fmt(t.target) }}</span>
          </div>
          <div class="h-3 overflow-hidden rounded bg-muted">
            <div
              class="h-full"
              :class="t.kind === 'budget' && progress(t) > Number(t.target) ? 'bg-destructive' : 'bg-violet'"
              :style="{ width: Math.min(100, (100 * progress(t)) / t.target) + '%' }"
            />
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <span class="mr-auto"
              >{{ fmt(Math.abs(t.target - progress(t))) }} {{ progress(t) > t.target ? 'over' : 'remaining' }}</span
            >
            <Button size="sm" variant="outline" :disabled="busy" @click="Object.assign(form, t)">Edit</Button
            ><Button variant="ghost" size="sm" :disabled="busy" @click="save(t, true)">Remove</Button>
          </div>
        </div>
        <form @submit.prevent="save(form)" class="border-t pt-4">
          <fieldset :disabled="busy" class="grid gap-3 lg:grid-cols-2">
            <label
              >Type<select v-model="form.kind" aria-label="Type">
                <option value="budget">Monthly budget</option>
                <option value="goal">Savings goal</option>
              </select></label
            >
            <label
              >{{ form.kind === 'budget' ? 'Category' : 'Goal name'
              }}<Input required maxlength="80" v-model="form.name" :list="form.kind === 'budget' ? 'names' : undefined"
            /></label>
            <datalist id="names">
              <option v-for="name in new Set(report.months.flatMap((m) => Object.keys(m.categories)))" :key="name">
                {{ name }}
              </option>
            </datalist>
            <label>Target<Input required type="number" step="any" min="0" v-model="form.target" /></label>
            <label v-if="form.kind === 'goal'"
              >Already saved<Input type="number" min="0" step="any" v-model="form.saved"
            /></label>
            <Button :disabled="busy" class="self-end">Save {{ form.kind }}</Button>
          </fieldset>
        </form>
      </Card>
    </template>
    <Card v-else class="gap-4 p-5">
      <h2>What if?</h2>
      <p>
        Try a purchase, a raise or a spending cut. Starting values use {{ baselineMonth?.month || 'no prior month' }} and may
        reflect partial imports. These changes stay on this page.
      </p>
      <div class="grid gap-3 sm:grid-cols-2">
        <label v-for="(title, key) in fields" :key="key"
          >{{ title }}<Input v-model="inputs[key]" type="number" step="any" :min="key === 'cash' ? undefined : 0"
        /></label>
      </div>
      <Button variant="outline" @click="reset">Reset assumptions</Button>
      <div class="grid gap-4 rounded-lg bg-violet-soft p-4 text-violet-ink sm:grid-cols-2">
        <div>
          Cash in one year
          <h2>{{ fmt(plan.projected) }}</h2>
          Without changes {{ fmt(plan.baseline) }}
        </div>
        <div>
          Monthly savings
          <h2>{{ fmt(plan.net) }}</h2>
          {{ plan.rate === null ? 'No income' : plan.rate.toFixed(1) + '% of income' }}
        </div>
        <div>
          Runway without income
          <h2>{{ plan.runway === null ? 'Enter expenses' : plan.runway.toFixed(1) + ' months' }}</h2>
        </div>
        <div>
          Time to independence target
          <h2>
            {{
              !Number(inputs.target)
                ? 'Set a target'
                : plan.months === null
                  ? 'No positive savings'
                  : plan.months + ' months'
            }}
          </h2>
        </div>
      </div>
      <p class="text-muted-foreground">
        The purchase comes from cash. The target estimate assumes all future monthly savings go toward the invested balance.
        It excludes investment returns, inflation and taxes.
      </p>
    </Card>
  </section>
</template>
<style scoped>
@reference "../style.css";
h2 {
  @apply font-bold text-lg tracking-tight;
}
label {
  @apply grid min-w-0 gap-1 text-xs font-semibold;
}
select {
  @apply rounded-md border-2 border-border bg-card p-2;
}
</style>
