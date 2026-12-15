<script setup>
import { computed } from 'vue'
import {
  ArrowLeftRight,
  Baby,
  Banknote,
  Car,
  CircleDashed,
  Clapperboard,
  Coffee,
  Fuel,
  Gift,
  GraduationCap,
  HandCoins,
  HeartPulse,
  House,
  PawPrint,
  Plane,
  Receipt,
  Repeat,
  ShoppingBag,
  ShoppingCart,
  Tag,
  Utensils,
  Wrench,
} from '@lucide/vue'
import { categoryIcon, categoryTone, uncategorized } from '../categories.js'

const props = defineProps({ category: String, iconOnly: Boolean })
const icons = {
  'arrow-left-right': ArrowLeftRight,
  baby: Baby,
  banknote: Banknote,
  car: Car,
  'circle-dashed': CircleDashed,
  clapperboard: Clapperboard,
  coffee: Coffee,
  fuel: Fuel,
  gift: Gift,
  'graduation-cap': GraduationCap,
  'hand-coins': HandCoins,
  'heart-pulse': HeartPulse,
  house: House,
  'paw-print': PawPrint,
  plane: Plane,
  receipt: Receipt,
  repeat: Repeat,
  'shopping-bag': ShoppingBag,
  'shopping-cart': ShoppingCart,
  tag: Tag,
  utensils: Utensils,
  wrench: Wrench,
}
const tones = {
  spending: 'border-violet/30 bg-violet-soft text-violet-ink',
  income: 'border-success-ink/25 bg-success text-success-ink',
  transfer: 'border-border bg-muted text-muted-foreground',
  none: 'border-dashed border-warning-ink bg-warning text-warning-ink',
}
const icon = computed(() => icons[categoryIcon(props.category)])
const label = computed(() => (uncategorized(props.category) ? 'Uncategorized' : props.category))
</script>
<template>
  <span
    v-if="iconOnly"
    :class="['grid size-8 flex-none place-items-center rounded-md border-[1.5px]', tones[categoryTone(category)]]"
    :title="label"
    ><component :is="icon" class="size-4" aria-hidden="true"
  /></span>
  <span
    v-else
    :class="[
      'inline-flex h-6 max-w-48 items-center gap-1.5 rounded-md border-[1.5px] pr-2 pl-1.5 text-xs font-bold',
      tones[categoryTone(category)],
    ]"
    ><component :is="icon" class="size-3.5 flex-none" aria-hidden="true" /><span class="truncate">{{ label }}</span></span
  >
</template>
