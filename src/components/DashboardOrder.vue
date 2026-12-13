<script setup>
import { computed, ref } from 'vue'
import { ArrowDown, ArrowUp, GripVertical } from '@lucide/vue'
import { Button } from '@/components/ui/button'

const props = defineProps({ names: Object, label: String, order: Array, hidden: Array })
const emit = defineEmits(['update:order', 'update:hidden'])
const drag = ref(null)
const message = ref('')
const list = ref(null)

function reordered(from, to) {
  const result = [...props.order]
  const [item] = result.splice(from, 1)
  result.splice(to, 0, item)
  return result
}

const displayed = computed(() => (drag.value ? reordered(drag.value.from, drag.value.to) : props.order))

function move(from, to) {
  if (from === to || to < 0 || to >= props.order.length) return
  emit('update:order', reordered(from, to))
  message.value = props.names[props.order[from]] + ' moved to position ' + (to + 1)
}

function start(event, index) {
  if (event.button !== 0 || !event.isPrimary || drag.value) return
  // Capture on the stable list, since Vue moves the handle during preview.
  list.value.setPointerCapture(event.pointerId)
  const centers = Array.from(list.value.children, (el) => {
    const box = el.getBoundingClientRect()
    return box.top + box.height / 2
  })
  drag.value = { id: event.pointerId, from: index, to: index, centers }
}
function preview(event) {
  if (drag.value?.id !== event.pointerId) return
  const centers = drag.value.centers
  drag.value.to = centers.reduce(
    (best, y, i) => (Math.abs(y - event.clientY) < Math.abs(centers[best] - event.clientY) ? i : best),
    0,
  )
}
function finish(event) {
  if (drag.value?.id !== event.pointerId) return
  preview(event)
  const { from, to } = drag.value
  drag.value = null
  move(from, to)
}
function toggle(id) {
  emit(
    'update:hidden',
    props.hidden.includes(id) ? props.hidden.filter((item) => item !== id) : [...props.hidden, id],
  )
}
</script>

<template>
  <ol
    ref="list"
    :aria-label="label"
    class="grid gap-1"
    :class="{ 'select-none': drag }"
    @pointermove="preview"
    @pointerup="finish"
    @lostpointercapture="drag = null"
    @pointercancel="drag = null"
    @keydown.esc="drag = null"
  >
    <li
      v-for="(id, i) in displayed"
      :key="id"
      class="flex min-h-11 items-center gap-1 rounded-lg pr-1 sm:gap-2"
      :class="drag?.to === i ? 'bg-violet-soft ring-2 ring-violet' : 'bg-muted/60'"
    >
      <span
        aria-hidden="true"
        class="grid size-10 shrink-0 cursor-grab touch-none select-none place-items-center text-muted-foreground active:cursor-grabbing"
        @pointerdown.prevent="start($event, i)"
      >
        <GripVertical class="size-5" />
      </span>
      <strong class="min-w-0 flex-1 text-sm" :class="{ 'text-muted-foreground': hidden?.includes(id) }">{{
        names[id]
      }}</strong>
      <Button
        variant="ghost"
        size="icon"
        :aria-label="'Move ' + names[id] + ' up'"
        :disabled="i === 0"
        @click="move(i, i - 1)"
        ><ArrowUp
      /></Button>
      <Button
        variant="ghost"
        size="icon"
        :aria-label="'Move ' + names[id] + ' down'"
        :disabled="i === order.length - 1"
        @click="move(i, i + 1)"
        ><ArrowDown
      /></Button>
      <Button
        v-if="hidden"
        variant="ghost"
        size="sm"
        class="w-14"
        :aria-label="(hidden.includes(id) ? 'Show ' : 'Hide ') + names[id]"
        @click="toggle(id)"
      >
        {{ hidden.includes(id) ? 'Show' : 'Hide' }}
      </Button>
    </li>
  </ol>
  <span class="sr-only" aria-live="polite">{{ message }}</span>
</template>
