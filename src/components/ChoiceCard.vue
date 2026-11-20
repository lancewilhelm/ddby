<script setup>
import { useId } from 'vue'
import { Label } from '@/components/ui/label'
import { RadioGroupItem } from '@/components/ui/radio-group'

// A radio option rendered as a selectable card; the checked card gets the ink edge.
defineProps({ value: { type: String, required: true } })
const id = useId()
</script>

<template>
  <Label :for="id" class="flex cursor-pointer items-center gap-2.5 rounded-lg border-2 border-border bg-card px-3 py-3 text-sm font-medium transition-[border-color,box-shadow] hover:bg-muted has-data-[state=checked]:border-edge has-data-[state=checked]:shadow-brutal-sm">
    <RadioGroupItem :id="id" :value="value" />
    <slot />
  </Label>
</template>
