<script setup>
import { computed, onMounted, ref } from 'vue'
import {
  ArrowDownLeft,
  ArrowUpRight,
  ChevronDown,
  ChevronLeft,
  ChevronRight,
  Search,
  SlidersHorizontal,
  X,
} from '@lucide/vue'
import { useRoute } from 'vue-router'
import { watchTransactions } from '../transactions.js'
import CategoryEditor from '../components/CategoryEditor.vue'
import { date, amount } from '../format.js'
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
const query = useRoute().query
const direction = ref(query.direction || '')
const currency = ref(query.currency || '')
const month = ref(query.month || '')
const category = ref(query.category || '')
const rules = ref([])
const categories = computed(() =>
  [
    ...new Set([
      'Groceries',
      'Dining',
      'Shopping',
      'Transport',
      'Subscriptions',
      'Housing',
      'Utilities',
      'Income',
      'Transfer',
      ...rules.value.map((r) => r.category),
      ...transactions.value.map((t) => t.category),
    ]),
  ].filter((c) => c !== 'Uncategorized'),
)
const original = ref('')
function editRule(rule) {
  original.value = rule.pattern
  pattern.value = rule.pattern
  label.value = rule.category
}
function resetRule() {
  original.value = ''
  pattern.value = ''
  label.value = ''
}
const pattern = ref('')
const label = ref('')
const activeFilters = computed(
  () => [account.value, direction.value, month.value, currency.value, category.value].filter(Boolean).length,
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
const incoming = (item) => Number(item.amount) > 0
const params = computed(
  () =>
    new URLSearchParams({
      search: search.value,
      account: account.value,
      direction: direction.value,
      month: month.value,
      currency: currency.value.toUpperCase(),
      category: category.value,
    }),
)
async function loadTransactions(signal) {
  try {
    const response = await fetch(`/api/transactions?${params.value}&offset=${offset.value}`, { signal })
    const result = await response.json()
    if (!response.ok) throw new Error(result.error || 'Something went wrong.')
    if (!signal.aborted) {
      transactions.value = result.transactions
      count.value = result.count
    }
  } catch (error) {
    if (!signal.aborted) emit('error', error.message)
  }
}
const refresh = watchTransactions(
  [search, account, direction, month, currency, category],
  offset,
  () => props.overview,
  loadTransactions,
)
function clearFilters() {
  search.value = ''
  account.value = ''
  direction.value = ''
  month.value = ''
  currency.value = ''
  category.value = ''
}
async function loadRules() {
  try {
    const res = await fetch('/api/rules')
    if (!res.ok) throw new Error('Unable to load merchant rules.')
    rules.value = await res.json()
  } catch (e) {
    emit('error', e.message)
  }
}
async function save(edit) {
  try {
    const res = await fetch(edit.parts ? '/api/split' : '/api/category', {
      method: 'PUT',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(edit),
    })
    if (!res.ok) throw new Error((await res.json()).error)
    if (edit.pattern) {
      resetRule()
      await loadRules()
    }
    if (offset.value) offset.value = 0
    else refresh()
  } catch (e) {
    emit('error', e.message)
  }
}
onMounted(loadRules)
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

    <datalist id="filter-categories">
      <option value="Uncategorized" />
      <option v-for="c in categories" :key="c" :value="c" />
    </datalist>
    <datalist id="categories"><option v-for="c in categories" :key="c" :value="c" /></datalist>
    <div class="flex items-start justify-between gap-3 text-sm">
      <details class="min-w-0 flex-1">
        <summary class="cursor-pointer font-bold">Merchant rules ({{ rules.length }})</summary>
        <p class="my-3 text-muted-foreground">
          Manual choices win. Otherwise the longest matching phrase wins. Use Transfer to exclude a payment from cash flow.
        </p>
        <form
          class="grid gap-2 lg:grid-cols-[1fr_1fr_auto]"
          @submit.prevent="save({ original, pattern: pattern.trim(), category: label.trim() })"
        >
          <Input
            v-model="pattern"
            placeholder="Description contains"
            aria-label="Description contains"
            required
            maxlength="240"
          />
          <Input
            v-model="label"
            placeholder="Category"
            aria-label="Rule category"
            list="categories"
            required
            maxlength="80"
          />
          <Button :disabled="!pattern.trim() || !label.trim()">{{ original ? 'Update rule' : 'Save rule' }}</Button>
          <Button v-if="original" type="button" variant="ghost" @click="resetRule">Cancel</Button>
        </form>
        <div v-for="r in rules" :key="r.pattern" class="flex flex-wrap items-center gap-2 border-b py-2">
          <span class="flex-1 break-all">{{ r.pattern }} → {{ r.category }}</span>
          <Button variant="outline" size="sm" @click="editRule(r)">Edit</Button>
          <Button variant="ghost" size="sm" @click="save({ pattern: r.pattern, category: '' })">Remove</Button>
        </div>
      </details>
      <a class="font-semibold underline" :href="`/api/transactions.csv?${params}`">Export CSV</a>
    </div>
    <Card class="gap-0 overflow-hidden py-0">
      <div class="flex flex-wrap items-center justify-between gap-3 p-4">
        <div class="relative min-w-0 flex-1 sm:max-w-xs">
          <Search class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-muted-foreground" />
          <Input v-model="search" placeholder="Search transactions" aria-label="Search transactions" class="px-9" />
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

        <Popover>
          <PopoverTrigger as-child>
            <Button variant="outline">
              <SlidersHorizontal /> Filters
              <Badge v-if="activeFilters" variant="lime" class="min-w-5 rounded-full px-1">{{ activeFilters }}</Badge>
              <ChevronDown class="opacity-60" />
            </Button>
          </PopoverTrigger>
          <PopoverContent align="end" class="grid w-80 gap-4">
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
              <Label for="filter-category">Category</Label>
              <Input id="filter-category" v-model="category" list="filter-categories" placeholder="All categories" />
              <Label for="filter-month">Month</Label>
              <Input id="filter-month" v-model="month" type="month" />
            </div>
            <Button variant="link" size="sm" class="justify-self-start px-0" :disabled="!activeFilters" @click="clearFilters"
              >Clear filters</Button
            >
          </PopoverContent>
        </Popover>
      </div>

      <Table>
        <TableHeader>
          <TableRow class="hover:bg-transparent">
            <TableHead class="w-[40%] pl-5">Transaction</TableHead>
            <TableHead>Account</TableHead>
            <TableHead>Date</TableHead>
            <TableHead class="pr-5 text-right">Amount</TableHead>
          </TableRow>
        </TableHeader>
        <TableBody>
          <TableRow
            v-for="item in transactions"
            :key="`${item.account_key}-${item.id}-${item.category}`"
            :class="{ 'text-muted-foreground': item.pending }"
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
                  <small class="flex items-center gap-1.5 text-[11px] text-muted-foreground">
                    <Badge v-if="item.pending" variant="warning" class="px-1.5 py-0 text-[10px]">Pending</Badge>
                    {{ incoming(item) ? 'Money in' : 'Money out' }}
                  </small>
                  <small v-if="item.merchant !== item.description.toUpperCase()" class="text-xs">{{ item.merchant }}</small>
                  <CategoryEditor :item="item" @save="save" />
                </span>
              </div>
            </TableCell>
            <TableCell>
              <span class="text-[13px] text-muted-foreground">{{ item.account_name }}</span>
              <small class="block text-[11px] text-muted-foreground/80">{{ item.institution }}</small>
            </TableCell>
            <TableCell class="text-[13px] text-muted-foreground">{{ date(item.posted) }}</TableCell>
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
          overview.transactionCount ? 'No transactions found' : 'No moves on the books yet'
        }}</strong>
        <p class="mt-1.5 text-xs">
          {{
            overview.transactionCount
              ? 'Try a different search or adjust your filters.'
              : 'Sync your accounts to start exploring your activity.'
          }}
        </p>
        <Button v-if="overview.transactionCount" variant="link" size="sm" @click="clearFilters">Clear filters</Button>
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
    </Card>
  </section>
</template>
