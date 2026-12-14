<script setup>
import { ref, onMounted } from 'vue'
import CategoryInput from './CategoryInput.vue'
import { Input } from '@/components/ui/input'
import { Button } from '@/components/ui/button'
import { read } from '../workspace.js'
defineProps({ categories: Array })
const emit = defineEmits(['changed', 'error'])
const rules = ref([])
const original = ref('')
function editRule(rule) {
  original.value = rule.pattern
  pattern.value = rule.pattern
  label.value = rule.category
}
function resetRule() {
  original.value = ''
  pattern.value = ''
  label.value = ''
}
const pattern = ref('')
const label = ref('')

async function reload() {
  try {
    rules.value = await read('rules')
  } catch (e) {
    emit('error', e.message)
  }
}
async function save(edit) {
  try {
    await read('category', edit, 'PUT')
    resetRule()
    await reload()
    emit('changed')
  } catch (e) {
    emit('error', e.message)
  }
}
defineExpose({ reload })
onMounted(reload)
</script>
<template>
  <details class="min-w-0 flex-1">
    <summary class="cursor-pointer font-bold">Merchant rules ({{ rules.length }})</summary>
    <p class="my-3 text-muted-foreground">
      These phrases apply to past and future transactions. Manual choices win. Otherwise the longest matching
      phrase wins. Use Transfers to exclude a payment from cash flow.
    </p>
    <form
      class="grid gap-2 lg:grid-cols-[1fr_1fr_auto]"
      @submit.prevent="save({ original, pattern: pattern.trim(), category: label.trim() })"
    >
      <Input
        v-model="pattern"
        placeholder="Description contains"
        aria-label="Description contains"
        required
        maxlength="240"
      />
      <CategoryInput
        v-model="label"
        placeholder="Category"
        aria-label="Rule category"
        :categories="categories"
        required
        maxlength="80"
      />
      <Button :disabled="!pattern.trim() || !label.trim()">{{ original ? 'Update rule' : 'Save rule' }}</Button>
      <Button v-if="original" type="button" variant="ghost" @click="resetRule">Cancel</Button>
    </form>
    <div v-for="r in rules" :key="r.pattern" class="flex flex-wrap items-center gap-2 border-b py-2">
      <span class="flex-1 break-all">{{ r.pattern }} → {{ r.category }}</span>
      <Button variant="outline" size="sm" @click="editRule(r)">Edit</Button>
      <Button variant="ghost" size="sm" @click="save({ pattern: r.pattern, category: '' })">Remove</Button>
    </div>
  </details>
</template>
