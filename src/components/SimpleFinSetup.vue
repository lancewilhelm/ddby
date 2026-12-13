<script setup>
import { ref } from 'vue'
import { ExternalLink, Landmark, LoaderCircle } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'

const props = defineProps({ connect: { type: Function, required: true } })
const token = ref('')
const saving = ref(false)
const error = ref('')

async function submit() {
  if (saving.value || !token.value.trim()) return
  saving.value = true
  error.value = ''
  try {
    const pending = props.connect(token.value.trim())
    token.value = ''
    await pending
  } catch (e) {
    error.value = e.message
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <section aria-labelledby="connect-heading" class="rounded-xl border-2 border-violet/60 bg-violet-soft p-5 text-violet-ink shadow-brutal-sm">
    <h2 id="connect-heading" class="flex items-center gap-2 text-lg font-bold">
      <Landmark class="size-5" /> Connect SimpleFIN
    </h2>
    <p class="mt-1 text-sm leading-relaxed">
      <a href="https://bridge.simplefin.org/simplefin/create" target="_blank" rel="noopener noreferrer" class="font-bold underline underline-offset-2">
        Get a setup token from SimpleFIN Bridge<ExternalLink class="ml-1 inline size-3.5" />
      </a>
      and paste it below. Your bank login stays with SimpleFIN.
    </p>
    <form class="mt-4 grid gap-2" autocomplete="off" @submit.prevent="submit">
      <Label for="simplefin-token">One-time setup token</Label>
      <div class="flex flex-col gap-3 sm:flex-row">
        <Input id="simplefin-token" v-model="token" type="password" autocomplete="new-password"
          autocapitalize="off" spellcheck="false" required :disabled="saving" maxlength="4000"
          class="min-w-0 text-foreground sm:flex-1" placeholder="Paste your setup token"
          :aria-invalid="!!error" :aria-describedby="error ? 'setup-error' : undefined" />
        <Button type="submit" :disabled="saving || !token.trim()">
          <LoaderCircle v-if="saving" class="animate-spin" />
          {{ saving ? 'Connecting…' : 'Connect SimpleFIN' }}
        </Button>
      </div>
      <p v-if="error" id="setup-error" role="alert" class="mt-1 text-sm font-semibold">{{ error }}</p>
    </form>
  </section>
</template>
