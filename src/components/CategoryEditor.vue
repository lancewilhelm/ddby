<script setup>
import { ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
const props = defineProps({ item: Object })
const emit = defineEmits(['save'])
const open = ref(false)
const category = ref('')
const pattern = ref('')
const rule = ref(false)
function start(value) {
  open.value = value
  if (!value) return
  category.value = props.item.category === 'Uncategorized' ? '' : props.item.category
  pattern.value = props.item.matched || props.item.description
  rule.value = Boolean(props.item.pending)
}
function save(value) {
  const item = props.item
  emit(
    'save',
    rule.value
      ? { pattern: pattern.value.trim(), category: value }
      : { account: item.account_key, id: item.id, category: value },
  )
  open.value = false
}
</script>
<template>
  <Popover :open="open" @update:open="start">
    <PopoverTrigger as-child>
      <button
        class="w-fit max-w-48 truncate text-left text-xs font-semibold text-violet-ink underline decoration-dotted underline-offset-2 dark:text-violet"
        :title="item.matched || item.source"
      >
        {{ item.category }} · {{ item.source }}
      </button>
    </PopoverTrigger>
    <PopoverContent class="w-72">
      <form class="grid gap-3 text-sm" @submit.prevent="save(category.trim())">
        <strong class="break-words">{{ item.description }}</strong>
        <p v-if="item.matched">Matched “{{ item.matched }}”</p>
        <p v-if="item.pending">You can set a merchant rule now or edit this charge once it posts.</p>
        <label v-else class="flex items-center gap-2"><input v-model="rule" type="checkbox" /> Apply a merchant rule</label>
        <label v-if="rule">Description contains<Input v-model="pattern" maxlength="240" required /></label>
        <label>Category<Input v-model="category" list="categories" maxlength="80" required /></label>
        <p v-if="rule" class="text-xs text-muted-foreground">
          This updates all matching transactions unless you assigned a category manually.
        </p>
        <Button :disabled="!category.trim() || (rule && !pattern.trim())">{{ rule ? 'Save rule' : 'Save category' }}</Button>
        <Button v-if="item.source === 'Manual' && !rule" type="button" variant="outline" @click="save('')"
          >Use automatic category</Button
        >
      </form>
    </PopoverContent>
  </Popover>
</template>
