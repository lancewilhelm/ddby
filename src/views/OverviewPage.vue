<script setup>
import DashboardOrder from '../components/DashboardOrder.vue'
import BrokerBalance from '../components/BrokerBalance.vue'
import { computed, ref, watch } from 'vue'
import { ArrowDownToLine, ArrowLeft, CalendarDays, ChevronDown, CreditCard, Landmark, RefreshCw, TriangleAlert, WalletCards } from '@lucide/vue'
import { RouterLink } from 'vue-router'
import { date, money } from '../format.js'
import { accountTypeLabel } from '../account-types.js'
import SpendingCard from '../components/SpendingCard.vue'
import MonthlyChart from '../components/MonthlyChart.vue'
import { restoreOrder } from '../layout.js'
import NetWorthChart from '../components/NetWorthChart.vue'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Collapsible, CollapsibleContent, CollapsibleTrigger } from '@/components/ui/collapsible'

const names = { totals:'Balances', chart:'Net worth chart', categories:'Spend by category', spending:'Spending', monthly:'Monthly activity', accounts:'Account list', history:'Import history' }
const balanceNames = { net:'Tracked net worth', assets:'Assets & credits', liabilities:'Liabilities' }
const editing = ref(false)
const layout = ref(Object.keys(names))
const balanceOrder = ref(Object.keys(balanceNames))
const hidden = ref([])
const saveFailed = ref(false)
try {
  const stored = JSON.parse(localStorage.getItem('ddby-layout'))
  layout.value = restoreOrder(stored?.order, names)
  balanceOrder.value = restoreOrder(stored?.balances, balanceNames)
  if (Array.isArray(stored?.hidden)) hidden.value = stored.hidden.filter(k => Object.hasOwn(names, k))
} catch {}
watch([layout, hidden, balanceOrder], () => {
  try {
    localStorage.setItem('ddby-layout', JSON.stringify({order:layout.value, hidden:hidden.value, balances:balanceOrder.value}))
    saveFailed.value = false
  } catch { saveFailed.value = true }
})
function resetLayout() {
  layout.value = Object.keys(names)
  balanceOrder.value = Object.keys(balanceNames)
  hidden.value = []
}
const props = defineProps({ overview: { type: Object, required: true }, loading: Boolean, busy: String })
defineEmits(['sync', 'history'])
const months = ref(null)
const spendingError = ref('')
const showSpending = computed(() => ['categories', 'spending', 'monthly'].some(k => !hidden.value.includes(k)))
watch([() => props.overview, () => props.loading, showSpending], async ([, loading, visible], _, cleanup) => {
  if (loading || !visible) return
  const controller = new AbortController()
  cleanup(() => controller.abort())
  try {
    const response = await fetch('/api/insights', { signal: controller.signal })
    if (!response.ok) throw new Error()
    const report = await response.json()
    if (!controller.signal.aborted) {
      months.value = report.months
      spendingError.value = ''
    }
  } catch {
    if (!controller.signal.aborted) spendingError.value = 'Could not load spending. Refresh to try again.'
  }
}, { immediate: true })
const imports = computed(() => props.overview.imports)
const oldest = computed(() => imports.value.length ? Math.min(...imports.value.map(item => item.start)) : null)
const incomplete = computed(() => imports.value.filter(item => item.retryId))
const complete = computed(() => imports.value.filter(item => !item.retryId))
const nextDates = computed(() => {
  const range = props.overview.nextHistory
  return range ? date(range.start) + ' – ' + date(range.end - 1) + ' UTC' : ''
})
const latestSync = computed(() => { const syncs = complete.value.filter(item => item.kind === 'sync'); return syncs.length ? Math.max(...syncs.map(item => item.completed_at)) : null })
const netWorth = computed(() => props.overview.netWorth)
const visibleAccounts = computed(() => props.overview.accounts.filter(account => account.included))
const debtAmount = value => value.startsWith('-') ? value.slice(1) : value
const stats = {
  net: {id:'net'},
  assets: { id: 'assets', label: balanceNames.assets, note: 'Positive contributions', icon: Landmark, tone: 'bg-violet-soft text-violet-ink', bar: 'bg-violet', value: group => money(group.assets, group.currency) },
  liabilities: { id: 'liabilities', label: balanceNames.liabilities, note: 'Negative contributions', icon: ArrowDownToLine, tone: 'bg-pink text-pink-ink', bar: 'bg-pink-ink/60', value: group => money(debtAmount(group.liabilities), group.currency) },
}
const orderedStats = computed(() => balanceOrder.value.map(id => stats[id]))
</script>

<template>
  <div class="space-y-6">
    <p v-if="!loading && overview.configured === false && !overview.tastytrade" class="text-sm text-muted-foreground">
      <RouterLink to="/settings" class="font-bold text-violet-ink underline">Connect accounts in Settings</RouterLink>
      to import balances and transactions.
    </p>

    <div class="flex flex-col gap-4 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <h1 class="text-[28px] font-bold tracking-[-0.04em]">Overview</h1>
        <p class="kicker mt-1.5">{{ latestSync ? `SimpleFIN synced ${date(latestSync)}` : 'Let’s get this money' }}</p>
      </div>
      <Button size="lg" class="h-auto min-h-11 whitespace-normal" :disabled="!!busy || (!overview.configured && !overview.tastytrade && !overview.accounts.some(a => a.source === 'tastytrade'))" @click="$emit('sync')">
        <RefreshCw :class="{ 'animate-spin': busy === 'sync' }" />
        {{ busy === 'sync' ? 'Syncing… this may take a few minutes' : 'Sync accounts' }}
      </Button>
    </div>

    <div class="flex justify-end">
      <Button size="sm" variant="outline" :aria-expanded="editing" @click="editing=!editing">{{editing?'Done editing':'Customize dashboard'}}</Button>
    </div>
    <Card v-if="editing" class="gap-3 p-3 sm:p-5">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <h2 class="font-heading font-bold">Dashboard order</h2>
        <Button variant="link" size="sm" @click="resetLayout">Reset layout</Button>
      </div>
      <p class="text-sm text-muted-foreground">Drag a handle or use the arrows. Changes save on this device.</p>
      <DashboardOrder v-model:order="layout" v-model:hidden="hidden" :names="names" label="Dashboard sections" />
      <details v-if="!hidden.includes('totals')" class="border-t pt-3">
        <summary class="mb-2 cursor-pointer text-sm font-bold">Arrange balance cards</summary>
        <DashboardOrder v-model:order="balanceOrder" :names="balanceNames" label="Balance cards" />
      </details>
      <p v-if="saveFailed" role="alert" class="text-sm text-destructive">Your browser could not save this layout. Changes will last until you reload.</p>
      <Button class="self-end" size="sm" @click="editing=false">Done</Button>
    </Card>
    <template v-for="widget in layout.filter(w=>!hidden.includes(w))" :key="widget">
    <template v-if="widget==='totals'">
    <div class="grid grid-cols-2 gap-3.5 lg:grid-cols-[var(--balance-columns)]"
      :style="{ '--balance-columns': balanceOrder.map(id => id === 'net' ? 'minmax(0,1.5fr)' : 'minmax(0,1fr)').join(' ') }">
      <template v-for="stat in orderedStats" :key="stat.id">
      <Card v-if="stat.id==='net'" class="relative col-span-2 gap-0 overflow-hidden border-[#201d2b] bg-lime py-0 text-[#201d2b] shadow-[4px_4px_0_#201d2b] lg:col-span-1 dark:shadow-[4px_4px_0_var(--primary-shadow)]">
        <CardContent class="relative z-[1] flex min-h-44 flex-col p-5">
          <div class="flex items-center justify-between font-mono text-[10px] font-medium tracking-[0.08em] text-[#4b5530] uppercase">
            <span>Tracked net worth</span>
            <span class="grid size-8 place-items-center rounded-lg bg-[#201d2b]/10"><WalletCards class="size-[18px]" /></span>
          </div>
          <div class="mt-4 font-heading text-[32px] leading-tight font-bold tracking-[-0.04em]">
            <template v-if="netWorth.groups.length"><div v-for="group in netWorth.groups" :key="group.currency">{{ money(group.netWorth, group.currency) }}</div></template>
            <div v-else class="opacity-70">—</div>
          </div>
          <p class="mt-auto pt-2 text-xs text-[#4b5530]">{{ netWorth.included ? `From ${netWorth.included} included ${netWorth.included === 1 ? 'account' : 'accounts'}` : netWorth.unclassified ? 'Review accounts to get started' : 'No included accounts yet' }}</p>
        </CardContent>
        <div class="pointer-events-none absolute right-7 -bottom-6 -rotate-12 font-heading text-[98px] font-bold tracking-[-0.18em] text-[#201d2b]/8" aria-hidden="true">$$</div>
      </Card>

      <Card v-else class="relative col-span-2 gap-0 overflow-hidden py-0 sm:col-span-1" :class="{'sm:col-span-2 lg:col-span-1': balanceOrder[1]==='net'}">
        <CardContent class="flex min-h-44 flex-col p-5">
          <div class="flex items-center justify-between font-mono text-[10px] font-medium tracking-[0.08em] text-muted-foreground uppercase">
            <span>{{ stat.label }}</span>
            <span :class="['grid size-8 place-items-center rounded-lg', stat.tone]"><component :is="stat.icon" class="size-[18px]" /></span>
          </div>
          <div class="mt-4 font-heading text-[clamp(19px,2vw,27px)] leading-tight font-bold tracking-[-0.03em] [overflow-wrap:anywhere]">
            <template v-if="netWorth.groups.length"><div v-for="group in netWorth.groups" :key="group.currency">{{ stat.value(group) }}</div></template>
            <div v-else>—</div>
          </div>
          <p class="mt-auto pt-2 text-xs text-muted-foreground">{{ stat.note }}</p>
        </CardContent>
        <div :class="['absolute bottom-0 left-5 h-1 w-10 rounded-t', stat.bar]" />
      </Card>
      </template>
    </div>

    <Alert v-if="netWorth.unclassified || netWorth.invalid" variant="warning">
      <TriangleAlert />
      <AlertTitle class="font-bold">Some accounts need a look.</AlertTitle>
      <AlertDescription>
        <p>
          <template v-if="netWorth.unclassified">{{ netWorth.unclassified }} need classification</template><template v-if="netWorth.unclassified && netWorth.invalid"> · </template><template v-if="netWorth.invalid">{{ netWorth.invalid }} have an invalid balance</template>. They aren’t included in tracked net worth.
        </p>
        <Button as-child variant="outline" size="sm" class="mt-2.5">
          <RouterLink to="/accounts">Review accounts</RouterLink>
        </Button>
      </AlertDescription>
    </Alert>

    <p v-if="netWorth.groups.length" class="-mt-2 text-xs leading-relaxed text-muted-foreground">
      Only included accounts count. Other assets and debts aren’t included<span v-if="netWorth.excluded"> · {{ netWorth.excluded }} excluded</span><span v-if="netWorth.groups.length > 1"> · currencies shown separately</span>.
    </p>

    </template>
    <NetWorthChart v-if="widget==='chart'" :revision="overview" />

    <SpendingCard v-if="widget==='categories' || widget==='spending'" :categories="widget==='categories'"
      :months="months" :imports="complete" :error="spendingError"
      :next-dates="overview.configured ? nextDates : ''" :busy="busy" @history="$emit('history')" />

    <MonthlyChart v-if="widget==='monthly'" :months="months" :imports="complete" :error="spendingError" />

    <!-- Accounts -->
    <section v-if="widget==='accounts'" class="space-y-4 pt-4">
      <div class="flex items-end justify-between gap-4">
        <h2 class="flex items-center gap-2 text-[22px] font-bold tracking-[-0.04em]">Your accounts <Badge variant="violet">{{ visibleAccounts.length }}</Badge></h2>
        <Button as-child variant="outline" size="sm"><RouterLink to="/accounts">Manage accounts</RouterLink></Button>
      </div>

      <div v-if="visibleAccounts.length" class="grid gap-3 md:grid-cols-2">
        <Card v-for="item in visibleAccounts" :key="item.key" class="flex-row items-center gap-3.5 border-border p-4 shadow-none dark:border-border">
          <div class="grid size-11 flex-none place-items-center rounded-lg bg-violet-soft text-violet-ink"><Landmark class="size-5" /></div>
          <div class="grid min-w-0 flex-1 gap-1">
            <strong class="text-sm [overflow-wrap:anywhere] sm:truncate">{{ item.name }}</strong>
            <div class="flex flex-wrap items-center gap-1.5 text-xs text-muted-foreground">
              <span class="truncate">{{ item.institution || (item.source === 'manual' ? 'Manual account' : 'Connected account') }}</span>
              <Badge variant="secondary">{{ accountTypeLabel(item.account_type) }}</Badge>
              <Badge v-if="item.source === 'manual'" variant="violet">Manual</Badge>
              <Badge v-if="item.balance_override !== null" variant="secondary">Manual amount</Badge>
            </div>
          </div>
          <div class="ml-auto grid min-w-0 gap-1 text-right whitespace-nowrap">
            <strong class="text-sm">{{ money(item.balance_override ?? item.balance, item.currency) }}</strong>
            <span v-if="item.source === 'manual'" class="text-xs text-muted-foreground">Updated {{ date(item.balance_date, { month: 'short', day: 'numeric' }) }}</span>
            <BrokerBalance v-else-if="item.source === 'tastytrade'" :account="item" />
            <span v-else-if="item.balance_override !== null" class="text-xs text-muted-foreground">SimpleFIN: {{ money(item.balance, item.currency) }}</span>
            <span v-else class="text-xs text-muted-foreground">SimpleFIN · {{ date(item.balance_date, { month: 'short', day: 'numeric' }) }}</span>
          </div>
        </Card>
      </div>
      <Card v-else class="flex-row items-center gap-3.5 border-dashed border-border p-5 shadow-none">
        <div class="grid size-11 flex-none place-items-center rounded-lg bg-violet-soft text-violet-ink"><CreditCard class="size-5" /></div>
        <div>
          <strong class="text-sm">{{ overview.accounts.length ? 'No included accounts' : 'Your accounts go here' }}</strong>
          <p class="mt-1 text-xs text-muted-foreground">{{ overview.accounts.length ? 'Include an account in Manage accounts to show it here.' : overview.configured ? 'Sync your accounts to bring everything into view.' : 'Manage connections in Settings.' }}</p>
        </div>
      </Card>
    </section>

    <!-- History import -->
    <Card v-if="widget==='history'" class="gap-0 border-violet/60 bg-violet-soft py-0 text-violet-ink">
      <CardContent class="flex flex-col gap-4 p-5 md:flex-row md:items-start">
        <div class="grid size-11 flex-none place-items-center rounded-lg border-2 border-edge bg-card text-violet-ink"><CalendarDays class="size-5" /></div>
        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-2 font-heading text-base font-bold">
            Go back in time
            <Badge v-if="incomplete.length" variant="warning">{{ incomplete.length }} partial</Badge>
          </div>
          <p v-if="!overview.configured" class="mt-1 text-sm">
            <RouterLink to="/settings" class="underline">Connect SimpleFIN</RouterLink> to import transactions.
          </p>
          <template v-else-if="nextDates">
            <p class="mt-2 text-sm font-bold">Next import · {{ nextDates }}</p>
            <p class="mt-1 text-xs">Requested since {{ date(oldest) }}. Includes five days of overlap to catch late postings.</p>
          </template>
          <p v-else class="mt-1 text-sm">Select Sync accounts to record your first date range. A partial sync is enough.</p>
          <p v-if="incomplete.length" class="mt-2 text-xs leading-relaxed">
            Some connections failed. You can keep importing older months and retry partial ranges after reconnecting.
          </p>
          <Collapsible v-if="imports.length" v-slot="{ open }" class="mt-3">
            <CollapsibleTrigger as-child>
              <Button variant="link" size="sm" class="h-auto px-0 text-xs">View requested date ranges <ChevronDown :class="['transition-transform', { 'rotate-180': open }]" /></Button>
            </CollapsibleTrigger>
            <CollapsibleContent>
              <p class="my-2 text-xs">Dates are in UTC. Complete means SimpleFIN returned no warnings. Banks may provide less history.</p>
              <ul class="divide-y divide-violet/20 text-xs">
                <li v-for="(item, index) in [...incomplete, ...complete]" :key="index" class="flex flex-wrap items-center gap-2 py-2">
                  <span class="font-mono">{{ date(item.start) }} – {{ date(item.end - 1) }}</span>
                  <span>{{ item.kind === 'sync' ? 'Sync' : item.kind === 'retry' ? 'Retry' : 'History' }}</span>
                  <Badge :variant="item.retryId ? 'warning' : 'lime'">{{ item.retryId ? 'Partial' : 'Complete' }}</Badge>
                  <Button v-if="item.retryId" size="sm" variant="outline" :disabled="!!busy || !overview.configured"
                    :aria-label="'Retry ' + date(item.start) + ' through ' + date(item.end - 1)" @click="$emit('history', item.retryId)">
                    {{ busy === 'retry-' + item.retryId ? 'Retrying…' : 'Retry' }}
                  </Button>
                </li>
              </ul>
            </CollapsibleContent>
          </Collapsible>
        </div>
        <Button variant="outline" class="h-auto min-h-10 whitespace-normal" :disabled="!!busy || !nextDates || !overview.configured" @click="$emit('history')">
          <ArrowLeft :class="{ 'animate-pulse': busy === 'history' }" /> {{ busy === 'history' ? 'Importing… this may take a few minutes' : 'Import previous month' }}
        </Button>
      </CardContent>
    </Card>
    </template>
  </div>
</template>
