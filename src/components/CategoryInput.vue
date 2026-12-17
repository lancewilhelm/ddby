<script setup>
import { computed, ref, watch } from 'vue'
import {
  ComboboxRoot,
  ComboboxAnchor,
  ComboboxInput,
  ComboboxContent,
  ComboboxPortal,
  ComboboxItem,
  ComboboxViewport,
} from 'reka-ui'
import { categoryMatches } from '../category-matches.js'

defineOptions({ inheritAttrs: false })
const props = defineProps({ categories: Array, class: String, disabled: Boolean, filter: Boolean })
const model = defineModel({ type: String, required: true })
const open = ref(false)
// A prefilled value, such as a transaction's current category, would hide every
// other option. Show the full list until the user types after opening the menu.
const typed = ref(false)
// Sync flush resets before the input listener runs when typing reopens the menu.
watch(
  open,
  (value) => {
    if (value) typed.value = false
  },
  { flush: 'sync' },
)
const matches = computed(() => {
  if (!open.value) return []
  return typed.value ? categoryMatches(props.categories, model.value) : props.categories
})
const custom = computed(
  () =>
    !props.filter &&
    model.value.trim() &&
    model.value.trim().toLowerCase() !== 'uncategorized' &&
    !props.categories.some((name) => name.toLowerCase() === model.value.trim().toLowerCase()),
)
// Reka handles Enter on a highlighted option. Before the menu finishes
// positioning, Enter can reach the form without any option highlighted.
function chooseFirst(event) {
  if (!open.value || event.isComposing || event.defaultPrevented) return
  event.preventDefault()
  const first = typed.value && matches.value[0]
  if (first) model.value = first
  open.value = false
}
</script>
<template>
  <ComboboxRoot
    v-model:open="open"
    :class="['min-w-0', props.class]"
    :disabled="disabled"
    ignore-filter
    open-on-focus
    open-on-click
    :reset-search-term-on-blur="false"
    :reset-search-term-on-select="false"
    @update:model-value="model = $event"
  >
    <ComboboxAnchor @keydown.enter="chooseFirst">
      <ComboboxInput
        v-bind="$attrs"
        v-model="model"
        :disabled="disabled"
        @input="typed = true"
        @focus="$event.target.select()"
        maxlength="80"
        spellcheck="false"
        class="h-10 w-full min-w-0 rounded-md border-2 border-input bg-card px-3 py-1 text-base outline-none placeholder:text-muted-foreground focus-visible:border-ring focus-visible:ring-3 focus-visible:ring-ring/50 disabled:opacity-50 md:text-sm"
      />
    </ComboboxAnchor>
    <ComboboxPortal>
      <ComboboxContent
        position="popper"
        :side-offset="4"
        :collision-padding="8"
        class="z-[60] w-(--reka-combobox-trigger-width) min-w-48 overflow-hidden rounded-lg border-2 border-edge bg-popover text-sm text-popover-foreground shadow-brutal-sm"
      >
        <ComboboxViewport
          class="max-h-[min(14rem,var(--reka-combobox-content-available-height))] overflow-y-auto p-1"
        >
          <ComboboxItem
            v-for="name in matches"
            :key="name"
            :value="name"
            class="cursor-pointer rounded-md px-3 py-2 break-words data-highlighted:bg-violet-soft data-highlighted:text-violet-ink"
            >{{ name }}</ComboboxItem
          >
          <ComboboxItem
            v-if="custom"
            :value="model.trim()"
            class="cursor-pointer rounded-md px-3 py-2 break-words text-muted-foreground data-highlighted:bg-violet-soft data-highlighted:text-violet-ink"
            >Use “{{ model.trim() }}”</ComboboxItem
          >
          <p v-else-if="!matches.length" class="px-3 py-2 text-muted-foreground">No matching categories</p>
        </ComboboxViewport>
      </ComboboxContent>
    </ComboboxPortal>
  </ComboboxRoot>
</template>
