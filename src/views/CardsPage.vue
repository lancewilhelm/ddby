<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { CircleAlert, CreditCard, Pencil, Plus } from '@lucide/vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import CardEditor from '../components/CardEditor.vue'
import { amountText, benefitStatus, cardLabel, daysLeft, dollars, feeCoverage, periodLabel, sortBenefits, useBy } from '../cards.js'
import { date } from '../format.js'
import { read } from '../workspace.js'

const props = defineProps({ overview: Object })
const report = ref(null)
const owner = ref('')
const loading = ref(true)
const error = ref('')
const busy = ref(false)
const expanded = ref(new Set())

async function load(signal) {
  const next = await read('cards' + (owner.value ? '?owner=' + encodeURIComponent(owner.value) : ''), undefined, 'GET', signal)
  if (signal?.aborted) return
  // A deleted owner label would otherwise leave the filter on an empty list.
  if (owner.value && !next.owners.includes(owner.value)) {
    owner.value = ''
    return
  }
  report.value = next
}
watch(
  [() => props.overview, owner],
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
async function act(work) {
  busy.value = true
  error.value = ''
  try {
    await work()
    await load()
    return true
  } catch (e) {
    error.value = e.message
    return false
  } finally {
    busy.value = false
  }
}

const summary = computed(() => report.value?.summary)
const ahead = computed(() => Number(summary.value?.captured) - Number(summary.value?.fees))
const cards = computed(() =>
  (report.value?.cards || []).map((card) => {
    const rows = sortBenefits(card.benefits).map((b) => ({ ...b, status: benefitStatus(b, card) }))
    const open = expanded.value.has(card.account)
    return { ...card, coverage: feeCoverage(card), rows: open ? rows : rows.slice(0, 6), hiddenRows: open ? 0 : Math.max(0, rows.length - 6) }
  }),
)
function toggle(account) {
  const next = new Set(expanded.value)
  next.has(account) ? next.delete(account) : next.add(account)
  expanded.value = next
}

// Editing: the sheet looks the card up again after each reload, so it always shows fresh progress.
const editing = ref('')
const editorOpen = ref(false)
const target = computed(() => report.value?.cards.find((c) => c.account === editing.value) || report.value?.candidates.find((c) => c.account === editing.value))
function edit(account) {
  editing.value = account
  editorOpen.value = true
}

// Logging a use that doesn't post a statement credit.
const today = () => new Date().toISOString().slice(0, 10)
const logging = ref('')
const use = reactive({ amount: '', date: '', note: '' })
function startLog(card, b) {
  logging.value = card.account + '|' + b.id
  Object.assign(use, { amount: b.unit === 'usd' ? b.remaining : '1', date: today(), note: '' })
}
async function saveLog(card, b) {
  if (await act(() => read('cards/uses', { account: card.account, benefit: b.id, ...use }))) logging.value = ''
}

// Credits that matched nothing: picking a benefit teaches DDBY that description on that card.
const sortChoice = ref({})
const cardFor = (account) => report.value?.cards.find((c) => c.account === account)
const sortCredit = (credit, benefit) => act(() => read('cards/credit-rule', { account: credit.account, description: credit.description, benefit }, 'PUT'))
</script>

<template>
  <section class="grid min-w-0 gap-5 text-sm">
    <div class="flex flex-wrap items-end justify-between gap-4">
      <div>
        <div class="kicker">Credit card benefits</div>
        <h1 class="mt-1 text-[28px] font-bold tracking-tight">Cards</h1>
        <p class="mt-1 max-w-xl text-muted-foreground">DDBY matches statement credits from your transactions. Log anything that doesn’t post a credit, such as Uber Cash or a free night.</p>
      </div>
      <div v-if="report?.owners.length" class="inline-flex gap-0.5 rounded-lg border-2 border-edge bg-muted p-0.5" role="group" aria-label="Owner">
        <button
          v-for="o in ['', ...report.owners]"
          :key="o"
          type="button"
          :aria-pressed="owner === o"
          class="inline-flex h-8 items-center rounded-md px-3 text-[13px] font-bold whitespace-nowrap text-muted-foreground transition-colors hover:text-foreground aria-pressed:bg-card aria-pressed:text-foreground aria-pressed:shadow-[0_0_0_1.5px_var(--edge)]"
          @click="owner = o"
        >
          {{ o || 'All' }}
        </button>
      </div>
    </div>

    <Alert v-if="error" variant="destructive"><CircleAlert /><AlertDescription>{{ error }}</AlertDescription></Alert>
    <p v-if="loading">Loading cards…</p>

    <template v-else-if="report">
      <Card v-if="!report.cards.length && !owner" class="gap-3 p-6">
        <h2 class="text-lg font-bold">Track your card benefits</h2>
        <p class="max-w-2xl text-muted-foreground">
          Pick the product for each credit card below. DDBY then matches its statement credits, shows what’s left in each period and compares the value you get with the annual fee.
          <template v-if="!report.candidates.length"> Mark an account as a credit card on the Accounts page first.</template>
        </p>
      </Card>

      <div v-if="report.cards.length" class="grid gap-3.5 sm:grid-cols-3">
        <div class="rounded-xl border-2 border-edge bg-[#201d2b] p-4 text-[#f7f5ec] shadow-brutal-primary">
          <div class="kicker !text-[#b2afbd]">Captured in {{ summary.year }}</div>
          <div class="mt-1 font-heading text-3xl font-bold tracking-tight">{{ dollars(summary.captured) }}</div>
          <div class="text-[13px] text-lime">{{ ahead >= 0 ? `${dollars(ahead)} more than you pay in fees` : `${dollars(-ahead)} short of your fees` }}</div>
        </div>
        <div class="rounded-xl border-2 border-edge bg-card p-4 shadow-brutal">
          <div class="kicker">Annual fees</div>
          <div class="mt-1 font-heading text-3xl font-bold tracking-tight">{{ dollars(summary.fees) }}</div>
          <div class="text-[13px] text-muted-foreground">{{ report.cards.length }} {{ report.cards.length === 1 ? 'card' : 'cards' }} with tracked benefits</div>
        </div>
        <div class="rounded-xl border-2 border-edge bg-warning p-4 text-warning-ink shadow-brutal">
          <template v-if="summary.resetsAt">
            <div class="kicker !text-warning-ink">Use by {{ useBy(summary.resetsAt) }} · {{ daysLeft(summary.resetsAt) }} days</div>
            <div class="mt-1 font-heading text-3xl font-bold tracking-tight">{{ dollars(summary.remaining) }}</div>
            <div class="text-[13px]">{{ summary.unused ? `${summary.unused} ${summary.unused === 1 ? 'credit' : 'credits'} still unused this period` : 'Everything resetting next is used' }}</div>
          </template>
          <template v-else>
            <div class="kicker !text-warning-ink">Next reset</div>
            <div class="mt-1 font-heading text-3xl font-bold tracking-tight">—</div>
          </template>
        </div>
      </div>

      <details v-if="report.unsorted.length" class="rounded-xl border-[1.5px] border-violet/40 bg-violet-soft px-4 py-3 text-violet-ink">
        <summary class="cursor-pointer text-[13px]">
          <b>{{ report.unsorted.length }} {{ report.unsorted.length === 1 ? 'credit needs' : 'credits need' }} a benefit.</b>
          They posted to your cards but didn’t match anything in the catalog.
        </summary>
        <div class="mt-3 grid gap-2">
          <div v-for="credit in report.unsorted" :key="credit.account + credit.id" class="flex flex-wrap items-center gap-3 rounded-lg border-2 border-edge bg-card p-3 text-foreground">
            <div class="min-w-0 flex-1">
              <div class="font-mono text-[13px]">{{ credit.description }}</div>
              <div class="text-xs text-muted-foreground">{{ credit.cardName }} · {{ date(credit.posted) }} · <b class="text-positive">+{{ dollars(credit.amount) }}</b></div>
            </div>
            <select v-model="sortChoice[credit.account + credit.id]" class="h-9 rounded-md border-2 border-edge bg-card px-2" :aria-label="`Benefit for ${credit.description}`">
              <option :value="undefined" disabled>Choose a benefit</option>
              <option v-for="b in cardFor(credit.account)?.benefits" :key="b.id" :value="b.id">{{ b.name }}</option>
            </select>
            <Button size="sm" variant="outline" :disabled="busy || !sortChoice[credit.account + credit.id]" @click="sortCredit(credit, sortChoice[credit.account + credit.id])">Assign</Button>
            <Button size="sm" variant="ghost" :disabled="busy" @click="sortCredit(credit, '')">Not a benefit</Button>
          </div>
          <p class="text-xs">DDBY remembers the description for that card, so later credits with the same text match too.</p>
        </div>
      </details>

      <div class="grid items-start gap-5 xl:grid-cols-2">
        <Card v-for="card in cards" :key="card.account" class="gap-0 overflow-hidden py-0">
          <div class="flex items-center gap-3.5 px-5 pt-4 pb-3">
            <div class="grid h-9 w-14 flex-none place-items-center rounded-md border-2 border-edge bg-muted" aria-hidden="true"><CreditCard class="size-5 text-muted-foreground" /></div>
            <div class="min-w-0 flex-1">
              <h2 class="flex flex-wrap items-center gap-2 text-lg font-bold">
                {{ card.productName }} <span class="font-mono text-xs font-medium tracking-normal text-muted-foreground">{{ cardLabel(card) }}</span>
              </h2>
              <div class="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                <Badge v-if="card.owner" variant="violet">{{ card.owner }}</Badge>
                <span>{{ dollars(card.fee, card.currency) }} fee</span>
              </div>
            </div>
            <Button variant="outline" size="sm" :disabled="busy" @click="edit(card.account)"><Pencil /> Edit<span class="sr-only"> {{ card.productName }} {{ cardLabel(card) }}</span></Button>
          </div>
          <div class="px-5 pb-3.5">
            <div class="mb-1 flex justify-between text-xs">
              <b>{{ dollars(card.captured, card.currency) }} captured in {{ summary.year }}</b><span class="text-muted-foreground">{{ card.coverage.label }}</span>
            </div>
            <div class="h-2 overflow-hidden rounded-full border border-border bg-muted">
              <div class="h-full" :class="card.coverage.covered ? 'bg-lime' : 'bg-violet'" :style="{ width: card.coverage.pct + '%' }" />
            </div>
          </div>

          <p v-if="!card.rows.length" class="border-t border-border px-5 py-3 text-muted-foreground">No tracked benefits. Select Edit to add one.</p>
          <div v-for="b in card.rows" :key="b.id" class="border-t border-border px-5 py-2.5">
            <div class="grid grid-cols-[minmax(0,1fr)_7rem] items-center gap-3.5 sm:grid-cols-[minmax(0,1fr)_9rem_5.5rem]">
              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-1.5 font-bold">
                  {{ b.name }} <Badge variant="secondary" class="font-medium">{{ periodLabel(b) }}</Badge>
                </div>
                <div class="text-xs" :class="b.status.urgent ? 'text-pink-ink' : 'text-muted-foreground'">{{ b.status.note }}</div>
              </div>
              <div>
                <div class="mb-1 flex justify-between gap-1 text-xs">
                  <b>{{ amountText(b, b.used, card.currency) }}</b><span class="text-muted-foreground">of {{ amountText(b, b.amount, card.currency) }}</span>
                </div>
                <div class="h-2 overflow-hidden rounded-full border border-border bg-muted">
                  <div class="h-full" :class="b.status.done ? 'bg-lime' : b.status.urgent ? 'bg-pink-ink' : 'bg-violet'" :style="{ width: b.status.pct + '%' }" />
                </div>
              </div>
              <div class="col-span-2 sm:col-span-1 sm:text-right">
                <Badge v-if="b.status.done" variant="lime">Used</Badge>
                <Button v-else variant="outline" size="xs" :disabled="busy" @click="logging === card.account + '|' + b.id ? (logging = '') : startLog(card, b)"><Plus /> Log use</Button>
              </div>
            </div>
            <form v-if="logging === card.account + '|' + b.id" class="mt-2.5 flex flex-wrap items-end gap-2 rounded-lg bg-muted p-3" @submit.prevent="saveLog(card, b)">
              <label class="grid gap-1 text-xs font-bold">{{ b.unit === 'usd' ? 'Amount' : 'Nights' }}<Input v-model="use.amount" class="h-8 w-24" inputmode="decimal" required /></label>
              <label class="grid gap-1 text-xs font-bold">Date<Input v-model="use.date" class="h-8 w-40" type="date" :max="today()" required /></label>
              <label class="grid min-w-40 flex-1 gap-1 text-xs font-bold">Note <Input v-model="use.note" class="h-8" maxlength="200" placeholder="Optional" /></label>
              <Button size="sm" type="submit" :disabled="busy">Save</Button>
              <Button size="sm" type="button" variant="ghost" @click="logging = ''">Cancel</Button>
            </form>
          </div>
          <button v-if="card.hiddenRows || expanded.has(card.account)" type="button" class="border-t border-border px-5 py-2.5 text-left text-xs font-bold text-violet-ink underline dark:text-violet" @click="toggle(card.account)">
            {{ card.hiddenRows ? `Show ${card.hiddenRows} more ${card.hiddenRows === 1 ? 'benefit' : 'benefits'}` : 'Show fewer' }}
          </button>
        </Card>
      </div>

      <p v-if="owner && !report.cards.length" class="text-muted-foreground">No cards belong to {{ owner }}.</p>

      <Card v-if="report.candidates.length && !owner" class="gap-3 p-5">
        <div>
          <h2 class="text-base font-bold">Not tracked yet</h2>
          <p class="text-xs text-muted-foreground">Credit card accounts without a card product. Pick one to see their benefits.</p>
        </div>
        <div v-for="c in report.candidates" :key="c.account" class="flex flex-wrap items-center gap-3 border-t border-border pt-3">
          <div class="min-w-0 flex-1">
            <div class="font-bold">{{ c.name }}</div>
            <div class="text-xs text-muted-foreground">{{ c.institution }}<template v-if="c.suggested"> · looks like {{ report.products.find((p) => p.id === c.suggested)?.name }}</template></div>
          </div>
          <Button variant="outline" size="sm" :disabled="busy" @click="edit(c.account)">Set up</Button>
        </div>
      </Card>

      <CardEditor v-model:open="editorOpen" :target="target" :products="report.products" :periods="report.periods" @changed="load().catch((e) => (error = e.message))" />
    </template>
  </section>
</template>
