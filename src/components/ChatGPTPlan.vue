<script setup>
import { ref, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Label } from '@/components/ui/label'
import { planBrowser, read } from '../workspace.js'

const props = defineProps({ plan: Object })
const emit = defineEmits(['update'])
const local = location.hostname === '127.0.0.1' && location.protocol === 'http:'
const busy = ref(false)
const error = ref('')
const choice = ref('')
const welcome = ref(null)
const callback = new URLSearchParams(location.search)
const returned = location.pathname === '/auth/callback'
if (returned) history.replaceState({}, '', '/settings')

watch(
  () => props.plan,
  async (plan) => {
    choice.value = plan?.models?.some((m) => m.slug === plan.model) ? plan.model : plan?.models?.[0]?.slug || ''
    if (!plan || !returned || !callback.has('state')) return
    const state = callback.get('state')
    callback.delete('state')
    if (
      await action('finish', {
        state,
        code: callback.has('error') ? '' : callback.get('code'),
        client: callback.get('client_id'),
      })
    ) {
      await action('models')
    }
  },
  { immediate: true },
)

async function forget() {
  if (!(await action('disconnect'))) return
  localStorage.removeItem('ddby-plan-browser')
  emit('update', { connected: false })
}
async function action(name, body = {}) {
  if (busy.value) return false
  error.value = ''
  busy.value = true
  try {
    if (!planBrowser(name === 'start')) throw new Error('Allow browser storage and start sign-in again.')
    const result = await read('settings/chatgpt/' + name, body)
    if (name === 'start') {
      location.assign(result.url)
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
      Eligible Plus and Pro accounts can use their plan or credits for Review. Suggest sends merchant text. AI
      interpretation sends your question, weekly summary and up to 12 months of category totals. No automatic
      switch to paid API keys.
    </p>
    <p v-if="error || plan?.error" role="alert" class="text-destructive">
      {{ error || 'Check ChatGPT storage on the server.' }}
    </p>
    <template v-if="!local">
      <p>Open DDBY through <code>http://127.0.0.1</code> to sign in with ChatGPT.</p>
      <details class="min-w-0 text-xs leading-relaxed">
        <summary class="cursor-pointer font-semibold">Using Unraid or a remote server?</summary>
        <p class="mt-2">
          Forward the DDBY port from your computer over SSH. Replace the login, hostname and remote port as needed.
        </p>
        <code class="my-2 block select-all break-all">ssh -N -L 127.0.0.1:1455:127.0.0.1:3001 user@unraid</code>
        <p>
          Keep the tunnel open and use
          <a href="http://127.0.0.1:1455/settings" class="underline" rel="noreferrer">DDBY on port 1455</a> for
          sign-in and Review. Always use the same local port and browser.
        </p>
      </details>
    </template>
    <template v-else-if="plan && !plan.error">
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
        Eligible AI requests in Review use your plan or credits. You can manage usage in ChatGPT settings.
      </p>
      <Button @click="welcome.close()">Got it</Button>
    </dialog>
  </section>
</template>
