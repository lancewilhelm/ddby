<script setup>
import CategoryInput from '@/components/CategoryInput.vue'
import CategoryBadge from './CategoryBadge.vue'
import { ref } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
const props = defineProps({ item: Object, categories: Array })
const emit = defineEmits(['save'])
const open = ref(false)
const category = ref('')
const pattern = ref('')
const rule = ref(false)
const splitting = ref(false)
const parts = ref([])
function saveParts(values) {
  emit('save', { account: props.item.account_key, id: props.item.id, parts: values })
  open.value = false
}
function start(value) {
  open.value = value
  if (!value) return
  splitting.value = false
  parts.value = [
    { category: '', amount: '' },
    { category: '', amount: '' },
  ]
  category.value = props.item.category === 'Uncategorized' ? '' : props.item.category
  pattern.value = props.item.source === 'Rule' ? props.item.matched : props.item.description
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
        class="w-fit max-w-full rounded-md text-left transition-[filter] hover:brightness-95 dark:hover:brightness-110"
        :title="item.matched ? `${item.source}: ${item.matched}` : `Edit category (${item.source})`"
        :aria-label="`Edit category: ${item.category}`"
      >
        <CategoryBadge :category="item.category" />
      </button>
    </PopoverTrigger>
    <PopoverContent class="max-h-[75vh] w-72 overflow-y-auto">
      <form v-if="splitting" @submit.prevent="saveParts(parts)" class="grid gap-3 text-sm">
        <strong>Split {{ item.original }} {{ item.currency }}</strong>
        <p>Use positive amounts that add up to the full transaction.</p>
        <div v-for="(part, i) in parts" :key="i" class="grid grid-cols-2 gap-1">
          <CategoryInput
            required
            v-model="part.category"
            :categories="categories"
            placeholder="Category"
            :aria-label="'Category ' + (i + 1)"
          />
          <Input required v-model="part.amount" inputmode="decimal" placeholder="Amount" :aria-label="'Amount ' + (i + 1)" />
        </div>
        <Button type="button" variant="outline" v-if="parts.length < 12" @click="parts.push({ category: '', amount: '' })"
          >Add category</Button
        >
        <Button type="button" variant="ghost" v-if="parts.length > 2" @click="parts.pop()">Remove last</Button>
        <Button>Save split</Button>
      </form>
      <div v-else-if="item.source === 'Split'" class="grid gap-3 text-sm">
        <strong>Part of {{ item.original }} {{ item.currency }}</strong>
        <Button @click="splitting = true">Replace split</Button>
        <Button variant="outline" @click="saveParts([])">Undo entire split</Button>
      </div>
      <form v-else class="grid gap-3 text-sm" @submit.prevent="save(category.trim())">
        <strong class="break-words">{{ item.description }}</strong>
        <p v-if="item.source === 'Paired'">Transfer paired with {{ item.matched }}. Assign another category to unpair.</p>
        <p v-else-if="item.matched">Matched “{{ item.matched }}”</p>
        <p v-if="item.pending">You can set a merchant rule now or edit this charge once it posts.</p>
        <label v-else class="flex items-center gap-2"><input v-model="rule" type="checkbox" /> Apply a merchant rule</label>
        <label v-if="rule">Description contains<Input v-model="pattern" maxlength="240" required /></label>
        <label>Category<CategoryInput v-model="category" :categories="categories" maxlength="80" required /></label>
        <p v-if="rule" class="text-xs text-muted-foreground">
          This updates all matching transactions unless you assigned a category manually.
        </p>
        <Button :disabled="!category.trim() || (rule && !pattern.trim())">{{ rule ? 'Save rule' : 'Save category' }}</Button>
        <Button v-if="item.source === 'Manual' && !rule" type="button" variant="outline" @click="save('')"
          >Use automatic category</Button
        >
        <Button v-if="!item.pending" type="button" variant="outline" @click="splitting = true">Split transaction</Button>
      </form>
    </PopoverContent>
  </Popover>
</template>
