<script setup>
import { ref } from 'vue'
import { ExternalLink, LoaderCircle } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

const props = defineProps({ refresh: { type: Function, required: true } })
const clientSecret = ref('')
const refreshToken = ref('')
const saving = ref(false)
const error = ref('')

function clear() {
  clientSecret.value = ''
  refreshToken.value = ''
}

async function submit() {
  if (saving.value || !clientSecret.value.trim() || !refreshToken.value.trim()) return
  saving.value = true
  error.value = ''
  try {
    const pending = fetch('/api/tastytrade/setup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ clientSecret: clientSecret.value.trim(), refreshToken: refreshToken.value.trim() }),
    })
    clear()
    const response = await pending
    const result = await response.json()
    if (response.ok && result.configured || response.status === 409) await props.refresh()
    if (!response.ok) error.value = result.error || 'Could not connect to tastytrade.'
  } catch {
    error.value = 'Could not confirm setup. Refresh the page before trying again.'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <details class="rounded-xl border-2 border-violet/60 bg-violet-soft p-4 text-sm text-violet-ink"
    @toggle="!$event.target.open && clear()">
    <summary class="cursor-pointer font-bold">Connect tastytrade for Net Liq</summary>
    <ol class="mt-3 list-decimal space-y-1 pl-5 leading-relaxed">
      <li>
        In <a href="https://my.tastytrade.com/" target="_blank" rel="noopener noreferrer" class="font-bold underline">
          tastytrade<ExternalLink class="ml-1 inline size-3.5" /></a>, open <strong>Manage → My Profile → API → OAuth Applications</strong>.
      </li>
      <li>Create a production application with only <strong>read</strong> access.</li>
      <li>For <strong>Callback URL</strong> (Redirect URI), enter <code class="select-all">https://localhost</code>.
        DDBY uses a personal grant, so this address is unused.</li>
      <li>Save the client secret when it appears. tastytrade shows it only once.</li>
      <li>Click <strong>Finish Setup</strong>. Next to your application, select <strong>Manage → Create Grant</strong> to get your refresh token.</li>
    </ol>
    <p class="mt-3">Use a trusted connection. DDBY saves both values on the server. New accounts will appear below for review.</p>
    <form class="mt-4 grid gap-4" autocomplete="off" @submit.prevent="submit">
      <div class="grid gap-3 sm:grid-cols-2">
        <div class="grid min-w-0 gap-2">
          <Label for="tasty-secret">Client secret</Label>
          <Input id="tasty-secret" v-model="clientSecret" type="password" autocomplete="new-password" spellcheck="false"
            autocapitalize="off" required :disabled="saving" class="text-foreground" />
        </div>
        <div class="grid min-w-0 gap-2">
          <Label for="tasty-refresh">Refresh token</Label>
          <Input id="tasty-refresh" v-model="refreshToken" type="password" autocomplete="new-password" spellcheck="false"
            autocapitalize="off" required :disabled="saving" class="text-foreground" />
        </div>
      </div>
      <p v-if="error" role="alert" class="font-semibold">{{ error }}</p>
      <Button type="submit" class="justify-self-start" :disabled="saving || !clientSecret.trim() || !refreshToken.trim()">
        <LoaderCircle v-if="saving" class="animate-spin" />
        {{ saving ? 'Verifying…' : 'Connect tastytrade' }}
      </Button>
    </form>
  </details>
</template>
