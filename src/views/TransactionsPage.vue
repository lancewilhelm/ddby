<script setup>
import MerchantRules from '../components/MerchantRules.vue'
import LearnedCategories from '../components/LearnedCategories.vue'
import ReviewTable from '../components/ReviewTable.vue'
import CategoryInput from '@/components/CategoryInput.vue'
import { computed, ref, watch } from 'vue'
import {
  ArrowDownLeft,
  ArrowUpRight,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Flag,
  Search,
  SlidersHorizontal,
  X,
} from '@lucide/vue'
import { useRoute, useRouter } from 'vue-router'
import { watchTransactions } from '../transactions.js'
import { uncategorized } from '../categories.js'
import CategoryEditor from '../components/CategoryEditor.vue'
import NoteEditor from '../components/NoteEditor.vue'
import { date, amount, money } from '../format.js'
import { suggestTick, syncSuggest } from '../review-suggest.js'
import { read } from '../workspace.js'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'

const props = defineProps({ overview: { type: Object, required: true } })
const emit = defineEmits(['error'])
const transactions = ref([])
const count = ref(0)
const offset = ref(0)
const search = ref('')
const account = ref('')
const route = useRoute()
const router = useRouter()
const query = route.query
const VIEWS = ['all', 'review', 'flagged']
const view = ref(VIEWS.includes(query.view) ? query.view : 'all')
const direction = ref(query.direction || '')
const currency = ref(query.currency || '')
const month = ref(query.month || '')
const category = ref(query.category || '')
const merchantRules = ref(null)
const learnedCategories = ref(null)
const categories = ref([])

// Review state: the inbox of uncategorized rows, or an audit of saved ones.
const review = ref(null)
const audit = ref(false)
const confidence = ref('')
const inboxCount = ref(0)
const reviewBusy = ref(false)
const destination = computed(
  () =>
    ({
      chatgpt: 'ChatGPT using your plan',
      claude: 'the Claude API',
      openai: 'the OpenAI API',
      ollama: 'local Ollama',
    })[review.value?.aiProvider] || 'the server-configured model',
)
const alerts = computed(() => {
  const byRow = new Map()
  for (const alert of review.value?.alerts || []) {
    const key = `${alert.accountKey}|${alert.id}`
    byRow.set(key, [...(byRow.get(key) || []), alert])
  }
  return byRow
})
const alertsFor = (item) => alerts.value.get(`${item.account_key}|${item.id}`) || []
const alertLabel = (a) =>
  a.kind === 'Recurring price change'
    ? `Price was ${money(a.previous, a.currency)}`
    : a.kind === 'Unusual spending'
      ? `Usually ${money(a.previous, a.currency)}`
      : a.kind

const activeFilters = computed(
  () =>
    [account.value, direction.value, month.value, currency.value, view.value === 'review' ? '' : category.value]
      .filter(Boolean).length + (view.value === 'review' ? Number(audit.value) + Number(Boolean(confidence.value)) : 0),
)
// Reka's Select can't use '' as an item value, so 'all' stands in for "no filter".
const ALL = 'all'
const allAware = (source) =>
  computed({
    get: () => source.value || ALL,
    set: (value) => {
      source.value = value === ALL ? '' : value
    },
  })
const accountChoice = allAware(account)
const directionChoice = allAware(direction)
const confidenceChoice = allAware(confidence)
const reviewChoice = computed({
  get: () => (audit.value ? 'audit' : 'inbox'),
  set: (value) => {
    audit.value = value === 'audit'
  },
})
const confidenceOptions = computed(() =>
  audit.value
    ? [
        ['Changed', 'Proposed changes'],
        ['Automatic', 'Automatic only'],
      ]
    : [['None', 'No suggestion']],
)
const reviewFilters = computed(() => ({
  search: search.value,
  month: month.value,
  account: account.value,
  currency: currency.value,
  direction: direction.value,
  confidence: confidence.value,
}))
const incoming = (item) => Number(item.amount) > 0
const sourceLabel = (item) => (item.source === 'Unmatched' ? '' : item.source)
const params = computed(
  () =>
    new URLSearchParams({
      search: search.value,
      account: account.value,
      direction: direction.value,
      month: month.value,
      currency: currency.value.toUpperCase(),
      category: category.value,
      ...(view.value === 'flagged' ? { view: 'flagged' } : {}),
    }),
)
async function loadTransactions(signal) {
  if (view.value === 'review') return
  try {
    const response = await fetch(`/api/transactions?${params.value}&offset=${offset.value}`, { signal })
    const result = await response.json()
    if (!response.ok) throw new Error(result.error || 'Something went wrong.')
    if (!signal.aborted) {
      categories.value = result.categories
      transactions.value = result.transactions
      count.value = result.count
    }
  } catch (error) {
    if (!signal.aborted) emit('error', error.message)
  }
}
const refresh = watchTransactions(
  [search, account, direction, month, currency, category, view],
  offset,
  () => props.overview,
  loadTransactions,
)
let version = 0
async function loadReview() {
  const request = ++version
  const auditing = audit.value
  try {
    const result = await read(auditing ? 'review?audit=1' : 'review')
    if (request !== version) return
    if (result.suggest) syncSuggest(result.suggest)
    if (!auditing) inboxCount.value = result.items.length
    if (!categories.value.length) categories.value = result.categories
    review.value = { ...result, audit: auditing }
  } catch (e) {
    emit('error', e.message)
  }
}
watch(() => props.overview, loadReview, { immediate: true })
watch(suggestTick, loadReview)
watch(audit, () => {
  confidence.value = ''
  loadReview()
})
watch(view, (next) => {
  router.replace({ query: { ...route.query, view: next === 'all' ? undefined : next } })
  if (next !== 'review' && audit.value) audit.value = false
})

function clearFilters() {
  search.value = ''
  account.value = ''
  direction.value = ''
  month.value = ''
  currency.value = ''
  category.value = ''
  confidence.value = ''
  audit.value = false
}
async function save(edit) {
  try {
    const res = await fetch(edit.parts ? '/api/split' : '/api/category', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(edit),
    })
    if (!res.ok) throw new Error((await res.json()).error)
    if (edit.pattern) await merchantRules.value.reload()
    changed()
  } catch (e) {
    emit('error', e.message)
  }
}
async function saveNote(edit) {
  try {
    const res = await fetch('/api/note', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(edit),
    })
    if (!res.ok) throw new Error((await res.json()).error)
    for (const row of transactions.value) {
      if (row.account_key === edit.account && row.id === edit.id) row.note = edit.note
    }
    // A new note discards that transaction's AI estimate, so Review needs fresh data.
    loadReview()
  } catch (e) {
    emit('error', e.message)
  }
}
function changed() {
  if (offset.value) offset.value = 0
  else refresh()
  loadReview()
}
async function reviewed() {
  await Promise.all([loadReview(), merchantRules.value?.reload(), learnedCategories.value?.reload()])
}
const views = computed(() => [
  { value: 'all', label: 'All' },
  { value: 'review', label: 'Needs review', count: inboxCount.value, variant: inboxCount.value ? 'lime' : 'secondary' },
  { value: 'flagged', label: 'Flagged', count: alerts.value.size, variant: alerts.value.size ? 'destructive' : 'secondary' },
])
</script>

<template>
  <section class="space-y-5">
    <div>
      <div class="kicker">The receipts</div>
      <h1 class="mt-1.5 flex items-center gap-2 text-[28px] font-bold tracking-[-0.04em]">
        Transactions <Badge variant="violet">{{ overview.transactionCount.toLocaleString() }}</Badge>
      </h1>
      <p class="mt-1 text-sm text-muted-foreground">Each split appears as a separate row. The total above counts original transactions.</p>
    </div>

    <div class="flex flex-wrap items-start justify-between gap-x-6 gap-y-3 text-sm">
      <MerchantRules ref="merchantRules" :categories="categories" @changed="changed" @error="emit('error', $event)" />
      <LearnedCategories ref="learnedCategories" :categories="categories" @changed="loadReview" />
      <a class="font-semibold underline" :href="`/api/transactions.csv?${params}`">Export CSV</a>
    </div>
    <Card class="gap-0 overflow-hidden py-0">
      <div class="flex flex-wrap items-center justify-between gap-3 p-4">
        <div class="relative min-w-0 flex-1 basis-56 sm:max-w-xs">
          <Search class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input v-model="search" placeholder="Search transactions and notes" aria-label="Search transactions and notes" class="px-9" />
          <Button
            v-if="search"
            variant="ghost"
            size="icon-xs"
            class="absolute top-1/2 right-2 -translate-y-1/2"
            aria-label="Clear search"
            @click="search = ''"
            ><X
          /></Button>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <div class="inline-flex gap-0.5 rounded-lg border-2 border-edge bg-muted p-0.5" role="group" aria-label="View">
            <button
              v-for="option in views"
              :key="option.value"
              type="button"
              :aria-pressed="view === option.value"
              :disabled="reviewBusy"
              class="inline-flex h-8 items-center gap-1.5 rounded-md px-2.5 text-[13px] font-bold whitespace-nowrap text-muted-foreground transition-colors hover:text-foreground disabled:opacity-50 aria-pressed:bg-card aria-pressed:text-foreground aria-pressed:shadow-[0_0_0_1.5px_var(--edge)]"
              @click="view = option.value"
            >
              {{ option.label }}
              <Badge v-if="option.count !== undefined" :variant="option.variant" class="min-w-5 rounded-full px-1">{{
                option.count.toLocaleString()
              }}</Badge>
            </button>
          </div>

          <Popover>
            <PopoverTrigger as-child>
              <Button variant="outline">
                <SlidersHorizontal /> Filters
                <Badge v-if="activeFilters" variant="lime" class="min-w-5 rounded-full px-1">{{ activeFilters }}</Badge>
                <ChevronDown class="opacity-60" />
              </Button>
            </PopoverTrigger>
            <PopoverContent align="end" class="grid w-80 gap-4">
              <template v-if="view === 'review'">
                <div class="grid gap-1.5">
                  <Label for="filter-review">Review</Label>
                  <Select v-model="reviewChoice" :disabled="reviewBusy">
                    <SelectTrigger id="filter-review" class="w-full"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem value="inbox">Uncategorized transactions</SelectItem>
                      <SelectItem value="audit">Audit saved categories</SelectItem>
                    </SelectContent>
                  </Select>
                </div>
                <div class="grid gap-1.5">
                  <Label for="filter-confidence">Suggestions</Label>
                  <Select v-model="confidenceChoice">
                    <SelectTrigger id="filter-confidence" class="w-full"><SelectValue /></SelectTrigger>
                    <SelectContent>
                      <SelectItem :value="ALL">All suggestions</SelectItem>
                      <SelectItem v-for="[value, label] in confidenceOptions" :key="value" :value="value">{{
                        label
                      }}</SelectItem>
                      <SelectItem v-for="level in ['High', 'Medium', 'Low']" :key="level" :value="level"
                        >{{ level }} confidence</SelectItem
                      >
                    </SelectContent>
                  </Select>
                </div>
              </template>
              <div class="grid gap-1.5">
                <Label for="filter-account">Account</Label>
                <Select v-model="accountChoice">
                  <SelectTrigger id="filter-account" class="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem :value="ALL">All accounts</SelectItem>
                    <SelectItem v-for="item in overview.accounts" :key="item.key" :value="item.key"
                      >{{ item.name }}<template v-if="item.institution"> · {{ item.institution }}</template></SelectItem
                    >
                  </SelectContent>
                </Select>
              </div>
              <div class="grid gap-1.5">
                <Label for="filter-direction">Type</Label>
                <Select v-model="directionChoice">
                  <SelectTrigger id="filter-direction" class="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent>
                    <SelectItem :value="ALL">All transactions</SelectItem>
                    <SelectItem value="in">Money in</SelectItem>
                    <SelectItem value="out">Money out</SelectItem>
                    <SelectItem value="spending">Posted spending</SelectItem>
                  </SelectContent>
                </Select>
              </div>
              <div class="grid gap-1.5">
                <Label for="filter-currency">Currency</Label>
                <Input id="filter-currency" v-model="currency" maxlength="3" placeholder="All currencies" />
                <template v-if="view !== 'review'">
                  <Label for="filter-category">Category</Label>
                  <CategoryInput id="filter-category" v-model="category" filter :categories="['Uncategorized', ...categories]" placeholder="All categories" />
                </template>
                <Label for="filter-month">Month</Label>
                <Input id="filter-month" v-model="month" type="month" />
              </div>
              <Button variant="link" size="sm" class="justify-self-start px-0" :disabled="!activeFilters" @click="clearFilters"
                >Clear filters</Button
              >
            </PopoverContent>
          </Popover>
        </div>
      </div>

      <KeepAlive>
        <ReviewTable
          v-if="view === 'review' && review"
          :data="review"
          :audit="review.audit"
          :filters="reviewFilters"
          :destination="destination"
          :refresh="reviewed"
          @busy="reviewBusy = $event"
        />
      </KeepAlive>

      <template v-if="view !== 'review'">
        <p
          v-if="view === 'flagged'"
          class="border-t border-border bg-muted/60 px-5 py-3 text-[13px] text-muted-foreground"
        >
          DDBY flags equal charges within 24 hours, changes in recurring prices, and purchases at least twice the
          median of 3–9 prior charges from the same merchant and account.
        </p>
        <Table>
          <TableHeader>
            <TableRow class="hover:bg-transparent">
              <TableHead class="w-[34%] pl-5">Transaction</TableHead>
              <TableHead>Category</TableHead>
              <TableHead>Account</TableHead>
              <TableHead>Date</TableHead>
              <TableHead class="pr-5 text-right">Amount</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            <TableRow
              v-for="item in transactions"
              :key="`${item.account_key}-${item.id}-${item.category}`"
              :class="['group', { 'text-muted-foreground': item.pending }]"
            >
              <TableCell class="pl-5">
                <div class="flex min-w-52 items-center gap-3">
                  <span
                    :class="[
                      'grid size-9 flex-none place-items-center rounded-lg',
                      incoming(item) ? 'bg-success text-success-ink' : 'bg-violet-soft text-violet-ink',
                    ]"
                  >
                    <ArrowDownLeft v-if="incoming(item)" class="size-4" /><ArrowUpRight v-else class="size-4" />
                  </span>
                  <span class="grid gap-0.5">
                    <strong class="text-[13px] whitespace-normal">{{ item.description }}</strong>
                    <small class="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
                      <Badge v-if="item.pending" variant="warning" class="px-1.5 py-0 text-[10px]">Pending</Badge>
                      {{ incoming(item) ? 'Money in' : 'Money out' }}
                      <Badge
                        v-for="alert in alertsFor(item)"
                        :key="alert.kind"
                        variant="destructive"
                        class="px-1.5 py-0 text-[10px]"
                        :title="alert.kind"
                        ><Flag />{{ alertLabel(alert) }}</Badge
                      >
                    </small>
                    <small v-if="item.merchant !== item.description.toUpperCase()" class="text-xs">{{ item.merchant }}</small>
                    <NoteEditor v-if="!item.pending" :item="item" @save="saveNote" />
                  </span>
                </div>
              </TableCell>
              <TableCell>
                <div class="grid min-w-36 justify-items-start gap-1">
                  <CategoryEditor :categories="categories" :item="item" @save="save" />
                  <Button
                    v-if="uncategorized(item.category) && !item.pending"
                    variant="link"
                    size="sm"
                    class="h-auto px-0 text-[11px]"
                    @click="view = 'review'"
                    >Review</Button
                  >
                  <small v-else-if="sourceLabel(item)" class="text-[11px] text-muted-foreground">{{
                    sourceLabel(item)
                  }}</small>
                </div>
              </TableCell>
              <TableCell>
                <span class="text-[13px] text-muted-foreground">{{ item.account_name }}</span>
                <small class="block text-[11px] text-muted-foreground/80">{{ item.institution }}</small>
              </TableCell>
              <TableCell class="text-[13px] whitespace-nowrap text-muted-foreground">{{ date(item.posted) }}</TableCell>
              <TableCell
                :class="[
                  'pr-5 text-right text-[13px] font-bold',
                  { 'text-positive': incoming(item) && !item.pending, 'text-muted-foreground italic': item.pending },
                ]"
                :title="item.pending ? 'Pending: the amount may change when it posts' : undefined"
                >{{ amount(item.amount, item.currency) }}</TableCell
              >
            </TableRow>
          </TableBody>
        </Table>

        <div v-if="!transactions.length" class="flex flex-col items-center px-4 py-10 text-center text-muted-foreground">
          <Search class="size-5" />
          <strong class="mt-3 text-sm text-foreground">{{
            view === 'flagged'
              ? 'No unusual payments found'
              : overview.transactionCount
                ? 'No transactions found'
                : 'No moves on the books yet'
          }}</strong>
          <p class="mt-1.5 text-xs">
            {{
              view === 'flagged'
                ? 'Duplicate charges, recurring price changes and unusual spending show up here.'
                : overview.transactionCount
                ? 'Try a different search or adjust your filters.'
                : 'Sync your accounts to start exploring your activity.'
            }}
          </p>
          <Button v-if="overview.transactionCount && view !== 'flagged'" variant="link" size="sm" @click="clearFilters"
            >Clear filters</Button
          >
        </div>

        <div
          class="flex items-center justify-between border-t border-border px-5 py-3.5 font-mono text-[11px] text-muted-foreground"
        >
          <span>{{
            count
              ? `Showing ${offset + 1}–${Math.min(offset + 50, count)} of ${count.toLocaleString()}`
              : 'No transactions to show'
          }}</span>
          <div class="flex gap-2">
            <Button
              variant="outline"
              size="icon-sm"
              :disabled="offset === 0"
              aria-label="Previous page"
              @click="offset = Math.max(0, offset - 50)"
              ><ChevronLeft
            /></Button>
            <Button
              variant="outline"
              size="icon-sm"
              :disabled="offset + 50 >= count"
              aria-label="Next page"
              @click="offset += 50"
              ><ChevronRight
            /></Button>
          </div>
        </div>
      </template>
    </Card>
  </section>
</template>
