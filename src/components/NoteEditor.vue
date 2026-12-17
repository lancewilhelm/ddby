<script setup>
import { ref } from 'vue'
import { NotebookPen } from '@lucide/vue'
import { Button } from '@/components/ui/button'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'

const MAX = 500
// Transactions rows name the account account_key; Review rows name it account.
const props = defineProps({ item: Object, disabled: Boolean })
const emit = defineEmits(['save'])
const open = ref(false)
const draft = ref('')

function toggle(value) {
  open.value = value
  if (value) draft.value = props.item.note || ''
}
function save(note) {
  emit('save', { account: props.item.account_key ?? props.item.account, id: props.item.id, note: note.trim() })
  open.value = false
}
function submitOnShortcut(event) {
  if (event.metaKey || event.ctrlKey) save(draft.value)
}
</script>

<template>
  <Popover :open="open" @update:open="toggle">
    <PopoverTrigger as-child>
      <button
        v-if="item.note"
        type="button"
        class="flex w-fit max-w-full items-start gap-1.5 rounded-md text-left text-xs text-foreground/80 hover:text-foreground"
        :aria-label="`Edit note: ${item.note}`"
      >
        <NotebookPen class="mt-0.5 size-3 flex-none text-muted-foreground" />
        <span class="whitespace-pre-line">{{ item.note }}</span>
      </button>
      <button
        v-else
        type="button"
        class="flex w-fit items-center gap-1 rounded-md text-[11px] font-semibold text-muted-foreground opacity-0 transition-opacity group-hover:opacity-100 hover:text-foreground focus-visible:opacity-100 aria-expanded:opacity-100 pointer-coarse:opacity-100"
      >
        <NotebookPen class="size-3" /> Add note
      </button>
    </PopoverTrigger>
    <PopoverContent align="start" class="w-80">
      <form class="grid gap-3 text-sm" @submit.prevent="save(draft)">
        <label class="grid gap-1.5">
          <strong class="break-words">{{ item.description }}</strong>
          <span class="text-xs text-muted-foreground">Add a note that explains what this was for.</span>
          <textarea
            v-model="draft"
            rows="3"
            :maxlength="MAX"
            placeholder="Birthday gift for Sam"
            class="w-full resize-y rounded-md border-2 border-input bg-card px-3 py-2 text-base outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 md:text-sm"
            @keydown.enter="submitOnShortcut"
          />
        </label>
        <span v-if="draft.length > MAX - 50" class="justify-self-end text-[11px] text-muted-foreground"
          >{{ draft.length }} / {{ MAX }}</span
        >
        <Button :disabled="disabled || draft.trim() === (item.note || '')">Save note</Button>
        <Button v-if="item.note" type="button" variant="outline" :disabled="disabled" @click="save('')"
          >Remove note</Button
        >
      </form>
    </PopoverContent>
  </Popover>
</template>
