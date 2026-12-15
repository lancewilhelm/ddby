<script setup>
import { ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { planBrowser, read } from '../workspace.js'

const props = defineProps({ plan: Object })
const emit = defineEmits(['update'])
const local = location.hostname === '127.0.0.1' && location.protocol === 'http:'
const busy = ref(false)
const error = ref('')
const choice = ref('')
const welcome = ref(null)
const signIn = ref(null)
const pasted = ref('')
const automatic = local && location.pathname === '/auth/callback'
if (automatic) {
  const callback = location.href
  history.replaceState(history.state, '', '/settings')
  finish(callback)
}

watch(
  () => props.plan,
  (plan) => {
    choice.value = plan?.models?.some((m) => m.slug === plan.model) ? plan.model : plan?.models?.[0]?.slug || ''
  },
  { immediate: true },
)

async function finish(callback) {
  pasted.value = ''
  if (await action('finish', { callback })) {
    signIn.value = null
    await action('models')
  }
}

async function cancel() {
  if (!await action('cancel')) return
  signIn.value = null
  pasted.value = ''
  error.value = ''
}

async function forget() {
  if (!(await action('disconnect'))) return
  localStorage.removeItem('ddby-plan-browser')
  emit('update', { connected: false })
}
async function action(name, body = {}) {
  if (busy.value) return false
  error.value = ''
  busy.value = true
  const tab = name === 'start' && !local ? window.open('about:blank', '_blank') : null
  if (tab) tab.opener = null
  try {
    if (!planBrowser(name === 'start')) throw new Error('Allow browser storage and start sign-in again.')
    const result = await read('settings/chatgpt/' + name, body)
    if (name === 'start') {
      if (local) location.assign(result.url)
      else {
        signIn.value = result
        if (tab) tab.location.replace(result.url)
      }
      return true
    }
    if (name === 'disconnect') {
      if (!result.revoked) error.value = 'Disconnected locally. Revoke the session in ChatGPT settings as well.'
      emit('update', { registered: true, connected: false })
    } else {
      if (name === 'select' && !props.plan.model) welcome.value.showModal()
      emit('update', result)
    }
    return true
  } catch (e) {
    tab?.close()
    error.value = e.message
    return false
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <section class="grid min-w-0 gap-3 rounded-lg border bg-muted p-4">
    <h3 class="font-bold">ChatGPT subscription · This browser</h3>
    <p class="text-xs leading-relaxed">
      Eligible Plus and Pro accounts can use their plan or credits for category suggestions and Ask DDBY. Suggest sends merchant text. AI
      interpretation sends your question, weekly summary and up to 12 months of category totals. No automatic
      switch to paid API keys.
    </p>
    <p v-if="error || plan?.error" role="alert" class="text-destructive">
      {{ error || 'Check ChatGPT storage on the server.' }}
    </p>
    <form v-if="signIn" class="grid min-w-0 gap-3 text-sm" autocomplete="off" @submit.prevent="finish(pasted)">
      <ol class="list-decimal space-y-2 pl-5 leading-relaxed">
        <li>
          Approve access in the
          <a class="font-semibold underline" :href="signIn.url" target="_blank" rel="noopener noreferrer"
            >ChatGPT sign-in tab</a
          >.
        </li>
        <li>
          The next page may say it can’t connect. That’s expected. Copy the entire address from that tab’s address
          bar, starting with <code class="break-all">{{ signIn.redirect }}</code>.
        </li>
        <li>Paste it here within 10 minutes. Only use the link from your own sign-in. Keep it private.</li>
      </ol>
      <Label for="plan-callback">Callback URL</Label>
      <Input
        id="plan-callback"
        v-model="pasted"
        type="password"
        autocomplete="off"
        autocapitalize="off"
        spellcheck="false"
        required
        placeholder="http://127.0.0.1:…/auth/callback?…"
      />
      <div class="flex flex-wrap gap-2">
        <Button type="submit" :disabled="busy || !pasted.trim()">{{
          busy ? 'Verifying…' : 'Finish sign-in'
        }}</Button>
        <Button type="button" variant="ghost" :disabled="busy" @click="cancel">Cancel</Button>
      </div>
    </form>
    <template v-else-if="plan && !plan.error">
      <p v-if="!local && !plan.connected" class="text-xs">
        ChatGPT opens in a new tab. After sign-in, paste the callback URL here. Use HTTPS or a trusted private
        network.
      </p>
      <template v-if="plan.connected">
        <p class="break-words">
          {{ plan.email || 'Signed in' }} ·
          {{
            plan.models?.some((m) => m.slug === plan.model)
              ? 'Using ChatGPT plan'
              : 'Select a model to enable your plan'
          }}
        </p>
        <template v-if="plan.models?.length">
          <Label for="plan-model">ChatGPT model</Label>
          <select v-model="choice" id="plan-model" class="min-w-0 rounded-md border-2 border-input bg-card p-2">
            <option v-for="m in plan.models" :key="m.slug" :value="m.slug">{{ m.display_name || m.slug }}</option>
          </select>
          <Button :disabled="busy || !choice || choice === plan.model" @click="action('select', { model: choice })"
            >Use ChatGPT plan</Button
          >
        </template>
        <div class="flex flex-wrap gap-2">
          <Button size="sm" variant="outline" :disabled="busy" @click="action('models')">Refresh models</Button>
          <Button size="sm" variant="outline" :disabled="busy" @click="action('start')">Reconnect</Button>
          <Button size="sm" variant="ghost" :disabled="busy" @click="action('disconnect')">Disconnect</Button>
        </div>
        <p class="text-xs">
          Disconnecting restores the shared provider for this browser.
          <a href="https://chatgpt.com/settings/usage" target="_blank" rel="noreferrer" class="underline"
            >Manage usage</a
          >
        </p>
      </template>
      <template v-else>
        <Button class="justify-self-start" :disabled="busy" @click="action('start')">{{
          busy ? 'Connecting…' : 'Continue with ChatGPT'
        }}</Button>
        <Button v-if="plan.registered" variant="link" class="justify-self-start" :disabled="busy" @click="forget"
          >Use a different account</Button
        >
      </template>
    </template>
    <dialog
      ref="welcome"
      class="m-auto max-w-xs rounded-xl border bg-card p-6 text-foreground backdrop:bg-black/50"
    >
      <h3 class="font-bold">You’re using your ChatGPT plan</h3>
      <p class="my-4">
        Eligible AI requests from Transactions and Insights use your plan or credits. You can manage usage in ChatGPT settings.
      </p>
      <Button @click="welcome.close()">Got it</Button>
    </dialog>
  </section>
</template>
