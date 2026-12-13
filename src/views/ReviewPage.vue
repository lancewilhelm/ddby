<script setup>
import { ref, watch, computed } from 'vue'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { date, amount, money } from '../format.js'
import { read } from '../workspace.js'
const props = defineProps({ overview: Object })
const interpret = ref(false),
  source = ref('')
const data = ref(null),
  tab = ref('Inbox'),
  error = ref(''),
  question = ref(''),
  answer = ref(''),
  busy = ref(false),
  limit = ref(12)
const destination = computed(() => ({ chatgpt: 'ChatGPT using your plan', claude: 'the Claude API', openai: 'the OpenAI API', ollama: 'local Ollama' }[data.value?.aiProvider] || 'the server-configured model'))
const drafts = ref({})
const key = (item) => JSON.stringify([item.account, item.id])
const categories = computed(() => [
  ...new Set([
    'Dining',
    'Groceries',
    'Shopping',
    'Transport',
    'Income',
    'Housing',
    'Subscriptions',
    'Transfer',
    ...(data.value?.items || []).map((i) => i.category).filter(Boolean),
  ]),
])
let version = 0
async function refresh() {
  const request = ++version
  try {
    const result = await read('review')
    if (request !== version) return
    for (const item of result.items) {
      const id = key(item)
      if (!drafts.value[id] || !drafts.value[id].edited)
        drafts.value[id] = {
          category: item.category,
          source: item.category ? 'From past choices' : '',
          phrase: item.description,
          rule: false,
        }
    }
    data.value = result
  } catch (e) {
    error.value = e.message
  }
}
watch(() => props.overview, refresh, { immediate: true })
async function run(action) {
  busy.value = true
  error.value = ''
  try {
    await action()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
function approve(item) {
  return run(async () => {
    const draft = drafts.value[key(item)]
    await read(
      'category',
      {
        category: draft.category.trim(),
        ...(draft.rule ? { pattern: draft.phrase.trim() } : { account: item.account, id: item.id }),
      },
      'PUT',
    )
    await refresh()
  })
}
function markEdited(item) {
  const draft = drafts.value[key(item)]
  draft.edited = true
  draft.source = 'Your choice'
}
function suggest(item) {
  return run(async () => {
    const draft = drafts.value[key(item)]
    draft.edited = true
    draft.category = (await read('assistant', { merchant: item.merchant, provider: data.value.aiProvider })).answer
    draft.source = 'AI suggestion'
  })
}
function ask() {
  return run(async () => {
    answer.value = ''
    source.value = ''
    const result = await read('assistant', { question: question.value, interpret: interpret.value, provider: data.value.aiProvider })
    answer.value = result.answer
    source.value = result.source
  })
}
</script>
<template>
  <section class="grid min-w-0 gap-5 text-sm">
    <div>
      <div class="kicker">A closer look</div>
      <h1 class="text-[28px] font-bold tracking-tight">Review</h1>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <template v-if="data">
      <div class="flex flex-wrap gap-2">
        <Button
          v-for="t in ['Inbox', 'Alerts', 'Briefings', 'Ask DDBY']"
          :key="t"
          size="sm"
          :variant="t === tab ? 'default' : 'outline'"
          :aria-pressed="tab === t"
          @click="tab = t"
          >{{ t }} {{ t === 'Inbox' ? data.items.length : t === 'Alerts' ? data.alerts.length : '' }}</Button
        >
      </div>
      <p v-if="data.ai && data.aiProvider === 'chatgpt'" class="text-sm">Using ChatGPT plan · <a href="https://chatgpt.com/settings/usage" target="_blank" rel="noreferrer" class="underline">Manage usage</a></p>
      <Card v-if="tab === 'Inbox'" class="min-w-0 gap-4 p-5">
        <h2>Uncategorized transactions</h2>
        <p v-if="!data.items.length">You're all caught up.</p>
        <p v-else class="text-muted-foreground">
          Review each suggestion before saving. Past choices are used when your manual categories agree for a merchant.
          {{ data.ai ? `Suggest sends the normalized merchant to ${destination}.` : 'AI suggestions are off.' }}
        </p>
        <datalist id="review-categories">
          <option v-for="c in categories" :key="c">{{ c }}</option>
        </datalist>
        <form
          v-for="item in data.items.slice(0, limit)"
          :key="key(item)"
          @submit.prevent="approve(item)"
          class="grid gap-2 border-t pt-4"
        >
          <div class="flex flex-wrap justify-between gap-1">
            <strong class="break-all">{{ item.merchant }}</strong><strong
              >{{ amount(item.amount, item.currency) }} {{ item.currency }}</strong
            >
          </div>
          <p class="break-words text-xs text-muted-foreground">{{ date(item.posted) }} · {{ item.description }}</p>
          <div class="grid grid-cols-2 gap-2 sm:flex">
            <Input
              class="col-span-2 min-w-32 flex-1"
              :disabled="busy"
              aria-label="Suggested category"
              placeholder="Choose a category"
              maxlength="80"
              list="review-categories"
              v-model="drafts[key(item)].category"
              @input="markEdited(item)"
              required
            />
            <Button type="button" variant="outline" v-if="data.ai" :disabled="busy" @click="suggest(item)">Suggest</Button>
            <Button :disabled="busy || !drafts[key(item)].category.trim()">{{
              drafts[key(item)].rule ? 'Save rule' : 'Approve'
            }}</Button>
          </div>
          <small v-if="drafts[key(item)].source">{{ drafts[key(item)].source }}</small>
          <label class="flex gap-2 text-xs"
            ><input type="checkbox" v-model="drafts[key(item)].rule" @change="drafts[key(item)].edited = true" /> Make a rule
            for all descriptions containing a phrase</label
          >
          <Input
            v-if="drafts[key(item)].rule"
            v-model="drafts[key(item)].phrase"
            maxlength="240"
            aria-label="Merchant phrase"
            required
          />
        </form>
        <Button v-if="data.items.length > limit" variant="outline" @click="limit += 12">Show more</Button>
      </Card>
      <Card v-else-if="tab === 'Alerts'" class="gap-4 p-5">
        <h2>Payments worth checking</h2>
        <p class="text-muted-foreground">
          We flag equal charges within 24 hours, changes in recurring prices, and purchases at least twice the median of 3–9
          prior charges from the same merchant and account.
        </p>
        <p v-if="!data.alerts.length">No unusual payments found.</p>
        <div v-for="(a, i) in data.alerts" :key="i" class="grid gap-1 border-t pt-3">
          <strong>{{ a.kind }} · {{ a.merchant }}</strong>
          <p>{{ money(a.amount, a.currency) }} {{ a.currency }} · {{ a.account }} · {{ date(a.last) }}</p>
          <small v-if="a.kind !== 'Possible duplicate'"
            >{{ a.kind === 'Unusual spending' ? 'Prior median' : 'Previous price' }}
            {{ money(a.previous, a.currency) }}</small
          >
        </div>
      </Card>
      <template v-else-if="tab === 'Briefings'">
        <Card v-for="kind in ['weekly', 'monthly']" :key="kind" class="gap-3 p-5">
          <h2 class="capitalize">{{ kind }} briefing</h2>
          <p class="whitespace-pre-line leading-7">{{ data[kind] }}</p>
        </Card>
        <p>Completed UTC periods only. Missing imports can affect results.</p>
      </template>
      <Card v-else class="gap-4 p-5">
        <h2>Ask DDBY</h2>
        <p class="whitespace-pre-line">{{ data.weekly }}</p>
        <p>
          Ask about this month, last month, last week or a specific month such as November 2026. DDBY looks up recorded
          totals locally.
        </p>
        <label v-if="data.ai" class="flex items-start gap-2"
          ><input type="checkbox" v-model="interpret" />Include an AI interpretation. This sends your question, weekly
          summary and up to 12 monthly reports with category totals to {{ destination }}. AI can make mistakes.</label
        >
        <p v-else>AI is off. <RouterLink to="/settings" class="font-semibold underline">Manage AI in Settings</RouterLink>.</p>
        <form class="grid gap-3" @submit.prevent="ask">
          <textarea
            class="rounded-lg border-2 bg-card p-3"
            aria-label="Question"
            rows="3"
            maxlength="1000"
            required
            v-model="question"
            placeholder="What changed in my spending last month?"
          /><Button :disabled="busy || !question.trim()">{{ busy ? 'Thinking…' : 'Ask DDBY' }}</Button>
        </form>
        <div v-if="source">
          <strong>Recorded totals</strong>
          <p class="whitespace-pre-wrap">{{ source }}</p>
        </div>
        <div v-if="answer" aria-live="polite">
          <strong>{{ source ? 'AI interpretation · verify against your records' : 'Recorded totals' }}</strong>
          <p class="whitespace-pre-line break-words">{{ answer }}</p>
        </div>
      </Card>
    </template>
  </section>
</template>
<style scoped>
@reference "../style.css";
h2 {
  @apply text-lg font-bold tracking-tight;
}
</style>
