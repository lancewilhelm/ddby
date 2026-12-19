<script setup>
import { computed, onMounted, ref } from 'vue'
import { ChartNoAxesCombined, ExternalLink, Landmark, Sparkles, RefreshCw } from '@lucide/vue'
import { toast } from 'vue-sonner'
import { read } from '../workspace.js'
import AgentAccess from '../components/AgentAccess.vue'
import ChatGPTPlan from '../components/ChatGPTPlan.vue'
import SimpleFinSetup from '../components/SimpleFinSetup.vue'
import TastytradeSetup from '../components/TastytradeSetup.vue'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Label } from '@/components/ui/label'
import { Input } from '@/components/ui/input'

defineProps({ overview: Object, loading: Boolean, refresh: Function, connect: Function, themes: Array })
const theme = defineModel('theme', { type: String, required: true })
const settings = ref(null)
const simpleOpen = ref(false)
const tastyOpen = ref(false)
const ai = computed(() => settings.value?.ai)
const editing = ref(false)
const saving = ref(false)
const changingAuto = ref(false)
async function toggleAuto() {
  changingAuto.value = true
  try {
    settings.value.autoCategorize = await read(
      'settings/categorization',
      { enabled: !settings.value.autoCategorize },
      'PUT',
    )
    toast.success(
      settings.value.autoCategorize ? 'Automatic categorization enabled.' : 'Automatic categorization disabled.',
    )
  } catch (e) {
    toast.error(e.message)
  } finally {
    changingAuto.value = false
  }
}
const provider = ref('ollama')
const model = ref('')
const key = ref('')
const error = ref('')
const schedule = computed(() => {
  const seconds = settings.value?.syncSeconds
  if (!seconds) return 'Manual sync'
  return (
    'Every ' +
    (seconds % 3600 === 0 ? seconds / 3600 + (seconds === 3600 ? ' hour' : ' hours') : seconds / 60 + ' minutes')
  )
})
async function load() {
  error.value = ''
  try {
    settings.value = await read('settings')
  } catch {
    error.value = 'Could not load AI and sync settings.'
  }
}
onMounted(load)
function resetModel() {
  model.value = ''
  key.value = ''
}
function editAI() {
  model.value = ai.value.model
  provider.value = ai.value.provider || 'ollama'
  key.value = ''
  error.value = ''
  editing.value = true
}
function close() {
  editing.value = false
  key.value = ''
  error.value = ''
}
async function save(remove = false) {
  if (
    saving.value ||
    (remove && !confirm('Turn off shared AI and remove the saved model settings for everyone using this server?'))
  )
    return
  saving.value = true
  error.value = ''
  try {
    const request = read(
      'settings/ai',
      remove ? {} : { provider: provider.value, model: model.value, key: key.value },
      remove ? 'DELETE' : 'PUT',
    )
    key.value = ''
    settings.value = await request
    close()
    toast.success(remove ? 'AI turned off.' : 'AI settings saved. No request was sent to the model.')
  } catch (e) {
    error.value = e.message
  } finally {
    saving.value = false
  }
}
</script>
<template>
  <section class="mx-auto grid max-w-4xl gap-6 text-sm">
    <div>
      <h1 class="text-[28px] font-bold tracking-[-0.04em]">Settings</h1>
      <p class="mt-1 text-muted-foreground">
        Bank connections, API settings and agent access are shared. ChatGPT and appearance apply to this browser.
      </p>
    </div>
    <Card class="min-w-0 gap-0 divide-y p-0">
      <div v-if="loading || overview.configured == null" class="p-5 text-muted-foreground">
        {{ loading ? 'Loading connections…' : 'Connection status unavailable. Refresh to try again.' }}
      </div>
      <template v-else>
        <section class="grid gap-4 p-4 sm:p-6">
          <div class="flex flex-wrap items-center gap-3">
            <span class="grid size-10 place-items-center rounded-lg bg-violet-soft text-violet-ink"
              ><Landmark class="size-5"
            /></span>
            <div class="min-w-0 basis-[calc(100%-3.25rem)] sm:flex-1">
              <h2 class="font-heading text-base font-bold">SimpleFIN</h2>
              <p class="text-xs text-muted-foreground">Bank balances and transactions</p>
            </div>
            <Badge v-if="overview.configured" variant="lime">Connected</Badge>
            <Button
              v-else
              size="sm"
              variant="outline"
              :aria-expanded="simpleOpen"
              @click="simpleOpen = !simpleOpen"
              >{{ simpleOpen ? 'Cancel' : 'Set up SimpleFIN' }}</Button
            >
          </div>
          <SimpleFinSetup v-if="!overview.configured && simpleOpen" :connect="connect" />
          <p v-if="overview.configured" class="text-muted-foreground">
            Use <RouterLink class="font-semibold text-violet-ink underline" to="/">Overview</RouterLink> to sync
            accounts or import earlier transactions. If a bank needs you to sign in again,
            <a
              href="https://beta-bridge.simplefin.org/my-account"
              target="_blank"
              rel="noopener noreferrer"
              class="font-semibold text-violet-ink underline"
              >reconnect it in SimpleFIN Bridge<ExternalLink class="ml-1 inline size-3.5" /></a
            >.
          </p>
        </section>
        <section class="grid gap-4 p-4 sm:p-6">
          <div class="flex flex-wrap items-center gap-3">
            <span class="grid size-10 place-items-center rounded-lg bg-violet-soft text-violet-ink"
              ><ChartNoAxesCombined class="size-5"
            /></span>
            <div class="min-w-0 basis-[calc(100%-3.25rem)] sm:flex-1">
              <h2 class="font-heading text-base font-bold">tastytrade</h2>
              <p class="text-xs text-muted-foreground">Net Liq, withdrawal amounts and history</p>
            </div>
            <Badge v-if="overview.tastytrade" variant="lime">Connected</Badge>
            <Button
              v-else-if="!overview.tastytradeConfigError"
              variant="outline"
              size="sm"
              :aria-expanded="tastyOpen"
              @click="tastyOpen = !tastyOpen"
              >{{ tastyOpen ? 'Cancel' : 'Set up tastytrade' }}</Button
            >
          </div>
          <p v-if="overview.tastytradeConfigError" role="alert" class="text-destructive">
            Could not read tastytrade credentials. Check the server configuration and access file.
          </p>
          <TastytradeSetup v-else-if="!overview.tastytrade && tastyOpen" :refresh="refresh" />
          <p v-else-if="overview.tastytrade" class="text-muted-foreground">
            Open
            <RouterLink class="font-semibold text-violet-ink underline" to="/accounts">Accounts</RouterLink> to
            discover investments, match manual accounts and review balances.
          </p>
        </section>
      </template>
      <section class="grid min-w-0 gap-4 p-4 sm:p-6">
        <div class="flex flex-wrap items-center gap-3">
          <span class="grid size-10 place-items-center rounded-lg bg-violet-soft text-violet-ink"
            ><Sparkles class="size-5"
          /></span>
          <div class="min-w-0 basis-[calc(100%-3.25rem)] sm:flex-1">
            <h2 class="font-heading text-base font-bold">AI assistance</h2>
            <p class="text-xs text-muted-foreground">Category suggestions on Transactions and optional answers in Insights</p>
          </div>
        </div>
        <ChatGPTPlan v-if="settings" :plan="settings.chatgpt" @update="settings.chatgpt = $event" />
        <div class="flex flex-wrap items-center gap-3">
          <h3 class="mr-auto font-bold">Shared AI · API keys or Ollama</h3>
          <Badge v-if="ai?.enabled" variant="violet">Configured</Badge>
          <Button
            v-if="ai && !ai.error && ai.provider !== 'server' && !editing"
            size="sm"
            variant="outline"
            @click="editAI"
            >{{ ai.enabled ? 'Edit AI' : 'Set up AI' }}</Button
          >
        </div>
        <p v-if="error" role="alert" class="text-destructive">
          {{ error }} <Button v-if="!settings" variant="link" @click="load">Retry</Button>
        </p>
        <p v-if="ai?.error" role="alert">Check the AI settings file on the server.</p>
        <p v-else-if="ai?.provider === 'server'" class="break-words">
          Managed on the server ·
          {{ ai.enabled ? ai.model : 'Incomplete configuration. Set DDBY_CHAT_URL and DDBY_MODEL.' }}
        </p>
        <form
          v-else-if="editing"
          class="grid gap-3 rounded-lg bg-muted p-4"
          autocomplete="off"
          @submit.prevent="save()"
        >
          <Label for="provider">Provider</Label>
          <select
            id="provider"
            v-model="provider"
            class="min-w-0 rounded-md border-2 border-input bg-card p-2"
            @change="resetModel"
          >
            <option value="ollama">Ollama on this server</option>
            <option value="openai">OpenAI API</option>
            <option value="claude">Claude API</option>
          </select>
          <p class="text-xs text-muted-foreground">
            {{
              provider === 'ollama'
                ? 'Ollama must be running at 127.0.0.1:11434 from DDBY. For another host or container, set DDBY_CHAT_URL and DDBY_MODEL on the server.'
                : 'Requests may incur API charges. Enter a key each time you save.'
            }}
          </p>
          <Label for="model">Model name</Label>
          <Input id="model" v-model="model" required maxlength="200" autocapitalize="off" spellcheck="false" />
          <template v-if="provider !== 'ollama'">
            <Label for="model-key">API key</Label>
            <Input
              id="model-key"
              v-model="key"
              required
              type="password"
              autocomplete="new-password"
              spellcheck="false"
            />
          </template>
          <p class="text-xs leading-relaxed">
            Saving makes no model calls. Suggest sends merchant text. AI interpretation sends your question, weekly
            summary and up to 12 months of category totals. Use a provider you trust.
          </p>
          <div class="flex flex-wrap gap-2">
            <Button type="submit" :disabled="saving || !model.trim() || (provider !== 'ollama' && !key.trim())"
              >Save AI settings</Button
            >
            <Button type="button" variant="ghost" :disabled="saving" @click="close">Cancel</Button>
          </div>
        </form>
        <div v-else-if="ai?.enabled" class="flex flex-wrap items-center justify-between gap-2">
          <span class="break-all"
            >{{
              ai.provider === 'ollama' ? 'Local Ollama' : ai.provider === 'claude' ? 'Claude API' : 'OpenAI API'
            }}
            · {{ ai.model }}</span
          >
          <Button variant="ghost" size="sm" :disabled="saving" @click="save(true)">Turn off shared AI</Button>
        </div>
        <p v-else-if="ai" class="text-muted-foreground">Shared AI is off. Local calculations still work.</p>
      </section>
      <AgentAccess v-if="settings" :access="settings.agents" @update="settings.agents = $event" />
      <section v-if="settings" class="grid gap-2 p-4 sm:p-6">
        <label class="flex items-center justify-between gap-3 font-heading text-base font-bold">
          Categorize new transactions on sync
          <input
            type="checkbox"
            class="size-5 shrink-0 accent-violet"
            :checked="settings.autoCategorize"
            :disabled="changingAuto"
            @change="toggleAuto"
          />
        </label>
        <p class="text-xs leading-relaxed text-muted-foreground">
          Applies to everyone. New posted transactions, including history imports, use high-confidence matches from three or more consistent approvals or a learned category you set on Transactions. Manual choices, rules, splits and
          paired transfers take priority. No AI calls are made during sync.
          <RouterLink class="underline" :to="{ name: 'transactions', query: { view: 'review' } }">Review transactions</RouterLink>
        </p>
      </section>
      <div v-if="settings" class="flex flex-wrap items-center gap-3 p-4 sm:p-6">
        <span class="grid size-10 place-items-center rounded-lg bg-violet-soft text-violet-ink"
          ><RefreshCw class="size-5"
        /></span>
        <div class="min-w-0 basis-[calc(100%-3.25rem)] sm:flex-1">
          <h2 class="font-heading text-base font-bold">Account sync</h2>
          <p class="text-xs text-muted-foreground">{{ schedule }} · Managed on the server</p>
        </div>
        <Button variant="outline" size="sm" as-child><RouterLink to="/activity">Sync activity</RouterLink></Button>
      </div>
    </Card>
    <Card class="flex-wrap items-center justify-between gap-4 p-4 sm:flex-row sm:p-6">
      <div class="self-start">
        <h2 class="font-heading text-base font-bold">Appearance</h2>
        <p class="text-xs text-muted-foreground">Saved in this browser</p>
      </div>
      <div class="grid w-full grid-cols-3 gap-2 sm:w-auto" role="group" aria-label="Appearance">
        <Button
          v-for="option in themes"
          :key="option.value"
          :aria-pressed="theme === option.value"
          :variant="theme === option.value ? 'default' : 'outline'"
          size="sm"
          @click="theme = option.value"
        >
          <component :is="option.icon" />{{ option.label }}
        </Button>
      </div>
    </Card>
  </section>
</template>
