<script setup>
import CategoryInput from '@/components/CategoryInput.vue'
import { computed, ref, watch, onBeforeUnmount } from 'vue'
import { toast } from 'vue-sonner'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { date, amount } from '../format.js'
import { read } from '../workspace.js'

const props = defineProps({ data: Object, audit: Boolean, destination: String, refresh: Function })
const emit = defineEmits(['busy'])
const drafts = ref({})
const search = ref('')
const month = ref('')
const filter = ref('')
const limit = ref(12)
const error = ref('')
const editing = ref(new Set())
const busy = ref(false)
const progress = ref('')
let controller
onBeforeUnmount(() => controller?.abort())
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
watch(
  () => props.data,
  (data) => {
    for (const item of data.items) {
      const previous = draft(item)
      if (previous?.edited && (previous.rule || previous.source !== 'AI estimate' || !learned(item))) continue
      drafts.value[key(item)] = {
        category: item.category,
        confidence: item.confidence,
        source: item.editedRule
          ? 'Edited rule'
          : item.approvals
            ? item.approvals + (item.approvals === 1 ? ' matching approval' : ' matching approvals')
            : '',
        phrase: item.description,
        rule: false,
      }
    }
  },
  { immediate: true },
)
watch(
  () => props.audit,
  () => {
    filter.value = ''
    search.value = ''
    month.value = ''
    error.value = ''
  },
)
watch([filter, search, month], () => {
  limit.value = 12
  editing.value.clear()
})
const filtered = computed(() => {
  const query = search.value.trim().toLowerCase()
  return props.data.items.filter((i) => {
    if (editing.value.has(key(i))) return true
    if (month.value && new Date(i.posted * 1000).toISOString().slice(0, 7) !== month.value) return false
    if (
      query &&
      ![i.description, i.name, i.category, draft(i).category].some((v) => v.toLowerCase().includes(query))
    )
      return false
    if (filter.value === 'Automatic') return i.source === 'Automatic'
    if (filter.value === 'Changed') return draft(i).category !== i.category
    if (filter.value === 'None') return !draft(i).category
    return !filter.value || draft(i).confidence === filter.value
  })
})
const high = computed(() => filtered.value.filter((i) => draft(i).confidence === 'High' && !draft(i).rule))
const eligible = computed(() => filtered.value.filter((i) => i.merchant && !learned(i) && !draft(i).edited))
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
    progress.value = ''
  }
}
function markEdited(i) {
  editing.value.add(key(i))
  Object.assign(draft(i), { source: 'Your choice', confidence: '', edited: true })
}
function suggest(single) {
  const items = single ? [single] : eligible.value
  const groups = new Map()
  for (const item of items) {
    if (!groups.has(item.merchant)) groups.set(item.merchant, [])
    groups.get(item.merchant).push(item)
  }
  const names = [...groups.keys()]
  const provider = props.data.aiProvider
  if (
    !single &&
    !confirm(
      'Send ' +
        names.length +
        ' distinct merchant names to ' +
        props.destination +
        ' in ' +
        Math.ceil(names.length / 12) +
        ' requests? This may use plan allowance or API credits. Suggestions stay unsaved until you approve them.',
    )
  )
    return
  return run(async () => {
    controller = new AbortController()
    for (let offset = 0; offset < names.length; offset += 12) {
      progress.value = offset + ' of ' + names.length + ' merchants reviewed'
      const merchants = names.slice(offset, offset + 12)
      const results = await read('assistant', { merchants, provider }, 'POST', controller.signal)
      results.forEach((result, index) => {
        for (const item of groups.get(merchants[index])) {
          Object.assign(draft(item), {
            category: result.category,
            confidence: result.confidence,
            source: 'AI estimate',
            edited: true,
          })
        }
      })
    }
    toast.success('Suggestions ready for review.')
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
</script>

<template>
  <Card class="min-w-0 gap-4 p-4 sm:p-5">
    <div class="flex flex-wrap items-center justify-between gap-2">
      <h2 class="text-lg font-bold tracking-tight">
        {{ audit ? 'Category audit' : 'Uncategorized transactions' }} · {{ filtered.length }}
      </h2>
      <RouterLink class="text-xs font-semibold underline" to="/settings">Sync settings</RouterLink>
    </div>
    <p v-if="audit" class="text-muted-foreground">
      Compare posted categories with AI estimates. Approving a change affects only that transaction. Review splits
      and paired transfers in <RouterLink class="underline" to="/transactions">Transactions</RouterLink>.
    </p>
    <details v-else class="text-xs text-muted-foreground">
      <summary class="cursor-pointer font-semibold">How confidence works</summary>
      <p class="mt-2">
        Three or more consistent approvals for the same merchant, currency and direction give a high-confidence
        match, including transfers. Other and non-transfer categories on payment-like descriptions stay at Medium.
        AI skips high-confidence local matches in the Inbox. AI confidence is an estimate.
      </p>
    </details>
    <div class="grid min-w-0 gap-2 sm:grid-cols-[minmax(0,1fr)_auto_auto]">
      <Input
        v-model="search"
        type="search"
        placeholder="Merchant, account or category"
        aria-label="Search transactions"
        :disabled="busy"
      />
      <Input v-model="month" type="month" aria-label="Transaction month" :disabled="busy" class="min-w-0" />
      <select
        v-model="filter"
        aria-label="Filter suggestions"
        :disabled="busy"
        class="min-w-0 rounded-md border-2 border-input bg-card px-2 py-1.5"
      >
        <option value="">All results</option>
        <option v-if="audit" value="Automatic">Automatic only</option>
        <option v-if="audit" value="Changed">Proposed changes</option>
        <option v-else value="None">No suggestion</option>
        <option v-for="level in ['High', 'Medium', 'Low']" :key="level" :value="level">
          {{ level }} confidence
        </option>
      </select>
    </div>
    <div class="flex flex-wrap items-center gap-2">
      <Button v-if="data.ai" variant="outline" :disabled="busy || !eligible.length" @click="suggest()"
        >AI suggest all ({{ eligible.length }})</Button
      >
      <RouterLink v-else to="/settings" class="underline">Set up AI suggestions</RouterLink>
      <Button v-if="!audit" :disabled="busy || !high.length" @click="approve()"
        >Approve high confidence ({{ Math.min(high.length, 5000) }})</Button
      >
    </div>
    <p v-if="data.ai" class="text-xs text-muted-foreground">
      Only merchant names go to {{ destination }}. Suggest all skips edits and prior estimates. Leaving Review
      clears unsaved suggestions.
    </p>
    <div v-if="progress" role="status">
      {{ progress }} <Button variant="ghost" @click="controller.abort()">Stop</Button>
    </div>
    <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
    <p v-if="!filtered.length">
      {{
        data.items.length
          ? 'No matching transactions.'
          : audit
            ? 'No categorized transactions yet.'
            : "You're all caught up."
      }}
    </p>
    <form
      v-for="item in filtered.slice(0, limit)"
      :key="key(item)"
      @submit.prevent="approve(item)"
      class="grid min-w-0 gap-2 border-t pt-4"
    >
      <div class="flex flex-wrap justify-between gap-1">
        <strong class="break-all">{{ item.merchant || item.description }}</strong><strong
          >{{ amount(item.amount, item.currency) }} {{ item.currency }}</strong
        >
      </div>
      <p class="break-words text-xs text-muted-foreground">
        {{ date(item.posted) }} · {{ item.name }} · {{ item.description }}
      </p>
      <div class="flex flex-wrap items-center gap-2 text-xs">
        <strong v-if="audit" class="break-all">{{ item.source }} · {{ item.category }}</strong>
        <span
          v-if="draft(item).confidence"
          class="rounded-md px-2 py-1 font-semibold"
          :class="draft(item).confidence === 'High' ? 'bg-lime text-[#201d2b]' : 'bg-muted'"
          >{{ draft(item).confidence }} confidence</span
        >
        <span>{{ draft(item).source }}</span>
      </div>
      <div class="grid min-w-0 grid-cols-2 gap-2 sm:flex">
        <CategoryInput
          class="col-span-2 min-w-0 flex-1"
          :disabled="busy"
          aria-label="Suggested category"
          placeholder="Choose a category"
          maxlength="80"
          :categories="data.categories"
          v-model="draft(item).category"
          @update:model-value="markEdited(item)"
          required
        />
        <Button
          type="button"
          variant="outline"
          v-if="data.ai && !learned(item)"
          :disabled="busy || !item.merchant"
          @click="suggest(item)"
          >AI suggest</Button
        >
        <Button
          type="submit"
          :disabled="
            busy ||
            !draft(item).category.trim() ||
            (draft(item).rule && !draft(item).phrase.trim()) ||
            (audit && item.source === 'Manual' && draft(item).category === item.category)
          "
          >{{ draft(item).rule ? 'Save rule' : audit ? 'Confirm' : 'Approve' }}</Button
        >
      </div>
      <label v-if="!audit" class="flex gap-2 text-xs"
        ><input type="checkbox" v-model="draft(item).rule" :disabled="busy" @change="draft(item).edited = true" />
        Make a rule for all descriptions containing a phrase</label
      >
      <Input
        v-if="draft(item).rule"
        v-model="draft(item).phrase"
        :disabled="busy"
        maxlength="240"
        aria-label="Merchant phrase"
        required
      />
    </form>
    <Button v-if="filtered.length > limit" variant="outline" @click="limit += 12">Show more</Button>
  </Card>
</template>
