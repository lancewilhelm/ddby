<script setup>
import { money } from '../format.js'
defineProps({ account: Object })
</script>
<template>
  <div class="grid gap-1 whitespace-normal text-xs text-muted-foreground">
    <span>tastytrade · Net Liq {{ account.balance_override !== null ? money(account.balance) : '' }}</span>
    <span v-if="account.available_balance != null">Available to withdraw {{ money(account.available_balance) }}</span>
    <span>{{ new Date(account.balance_date * 1000).toLocaleString() }}</span>
    <span v-if="account.broker_warning" class="max-w-52 text-destructive">{{ account.broker_warning }}</span>
  </div>
</template>
