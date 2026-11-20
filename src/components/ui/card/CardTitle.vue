<script setup>
import { cn } from "@/lib/utils";

const props = defineProps({
  class: {
    type: [Boolean, null, String, Object, Array],
    required: false,
    skipCheck: true,
  },
});
</script>

<template>
  <h3
    data-slot="card-title"
    :class="cn('font-heading text-lg leading-none font-bold tracking-tight', props.class)"
  >
    <slot />
  </h3>
</template>
