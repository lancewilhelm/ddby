<script setup>
import { ref, watch, computed } from 'vue'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import CategoryRules from '../components/CategoryRules.vue'
import ReviewQueue from '../components/ReviewQueue.vue'
import { date, money } from '../format.js'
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
  audit = ref(false)
const destination = computed(
  () =>
    ({
      chatgpt: 'ChatGPT using your plan',
      claude: 'the Claude API',
      openai: 'the OpenAI API',
      ollama: 'local Ollama',
    })[data.value?.aiProvider] || 'the server-configured model',
)
let version = 0
async function refresh() {
  const request = ++version
  try {
    const auditing = tab.value === 'Audit'
    const result = await read(auditing ? 'review?audit=1' : 'review')
    if (request !== version) return
    audit.value = auditing
    data.value = result
  } catch (e) {
    error.value = e.message
  }
}
watch(() => props.overview, refresh, { immediate: true })
watch(tab, (next, previous) => {
  if (next === 'Audit' || previous === 'Audit') refresh()
})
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
function ask() {
  return run(async () => {
    answer.value = ''
    source.value = ''
    const result = await read('assistant', {
      question: question.value,
      interpret: interpret.value,
      provider: data.value.aiProvider,
    })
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
          v-for="t in ['Inbox', 'Audit', 'Rules', 'Alerts', 'Briefings', 'Ask DDBY']"
          :key="t"
          size="sm"
          :variant="t === tab ? 'default' : 'outline'"
          :aria-pressed="tab === t"
          :disabled="busy"
          @click="tab = t"
          >{{ t }}
          {{ t === 'Inbox' && !audit ? data.items.length : t === 'Alerts' ? data.alerts.length : '' }}</Button
        >
      </div>
      <p v-if="data.ai && data.aiProvider === 'chatgpt'" class="text-sm">
        Using ChatGPT plan ·
        <a href="https://chatgpt.com/settings/usage" target="_blank" rel="noreferrer" class="underline"
          >Manage usage</a
        >
      </p>
      <ReviewQueue
        v-show="(tab === 'Inbox' && !audit) || (tab === 'Audit' && audit)"
        :data="data"
        :audit="audit"
        :refresh="refresh"
        :destination="destination"
        @busy="busy = $event"
      />
      <CategoryRules v-if="tab === 'Rules'" :categories="data.categories" @changed="refresh" />
      <Card v-if="tab === 'Alerts'" class="gap-4 p-5">
        <h2>Payments worth checking</h2>
        <p class="text-muted-foreground">
          We flag equal charges within 24 hours, changes in recurring prices, and purchases at least twice the
          median of 3–9 prior charges from the same merchant and account.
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
      <Card v-else-if="tab === 'Ask DDBY'" class="gap-4 p-5">
        <h2>Ask DDBY</h2>
        <p class="whitespace-pre-line">{{ data.weekly }}</p>
        <p>
          Ask about this month, last month, last week or a specific month such as November 2026. DDBY looks up
          recorded totals locally.
        </p>
        <label v-if="data.ai" class="flex items-start gap-2"
          ><input type="checkbox" v-model="interpret" />Include an AI interpretation. This sends your question,
          weekly summary and up to 12 monthly reports with category totals to {{ destination }}. AI can make
          mistakes.</label
        >
        <p v-else>
          AI is off. <RouterLink to="/settings" class="font-semibold underline">Manage AI in Settings</RouterLink>.
        </p>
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
