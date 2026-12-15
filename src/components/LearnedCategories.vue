<script setup>
import { computed, ref, onMounted, watch } from 'vue'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import CategoryInput from './CategoryInput.vue'
import CategoryBadge from './CategoryBadge.vue'
import { read } from '../workspace.js'

defineProps({ categories: Array })
const emit = defineEmits(['changed'])
const rules = ref([])
const search = ref('')
const status = ref('')
const editing = ref(null)
const category = ref('')
const error = ref('')
const busy = ref(false)
const limit = ref(20)
const filtered = computed(() =>
  rules.value.filter(
    (r) =>
      (!status.value || r.status === status.value) &&
      [r.merchant, r.category, r.currency, r.direction].some((v) =>
        v.toLowerCase().includes(search.value.trim().toLowerCase()),
      ),
  ),
)
watch([search, status], () => {
  limit.value = 20
  editing.value = null
})
function edit(rule) {
  editing.value = rule
  category.value = rule.category
}
async function load() {
  rules.value = await read('review/rules')
}
onMounted(() => load().catch((e) => (error.value = e.message)))
defineExpose({ reload: () => load().catch((e) => (error.value = e.message)) })
async function save({ merchant, direction, currency }, action) {
  busy.value = true
  error.value = ''
  try {
    await read(
      'review/rules',
      { merchant, direction, currency, action, category: action === 'edit' ? category.value.trim() : '' },
      'PUT',
    )
    editing.value = null
    emit('changed')
    await load()
  } catch (e) {
    error.value = e.message
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <details class="min-w-0 flex-1">
    <summary class="cursor-pointer font-bold">Learned categories ({{ rules.length }})</summary>
    <p v-if="error" role="alert" class="mt-3 text-destructive">{{ error }}</p>
    <div class="my-3">
      <p class="text-muted-foreground">
        Three consistent approvals can give a match high confidence. Mixed choices need review. Editing sets a
        high-confidence category. Disabling stops local suggestions until you restore them. Saved transactions stay
        as they are.
      </p>
      <RouterLink class="font-semibold underline" to="/settings"
        >Manage automatic categorization on sync</RouterLink
      >
    </div>
    <div class="mb-1 flex flex-wrap gap-2">
      <Input
        class="min-w-0 flex-1 basis-48"
        v-model="search"
        placeholder="Search merchant or category"
        aria-label="Search learned categories"
      />
      <select v-model="status" aria-label="Rule status" class="rounded-lg border-2 bg-background px-3 py-2">
        <option value="">All statuses</option>
        <option v-for="s in ['Learned', 'Edited', 'Mixed', 'Disabled']" :key="s">{{ s }}</option>
      </select>
    </div>
    <p v-if="!filtered.length">
      {{ rules.length ? 'No matching rules.' : 'Approve a transaction to start learning.' }}
    </p>
    <div
      v-for="r in filtered.slice(0, limit)"
      :key="JSON.stringify([r.merchant, r.direction, r.currency])"
      class="flex min-w-0 flex-wrap items-center gap-3 border-t pt-4"
    >
      <div class="min-w-0 flex-1 basis-56">
        <strong class="break-all">{{ r.merchant }}</strong>
        <p class="text-xs text-muted-foreground">
          {{ r.direction === 'debit' ? 'Outgoing' : 'Incoming' }} · {{ r.currency }} · {{ r.approvals }}
          {{ r.approvals === 1 ? 'approval' : 'approvals' }}
        </p>
      </div>
      <form v-if="editing === r" class="flex min-w-0 flex-wrap gap-2" @submit.prevent="save(r, 'edit')">
        <CategoryInput
          class="min-w-0 flex-1 basis-44"
          v-model="category"
          :categories="categories"
          aria-label="Learned category"
          maxlength="80"
          required
        />
        <Button :disabled="busy || !category.trim()">Save</Button>
        <Button type="button" variant="ghost" @click="editing = null">Cancel</Button>
      </form>
      <template v-else>
        <div class="grid min-w-0 flex-1 basis-40 justify-items-start gap-1">
          <CategoryBadge v-if="r.category" :category="r.category" />
          <p v-else class="font-semibold">Multiple categories</p>
          <span class="text-xs text-muted-foreground"
            >{{ r.status }}{{ r.confidence ? ' · ' + r.confidence + ' confidence' : '' }}</span
          >
        </div>
        <div class="flex flex-wrap gap-1">
          <Button
            variant="outline"
            size="sm"
            :disabled="busy"
            @click="edit(r)"
            >Edit</Button
          >
          <Button
            v-if="r.status !== 'Disabled'"
            variant="ghost"
            size="sm"
            :disabled="busy"
            @click="save(r, 'disable')"
            >Disable</Button
          >
          <Button
            v-if="['Edited', 'Disabled'].includes(r.status)"
            variant="ghost"
            size="sm"
            :disabled="busy"
            @click="save(r, 'restore')"
            >Restore history</Button
          >
        </div>
      </template>
    </div>
    <Button v-if="filtered.length > limit" variant="outline" class="mt-3" @click="limit += 20">Show more</Button>
  </details>
</template>
