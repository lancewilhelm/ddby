<script setup>
import { computed, ref, watch } from 'vue'
import { CircleAlert, Plus } from '@lucide/vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { date, money } from '../format.js'
import { costNote, groupSubscriptions, nextCharge, perMonth, reasonText, renewalText } from '../subscriptions.js'
import { read } from '../workspace.js'

const props = defineProps({ overview: Object })
const report = ref(null)
const currency = ref('')
const loading = ref(true)
const error = ref('')
const busy = ref(false)

async function load(signal) {
  const next = await read('subscriptions', undefined, 'GET', signal)
  if (!signal?.aborted) report.value = next
}
watch(
  () => props.overview,
  async (_, __, cleanup) => {
    const controller = new AbortController()
    cleanup(() => controller.abort())
    try {
      await load(controller.signal)
      error.value = ''
    } catch (e) {
      if (!controller.signal.aborted) error.value = e.message
    } finally {
      if (!controller.signal.aborted) loading.value = false
    }
  },
  { immediate: true },
)
async function decide(s, status, cadence = '') {
  busy.value = true
  error.value = ''
  try {
    await read('subscriptions', { account: s.account, id: s.id, status, cadence }, 'PUT')
    await load()
    return true
  } catch (e) {
    error.value = e.message
    return false
  } finally {
    busy.value = false
  }
}

const currencies = computed(() => [...new Set((report.value?.subscriptions || []).map((s) => s.currency))].sort())
watch(currencies, (list) => {
  if (!list.includes(currency.value)) currency.value = list.includes('USD') ? 'USD' : list[0] || 'USD'
})
const groups = computed(() => groupSubscriptions(report.value, currency.value))
const total = computed(() => report.value?.totals.find((t) => t.currency === currency.value) || { confirmedYearly: '0', possibleYearly: '0' })
const active = computed(() => groups.value.confirmed.filter((s) => s.active).length)
const upNext = computed(() => nextCharge(groups.value.confirmed))
const rowKey = (s) => s.account + '|' + s.id

// Adding a charge that detection missed.
const adding = ref(false)
const search = ref('')
const matches = ref(null)
watch(search, (text, _, cleanup) => {
  matches.value = null
  if (text.trim().length < 2) return
  const controller = new AbortController()
  const timer = setTimeout(async () => {
    try {
      const params = new URLSearchParams({ direction: 'out', search: text.trim() })
      const { transactions } = await read('transactions?' + params, undefined, 'GET', controller.signal)
      const seen = new Set()
      const posted = transactions.filter((t) => !t.pending && !seen.has(t.account_key + '|' + t.id) && seen.add(t.account_key + '|' + t.id))
      if (!controller.signal.aborted) matches.value = posted.slice(0, 8)
    } catch (e) {
      if (!controller.signal.aborted) error.value = e.message
    }
  }, 200)
  cleanup(() => {
    clearTimeout(timer)
    controller.abort()
  })
})
async function add(t) {
  if (!(await decide({ account: t.account_key, id: t.id }, 'confirmed'))) return
  currency.value = t.currency
  search.value = ''
  adding.value = false
}
</script>

<template>
  <section class="grid min-w-0 gap-5 text-sm">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <div class="kicker">Charges that keep coming back</div>
        <h1 class="mt-1 text-[28px] font-bold tracking-tight">Subscriptions</h1>
        <p class="mt-1 max-w-xl text-muted-foreground">DDBY looks for known services and repeating prices in your posted transactions. Confirm the ones you recognize to add them to your total.</p>
      </div>
      <select v-if="currencies.length > 1" v-model="currency" aria-label="Currency" class="rounded-md border-2 border-border bg-card p-2">
        <option v-for="c in currencies" :key="c">{{ c }}</option>
      </select>
    </div>

    <Alert v-if="error" variant="destructive"><CircleAlert /><AlertDescription>{{ error }}</AlertDescription></Alert>
    <p v-if="loading">Loading subscriptions…</p>

    <template v-else-if="report">
      <div class="grid gap-3.5 sm:grid-cols-3">
        <div class="rounded-xl border-2 border-edge bg-[#201d2b] p-4 text-[#f7f5ec] shadow-brutal-primary">
          <div class="kicker !text-[#b2afbd]">Confirmed per month</div>
          <div class="mt-1 font-heading text-3xl font-bold tracking-tight">{{ money(perMonth(total.confirmedYearly), currency) }}</div>
          <div class="text-[13px] text-lime">{{ money(total.confirmedYearly, currency) }} a year · {{ active }} active</div>
        </div>
        <div class="rounded-xl border-2 border-edge bg-card p-4 shadow-brutal">
          <div class="kicker">Next charge</div>
          <div class="mt-1 font-heading text-3xl font-bold tracking-tight">{{ upNext ? money(upNext.amount, currency) : '—' }}</div>
          <div class="text-[13px] break-words text-muted-foreground">{{ upNext ? `${upNext.merchant} · about ${date(upNext.next)}` : 'Confirm a subscription to see it here' }}</div>
        </div>
        <div class="rounded-xl border-2 border-edge bg-warning p-4 text-warning-ink shadow-brutal">
          <div class="kicker !text-warning-ink">To review</div>
          <div class="mt-1 font-heading text-3xl font-bold tracking-tight">{{ groups.possible.length }}</div>
          <div class="text-[13px]">{{ groups.possible.length ? `Up to ${money(perMonth(total.possibleYearly), currency)} more a month` : 'Nothing is waiting for you' }}</div>
        </div>
      </div>

      <div class="grid items-start gap-5 xl:grid-cols-2">
        <Card class="min-w-0 gap-0 overflow-hidden py-0">
          <header class="flex flex-wrap items-center justify-between gap-2 px-5 py-4">
            <h2 class="text-lg font-bold tracking-tight">Your subscriptions</h2>
            <Button size="sm" variant="outline" :aria-expanded="adding" @click="adding = !adding"><Plus /> Add</Button>
          </header>
          <div v-if="adding" class="grid gap-2 border-t border-border bg-muted px-5 py-3">
            <label class="grid gap-1 text-xs font-bold">Find a charge that DDBY missed<Input v-model="search" type="search" class="bg-card" placeholder="Merchant or description" /></label>
            <p v-if="matches && !matches.length" class="text-xs text-muted-foreground">No posted charges match.</p>
            <div v-for="t in matches" :key="t.account_key + t.id" class="flex items-center gap-3 border-t border-border pt-2">
              <div class="min-w-0 flex-1">
                <div class="font-bold break-words">{{ t.description }}</div>
                <div class="text-xs text-muted-foreground">{{ t.account_name }} · {{ date(t.posted) }}</div>
              </div>
              <span class="font-mono">{{ money(Math.abs(t.original), t.currency) }}</span>
              <Button size="xs" :disabled="busy" :aria-label="`Add ${t.description}`" @click="add(t)">Add</Button>
            </div>
          </div>
          <p v-if="!groups.confirmed.length" class="border-t border-border px-5 py-4 text-muted-foreground">
            Nothing confirmed yet. {{ groups.possible.length ? 'Confirm a possible subscription to start your total.' : 'Select Add to pick a charge yourself.' }}
          </p>
          <div v-for="s in groups.confirmed" :key="rowKey(s)" class="grid gap-2 border-t border-border px-5 py-3">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-1.5 font-bold">
                  <span class="break-words">{{ s.merchant }}</span>
                  <Badge v-if="!s.active" variant="secondary">Stopped?</Badge>
                  <Badge v-else-if="s.previous" variant="warning">Was {{ money(s.previous, s.currency) }}</Badge>
                </div>
                <div class="text-xs text-muted-foreground">{{ s.accountName }}</div>
                <div class="text-xs text-muted-foreground">{{ renewalText(s) }}</div>
              </div>
              <div class="text-right">
                <div class="font-mono font-bold" :class="{ 'text-muted-foreground line-through': !s.active }">{{ money(s.amount, s.currency) }}</div>
                <div class="text-xs whitespace-nowrap text-muted-foreground">{{ costNote(s) }}</div>
              </div>
            </div>
            <div class="flex flex-wrap items-center justify-between gap-2">
              <label class="flex items-center gap-2 text-xs text-muted-foreground">
                Renews
                <select :value="s.cadence" :disabled="busy" class="h-7 rounded-md border-2 border-border bg-card px-1.5 text-foreground" :aria-label="`How often ${s.merchant} renews`" @change="decide(s, 'confirmed', $event.target.value)">
                  <option v-for="c in report.cadences" :key="c">{{ c }}</option>
                </select>
                <template v-if="s.cadenceGuessed">Our guess</template>
              </label>
              <Button size="xs" variant="ghost" :disabled="busy" :aria-label="`Remove ${s.merchant}`" @click="decide(s, 'dismissed')">Remove</Button>
            </div>
          </div>
        </Card>

        <Card class="min-w-0 gap-0 overflow-hidden py-0">
          <header class="px-5 py-4">
            <h2 class="text-lg font-bold tracking-tight">Possible subscriptions</h2>
          </header>
          <p v-if="!groups.possible.length" class="border-t border-border px-5 py-4 text-muted-foreground">Nothing to review. New ones appear here after a sync.</p>
          <div v-for="s in groups.possible" :key="rowKey(s)" class="grid gap-2 border-t border-border px-5 py-3">
            <div class="flex items-start justify-between gap-3">
              <div class="min-w-0">
                <div class="font-bold break-words">{{ s.merchant }}</div>
                <div class="text-xs text-muted-foreground">{{ s.accountName }} · last paid {{ date(s.last) }}</div>
                <div class="text-xs text-muted-foreground">{{ reasonText(s) }}</div>
              </div>
              <div class="text-right">
                <div class="font-mono font-bold">{{ money(s.amount, s.currency) }}</div>
                <div class="text-xs whitespace-nowrap text-muted-foreground">{{ !s.active ? 'No charge since' : s.cadenceGuessed ? `${s.cadence}?` : s.cadence }}</div>
              </div>
            </div>
            <div class="flex gap-2">
              <Button size="xs" :disabled="busy" :aria-label="`Confirm ${s.merchant}`" @click="decide(s, 'confirmed')">Confirm</Button>
              <Button size="xs" variant="outline" :disabled="busy" :aria-label="`${s.merchant} is not a subscription`" @click="decide(s, 'dismissed')">Not a subscription</Button>
            </div>
          </div>
        </Card>
      </div>

      <details v-if="groups.dismissed.length" class="rounded-xl border-2 border-border px-5 py-3">
        <summary class="cursor-pointer text-[13px] font-bold">Dismissed ({{ groups.dismissed.length }})</summary>
        <div v-for="s in groups.dismissed" :key="rowKey(s)" class="mt-3 flex items-center gap-3 border-t border-border pt-3">
          <div class="min-w-0 flex-1">
            <div class="font-bold break-words">{{ s.merchant }}</div>
            <div class="text-xs text-muted-foreground">{{ s.accountName }} · last paid {{ date(s.last) }}</div>
          </div>
          <span class="font-mono">{{ money(s.amount, s.currency) }}</span>
          <Button size="xs" variant="outline" :disabled="busy" :aria-label="`Restore ${s.merchant}`" @click="decide(s, '')">Restore</Button>
        </div>
      </details>
    </template>
  </section>
</template>
