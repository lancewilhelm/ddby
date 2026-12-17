<script setup>
import CategoryInput from '@/components/CategoryInput.vue'
import CategoryBadge from './CategoryBadge.vue'
import NoteEditor from './NoteEditor.vue'
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import { ArrowDownLeft, ArrowUpRight, Check, Sparkles } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from '@/components/ui/table'
import { date, amount } from '../format.js'
import { clearAISuggestions, startSuggest, stopSuggest, suggestState } from '../review-suggest.js'
import { read } from '../workspace.js'

const props = defineProps({
  data: Object,
  audit: Boolean,
  filters: Object,
  destination: String,
  refresh: Function,
})
const emit = defineEmits(['busy'])
const drafts = ref({})
const limit = ref(50)
const error = ref('')
const editing = ref(new Set())
const busy = ref(false)
const stopping = ref(false)
const suggesting = computed(() => suggestState.value.running)
const hasAISuggestions = computed(() => props.data.items.some((i) => Boolean(i.aiCategory)))
const progress = computed(() => {
  if (!suggestState.value.running) return ''
  const counts = `${suggestState.value.completed} of ${suggestState.value.total} reviewed`
  if (suggestState.value.audit !== props.audit) {
    return `${suggestState.value.audit ? 'Audit' : 'Inbox'} AI suggestions running: ${counts}`
  }
  return counts
})
const alertError = computed(() => error.value || (suggestState.value.audit === props.audit ? suggestState.value.error : ''))
const key = (i) =>
  JSON.stringify([
    i.account,
    i.id,
    i.source,
    i.description,
    i.amount,
    i.posted,
    i.source === 'Unmatched' ? '' : i.category,
  ])
const draft = (i) => drafts.value[key(i)]
const learned = (item) => item.source === 'Unmatched' && item.confidence === 'High'
const incoming = (item) => Number(item.amount) > 0
watch(
  () => props.data,
  (data) => {
    for (const item of data.items) {
      const previous = draft(item)
      if (previous?.edited) continue
      drafts.value[key(item)] = item.aiCategory
        ? {
            category: item.aiCategory,
            confidence: item.aiConfidence,
            source: 'AI estimate',
            phrase: item.description,
            rule: false,
            ai: true,
          }
        : {
            category: item.category,
            confidence: item.confidence,
            source: item.editedRule
              ? 'Edited rule'
              : item.approvals
                ? item.approvals + (item.approvals === 1 ? ' matching approval' : ' matching approvals')
                : '',
            phrase: item.description,
            rule: false,
            ai: false,
          }
    }
  },
  { immediate: true },
)
watch(
  () => props.audit,
  () => (error.value = ''),
)
watch(
  () => JSON.stringify(props.filters),
  () => {
    limit.value = 50
    editing.value.clear()
  },
)
const filtered = computed(() => {
  const { search, month, account, currency, direction, confidence } = props.filters
  const query = search.trim().toLowerCase()
  return props.data.items.filter((i) => {
    if (editing.value.has(key(i))) return true
    if (account && i.account !== account) return false
    if (currency && i.currency !== currency.toUpperCase()) return false
    if (direction === 'in' && !incoming(i)) return false
    if ((direction === 'out' || direction === 'spending') && incoming(i)) return false
    if (month && new Date(i.posted * 1000).toISOString().slice(0, 7) !== month) return false
    if (
      query &&
      ![i.description, i.name, i.category, draft(i).category, i.note || ''].some((v) =>
        v.toLowerCase().includes(query),
      )
    )
      return false
    if (confidence === 'Automatic') return i.source === 'Automatic'
    if (confidence === 'Changed') return draft(i).category !== i.category
    if (confidence === 'None') return !draft(i).category
    return !confidence || draft(i).confidence === confidence
  })
})
const high = computed(() => filtered.value.filter((i) => draft(i).confidence === 'High' && !draft(i).rule))
const eligible = computed(() =>
  filtered.value.filter((i) => i.merchant && !learned(i) && !draft(i).edited && !draft(i).ai),
)
async function run(fn) {
  if (busy.value) return
  busy.value = true
  emit('busy', true)
  error.value = ''
  try {
    await fn()
  } catch (e) {
    if (e.name !== 'AbortError') error.value = e.message
  } finally {
    busy.value = false
    emit('busy', false)
  }
}
function markEdited(i) {
  editing.value.add(key(i))
  Object.assign(draft(i), { source: 'Your choice', confidence: '', edited: true, ai: false })
}
async function suggest(single) {
  if (busy.value || suggesting.value) return
  const items = single ? [single] : eligible.value.slice(0, 5000)
  // Transactions that share a merchant and note get one estimate, matching the server's grouping.
  const named = items.filter((item) => item.merchant)
  const groups = new Set(named.map((item) => JSON.stringify([item.merchant, item.note || ''])))
  const notes = new Set(named.filter((item) => item.note).map((item) => item.note)).size
  if (!groups.size) return
  const provider = props.data.aiProvider
  if (
    !single &&
    !confirm(
      'Send ' +
        new Set(named.map((item) => item.merchant)).size +
        ' distinct merchant names' +
        (notes ? ` and ${notes} ${notes === 1 ? 'note' : 'notes'}` : '') +
        ' to ' +
        props.destination +
        ' in ' +
        Math.ceil(groups.size / 12) +
        ' requests? This continues in the background if you leave the page and may use plan allowance or API credits. Suggestions stay unsaved until you approve them.',
    )
  )
    return
  error.value = ''
  if (single) {
    draft(single).edited = false
    editing.value.delete(key(single))
  }
  try {
    await startSuggest({
      items: items.map((i) => ({ account: i.account, id: i.id })),
      provider,
      audit: props.audit,
    })
  } catch (e) {
    error.value = e.message
  }
}
async function stop() {
  if (stopping.value) return
  stopping.value = true
  error.value = ''
  try {
    await stopSuggest()
  } catch (e) {
    error.value = e.message
  } finally {
    stopping.value = false
  }
}
function saveNote(edit) {
  return run(async () => {
    await read('note', edit, 'PUT')
    await props.refresh()
  })
}
function clearEstimates() {
  if (busy.value || suggesting.value || !confirm('Discard unsaved AI suggestions?')) return
  return run(async () => {
    await clearAISuggestions(props.audit)
    await props.refresh()
    toast.success('AI suggestions cleared.')
  })
}
function approve(single) {
  const items = single ? [single] : high.value.slice(0, 5000)
  if (
    !single &&
    !confirm(
      'Approve ' +
        items.length +
        ' high-confidence matches across all filtered results, including rows below Show more? This saves individual categories.',
    )
  )
    return
  return run(async () => {
    if (single && draft(single).rule) {
      const d = draft(single)
      await read('category', { pattern: d.phrase.trim(), category: d.category.trim() }, 'PUT')
    } else {
      await read(
        'review/approve',
        items.map((i) => ({
          account: i.account,
          id: i.id,
          description: i.description,
          amount: i.amount,
          posted: i.posted,
          current: props.audit ? i.category : 'Uncategorized',
          source: i.source,
          category: draft(i).category.trim(),
        })),
        'PUT',
      )
    }
    for (const item of items) {
      draft(item).edited = false
      editing.value.delete(key(item))
    }
    await props.refresh()
    toast.success('Saved ' + items.length + ' ' + (items.length === 1 ? 'choice' : 'choices') + '.')
  })
}
const canApprove = (item) =>
  !busy.value &&
  draft(item).category.trim() &&
  !(draft(item).rule && !draft(item).phrase.trim()) &&
  !(props.audit && item.source === 'Manual' && draft(item).category === item.category)
</script>

<template>
  <div class="grid gap-3 border-t border-border bg-muted/60 px-4 py-3 text-[13px] sm:px-5">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <p v-if="audit">
        Compare saved categories with AI estimates. Approving a change affects only that transaction.
      </p>
      <p v-else>
        <strong>{{ high.length }} high-confidence {{ high.length === 1 ? 'suggestion' : 'suggestions' }}</strong>
        based on past approvals.
      </p>
      <div class="flex flex-wrap items-center gap-2">
        <Button v-if="hasAISuggestions" variant="ghost" size="sm" :disabled="busy || suggesting" @click="clearEstimates"
          >Clear AI estimates</Button
        >
        <Button
          v-if="data.ai"
          variant="outline"
          size="sm"
          :disabled="busy || suggesting || !eligible.length"
          @click="suggest()"
          ><Sparkles /> AI suggest {{ Math.min(eligible.length, 5000) }}</Button
        >
        <RouterLink v-else to="/settings" class="text-xs font-semibold underline">Set up AI suggestions</RouterLink>
        <Button v-if="!audit" size="sm" :disabled="busy || !high.length" @click="approve()"
          ><Check /> Approve {{ Math.min(high.length, 5000) }} high confidence</Button
        >
      </div>
    </div>
    <details class="text-xs text-muted-foreground">
      <summary class="w-fit cursor-pointer font-semibold">How suggestions work</summary>
      <p class="mt-2 max-w-3xl">
        Three or more consistent approvals for the same merchant, currency and direction give a high-confidence
        match, including transfers. Other and non-transfer categories on payment-like descriptions stay at Medium.
        AI skips high-confidence local matches. AI confidence is an estimate.
        <template v-if="data.ai">
          Only merchant names and your notes go to {{ destination }}. Adding or changing a note discards that
          transaction's AI estimate so that you can suggest it again with the note. Suggest all skips edits and prior estimates. Suggestions
          continue in the background if you leave the page and stay unsaved until you approve them.
        </template>
        Review splits and paired transfers from the All view.
      </p>
      <p v-if="data.ai && data.aiProvider === 'chatgpt'" class="mt-1">
        Using ChatGPT plan ·
        <a href="https://chatgpt.com/settings/usage" target="_blank" rel="noreferrer" class="underline"
          >Manage usage</a
        >
      </p>
    </details>
    <div v-if="progress" role="status" class="flex items-center gap-2">
      {{ progress }} <Button variant="ghost" size="sm" :disabled="stopping" @click="stop">Stop</Button>
    </div>
    <p v-if="alertError" role="alert" class="text-destructive">{{ alertError }}</p>
  </div>

  <Table>
    <TableHeader>
      <TableRow class="hover:bg-transparent">
        <TableHead class="w-[32%] pl-5">Transaction</TableHead>
        <TableHead>Category</TableHead>
        <TableHead class="hidden lg:table-cell">Account</TableHead>
        <TableHead class="hidden sm:table-cell">Date</TableHead>
        <TableHead class="pr-5 text-right">Amount</TableHead>
      </TableRow>
    </TableHeader>
    <TableBody>
      <TableRow v-for="item in filtered.slice(0, limit)" :key="key(item)" class="group align-top">
        <TableCell class="pl-5">
          <div class="flex min-w-44 items-center gap-3">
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
              <small class="text-[11px] text-muted-foreground">
                {{ incoming(item) ? 'Money in' : 'Money out' }}
                <span class="sm:hidden"> · {{ date(item.posted) }}</span>
              </small>
              <small v-if="item.merchant && item.merchant !== item.description.toUpperCase()" class="text-xs">{{
                item.merchant
              }}</small>
              <NoteEditor :item="item" :disabled="busy" @save="saveNote" />
            </span>
          </div>
        </TableCell>
        <TableCell>
          <div class="grid min-w-64 gap-2">
            <div v-if="audit" class="flex flex-wrap items-center gap-1.5 text-[11px] text-muted-foreground">
              Saved as <CategoryBadge :category="item.category" /> {{ item.source }}
            </div>
            <div class="flex flex-wrap items-center gap-2">
              <CategoryBadge :category="draft(item).category" icon-only />
              <CategoryInput
                class="w-44"
                :disabled="busy"
                aria-label="Category"
                placeholder="Choose a category"
                maxlength="80"
                :categories="data.categories"
                v-model="draft(item).category"
                @update:model-value="markEdited(item)"
              />
              <Button size="sm" :disabled="!canApprove(item)" @click="approve(item)"
                ><Check /> {{ draft(item).rule ? 'Save rule' : audit ? 'Confirm' : 'Approve' }}</Button
              >
            </div>
            <div class="flex flex-wrap items-center gap-2 text-[11px] text-muted-foreground">
              <span
                v-if="draft(item).confidence"
                class="rounded-[5px] px-1.5 py-0.5 font-bold"
                :class="{
                  'bg-lime text-lime-ink': draft(item).confidence === 'High',
                  'bg-warning text-warning-ink': draft(item).confidence === 'Medium',
                  'bg-muted': draft(item).confidence === 'Low',
                }"
                >{{ draft(item).confidence }}</span
              >
              <span v-if="draft(item).source">{{ draft(item).source }}</span>
              <Button
                v-if="data.ai && !learned(item)"
                variant="link"
                size="sm"
                class="h-auto px-0 text-[11px]"
                :disabled="busy || suggesting || !item.merchant"
                @click="suggest(item)"
                ><Sparkles class="size-3" /> AI suggest</Button
              >
              <label v-if="!audit" class="flex items-center gap-1.5"
                ><input
                  type="checkbox"
                  v-model="draft(item).rule"
                  :disabled="busy"
                  @change="draft(item).edited = true"
                />
                Make a rule</label
              >
            </div>
            <Input
              v-if="draft(item).rule"
              v-model="draft(item).phrase"
              :disabled="busy"
              maxlength="240"
              aria-label="Description contains"
              placeholder="Description contains"
              class="h-8 max-w-80 text-xs"
            />
          </div>
        </TableCell>
        <TableCell class="hidden text-[13px] text-muted-foreground lg:table-cell">{{ item.name }}</TableCell>
        <TableCell class="hidden text-[13px] text-muted-foreground sm:table-cell">{{ date(item.posted) }}</TableCell>
        <TableCell :class="['pr-5 text-right text-[13px] font-bold', { 'text-positive': incoming(item) }]">{{
          amount(item.amount, item.currency)
        }}</TableCell>
      </TableRow>
    </TableBody>
  </Table>

  <div v-if="!filtered.length" class="flex flex-col items-center px-4 py-10 text-center text-muted-foreground">
    <Check class="size-5" />
    <strong class="mt-3 text-sm text-foreground">{{
      data.items.length ? 'No matching transactions' : audit ? 'No categorized transactions yet' : "You're all caught up"
    }}</strong>
    <p class="mt-1.5 text-xs">
      {{
        data.items.length
          ? 'Try a different search or adjust your filters.'
          : 'New transactions without a category show up here after each sync.'
      }}
    </p>
  </div>

  <div
    class="flex items-center justify-between gap-3 border-t border-border px-5 py-3.5 font-mono text-[11px] text-muted-foreground"
  >
    <span>{{
      filtered.length
        ? `Showing ${Math.min(limit, filtered.length)} of ${filtered.length.toLocaleString()}`
        : 'Nothing to review'
    }}</span>
    <Button v-if="filtered.length > limit" variant="outline" size="sm" @click="limit += 50">Show more</Button>
  </div>
</template>
