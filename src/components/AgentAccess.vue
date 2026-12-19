<script setup>
import { computed, ref } from 'vue'
import { Bot, Copy } from '@lucide/vue'
import { toast } from 'vue-sonner'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { addressNote, agentGuide, agents } from '../agents.js'
import { read } from '../workspace.js'

const props = defineProps({ access: { type: Object, required: true } })
const emit = defineEmits(['update'])
const url = location.origin + '/mcp'
const note = addressNote(location)
const token = ref('')
const picked = ref(agents[0].id)
const busy = ref(false)
const error = ref('')
const guide = computed(() => agentGuide(picked.value, url, token.value))
const created = computed(() => props.access.created
  ? new Date(props.access.created * 1000).toLocaleDateString(undefined, { dateStyle: 'medium' }) : '')

async function change(method) {
  if (busy.value) return
  const on = props.access.source === 'browser'
  if (method === 'DELETE' && !confirm('Turn off agent access? Every connected agent will stop working.')) return
  if (method === 'POST' && on && !confirm('Create a new token? Agents that use the current token will stop working until you update them.')) return
  busy.value = true
  error.value = ''
  try {
    const result = await read('settings/agents', method === 'POST' ? { replace: on } : {}, method)
    token.value = result.token || ''
    emit('update', result.agents)
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}

// Browsers offer the clipboard API only over HTTPS and on localhost, and DDBY
// often runs over plain HTTP on a private network.
async function copy(text) {
  try {
    if (navigator.clipboard) await navigator.clipboard.writeText(text)
    else {
      const area = document.createElement('textarea')
      area.value = text
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.append(area)
      area.select()
      const copied = document.execCommand('copy')
      area.remove()
      if (!copied) throw new Error()
    }
    toast.success('Copied.')
  } catch {
    toast.error('Could not copy. Select the text and copy it yourself.')
  }
}
</script>

<template>
  <section class="grid min-w-0 gap-4 p-4 sm:p-6" aria-labelledby="agents-heading">
    <div class="flex flex-wrap items-center gap-3">
      <span class="grid size-10 place-items-center rounded-lg bg-violet-soft text-violet-ink"><Bot class="size-5" /></span>
      <div class="min-w-0 basis-[calc(100%-3.25rem)] sm:flex-1">
        <h2 id="agents-heading" class="font-heading text-base font-bold">Agent access</h2>
        <p class="text-xs text-muted-foreground">Let your own AI agent look through your finances over MCP</p>
      </div>
      <Badge v-if="access.source" variant="lime">On</Badge>
      <Button v-else size="sm" variant="outline" :disabled="busy" @click="change('POST')">
        {{ busy ? 'Creating…' : 'Create token' }}
      </Button>
    </div>
    <p v-if="error || access.error" role="alert" class="text-destructive">
      {{ error || 'Could not read the saved token. Create a new one to repair it.' }}
    </p>
    <p class="leading-relaxed text-muted-foreground">
      Agents can read accounts, transactions and reports. They can’t change anything. What an agent reads goes to its
      model provider, so connect only agents that you trust.
    </p>
    <template v-if="access.source">
      <div class="grid min-w-0 gap-4 rounded-lg border bg-muted p-4">
        <div class="grid min-w-0 gap-2">
          <Label for="agent-address">Address</Label>
          <div class="flex min-w-0 gap-2">
            <Input id="agent-address" :model-value="url" readonly class="min-w-0 flex-1 font-mono text-xs" />
            <Button size="icon" variant="outline" aria-label="Copy address" @click="copy(url)"><Copy /></Button>
          </div>
          <p v-if="note" class="text-xs leading-relaxed">{{ note }}</p>
        </div>
        <div v-if="token" class="grid min-w-0 gap-2">
          <Label for="agent-token">Token</Label>
          <div class="flex min-w-0 gap-2">
            <Input id="agent-token" :model-value="token" readonly autocomplete="off" spellcheck="false" class="min-w-0 flex-1 font-mono text-xs" />
            <Button size="icon" variant="outline" aria-label="Copy token" @click="copy(token)"><Copy /></Button>
          </div>
          <p role="status" class="text-xs font-semibold">Copy the token now. DDBY won’t show it again after you leave this page.</p>
        </div>
        <p v-else class="text-xs leading-relaxed">
          {{ access.source === 'server'
            ? 'The server sets the token with MCP_TOKEN. Use that value where you see <your token>.'
            : `Token created ${created}. If you no longer have it, create a new one.` }}
        </p>
        <div class="grid min-w-0 gap-3">
          <h3 id="agent-picker" class="font-bold">Connect your agent</h3>
          <div class="grid grid-cols-2 gap-2 sm:grid-cols-4" role="group" aria-labelledby="agent-picker">
            <Button v-for="agent in agents" :key="agent.id" size="sm" :aria-pressed="picked === agent.id"
              :variant="picked === agent.id ? 'default' : 'outline'" @click="picked = agent.id">{{ agent.label }}</Button>
          </div>
          <ol class="list-decimal space-y-1 pl-5 leading-relaxed">
            <li v-for="step in guide.steps" :key="step">{{ step }}</li>
          </ol>
          <div v-if="guide.code" class="grid min-w-0 gap-2">
            <pre class="min-w-0 whitespace-pre-wrap break-all rounded-md border-2 border-input bg-card p-3 font-mono text-xs leading-relaxed">{{ guide.code }}</pre>
            <Button size="sm" variant="outline" class="justify-self-start" @click="copy(guide.code)"><Copy />Copy</Button>
          </div>
          <p class="text-xs leading-relaxed">
            Then ask something like “Why was my income high in November? List the money that came in.”
          </p>
        </div>
      </div>
      <div v-if="access.source === 'browser'" class="flex flex-wrap gap-2">
        <Button size="sm" variant="outline" :disabled="busy" @click="change('POST')">Create new token</Button>
        <Button size="sm" variant="ghost" :disabled="busy" @click="change('DELETE')">Turn off</Button>
      </div>
    </template>
  </section>
</template>
