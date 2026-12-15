<script setup>
import { computed, ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { read } from '../workspace.js'

const props = defineProps({ overview: Object })
const data = ref(null)
const error = ref('')
const question = ref('')
const answer = ref('')
const source = ref('')
const interpret = ref(false)
const busy = ref(false)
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
watch(
  () => props.overview,
  async () => {
    const request = ++version
    try {
      const result = await read('briefings')
      if (request === version) data.value = result
    } catch (e) {
      if (request === version) error.value = e.message
    }
  },
  { immediate: true },
)
async function ask() {
  busy.value = true
  error.value = ''
  answer.value = ''
  source.value = ''
  try {
    const result = await read('assistant', {
      question: question.value,
      interpret: interpret.value,
      provider: data.value.aiProvider,
    })
    answer.value = result.answer
    source.value = result.source
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <p v-if="error" role="alert" class="text-destructive">{{ error }}</p>
  <template v-if="data">
    <Card class="min-w-0 gap-4 p-5">
      <header class="flex flex-wrap items-baseline justify-between gap-2">
        <h2>Briefings</h2>
        <span class="text-xs text-muted-foreground">Completed UTC periods only. Missing imports can affect results.</span>
      </header>
      <div class="grid gap-3 md:grid-cols-2">
        <div v-for="kind in ['weekly', 'monthly']" :key="kind" class="rounded-lg bg-muted p-4">
          <strong class="capitalize">{{ kind }}</strong>
          <p class="mt-1 whitespace-pre-line leading-7">{{ data[kind] }}</p>
        </div>
      </div>
    </Card>
    <Card class="min-w-0 gap-4 p-5">
      <h2>Ask DDBY</h2>
      <p class="text-muted-foreground">
        Ask about this month, last month, last week or a specific month such as November 2026. DDBY looks up recorded
        totals locally.
      </p>
      <label v-if="data.ai" class="flex items-start gap-2"
        ><input type="checkbox" v-model="interpret" class="mt-1" />Include an AI interpretation. This sends your
        question, weekly summary and up to 12 monthly reports with category totals to {{ destination }}. AI can make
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
        /><Button class="justify-self-start" :disabled="busy || !question.trim()">{{
          busy ? 'Thinking…' : 'Ask DDBY'
        }}</Button>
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
</template>
<style scoped>
@reference "../style.css";
h2 {
  @apply text-lg font-bold tracking-tight;
}
</style>
