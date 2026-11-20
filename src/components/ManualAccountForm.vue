<script setup>
import { computed, reactive } from 'vue'
import { ArrowRight, CircleAlert, Trash2 } from '@lucide/vue'
import { accountTypes } from '../account-types.js'
import { money } from '../format.js'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { SheetFooter } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'

const props = defineProps({ account: { type: Object, default: null }, saving: Boolean, error: { type: String, default: '' } })
const emit = defineEmits(['save', 'cancel', 'delete'])
const form = reactive({
  name: props.account?.name ?? '',
  institution: props.account?.institution ?? '',
  currency: props.account?.currency ?? 'USD',
  balance: props.account?.balance ?? '',
  accountType: props.account?.account_type ?? 'unclassified',
  included: props.account?.included ?? true,
})
const amountPattern = /^-?\d{1,15}(?:\.\d{1,8})?$/
const preview = computed(() => amountPattern.test(form.balance.trim()) && /^[A-Za-z]{3}$/.test(form.currency.trim()) ? money(form.balance.trim(), form.currency.trim().toUpperCase()) : null)
function submit() {
  emit('save', { name: form.name.trim(), institution: form.institution.trim(), currency: form.currency.trim().toUpperCase(), balance: form.balance.trim(), accountType: form.accountType, included: form.included })
}
</script>

<template>
  <form class="flex flex-1 flex-col" @submit.prevent="submit">
    <div class="grid gap-5 p-6">
      <div class="grid gap-4 sm:grid-cols-2">
        <div class="grid gap-2 sm:col-span-2">
          <Label for="manual-name">Account name</Label>
          <Input id="manual-name" v-model="form.name" :disabled="saving" maxlength="120" required placeholder="e.g. tastytrade net liquidation" />
        </div>
        <div class="grid gap-2 sm:col-span-2">
          <Label for="manual-institution">Institution <span class="font-normal text-muted-foreground">(optional)</span></Label>
          <Input id="manual-institution" v-model="form.institution" :disabled="saving" maxlength="120" placeholder="e.g. tastytrade" />
        </div>
        <div class="grid gap-2">
          <Label for="manual-type">Account type</Label>
          <Select v-model="form.accountType" :disabled="saving">
            <SelectTrigger id="manual-type" class="w-full"><SelectValue /></SelectTrigger>
            <SelectContent><SelectItem v-for="type in accountTypes" :key="type.value" :value="type.value">{{ type.label }}</SelectItem></SelectContent>
          </Select>
        </div>
        <div class="grid gap-2">
          <Label for="manual-currency">Currency</Label>
          <Input id="manual-currency" v-model="form.currency" :disabled="saving" maxlength="3" required placeholder="USD" autocapitalize="characters" class="uppercase" />
        </div>
        <div class="grid gap-2 sm:col-span-2">
          <Label for="manual-balance-input">Current balance</Label>
          <Input id="manual-balance-input" v-model="form.balance" :disabled="saving" inputmode="decimal" required placeholder="e.g. 1250.00 or -250.00" autocomplete="off" />
          <p class="text-xs leading-relaxed text-muted-foreground">Enter a positive amount for an asset or credit, and a negative amount for money owed. This balance updates only when you edit it.</p>
        </div>
      </div>

      <div class="flex items-start justify-between gap-4 rounded-lg border-2 border-border bg-muted p-4">
        <div class="grid gap-1">
          <Label for="manual-included">Include in tracked net worth</Label>
          <p class="text-xs leading-relaxed text-muted-foreground">Exclude duplicate SimpleFIN accounts separately to avoid counting them twice.</p>
        </div>
        <Switch id="manual-included" v-model="form.included" :disabled="saving" />
      </div>

      <div v-if="preview !== null && form.included && form.accountType !== 'unclassified'" class="flex items-center justify-between gap-4 rounded-lg border-2 border-edge bg-lime px-4 py-3 text-sm text-[#201d2b]">
        <span>Contribution to tracked net worth</span><strong class="font-heading text-base">{{ preview }}</strong>
      </div>
      <div v-else-if="!form.included" class="rounded-lg border-2 border-dashed border-border px-4 py-3 text-sm text-muted-foreground">Excluded from tracked net worth</div>

      <Alert v-if="error" variant="destructive"><CircleAlert /><AlertDescription>{{ error }}</AlertDescription></Alert>
    </div>

    <SheetFooter class="flex-row flex-wrap items-center border-t-2 border-edge p-6">
      <Button type="submit" :disabled="saving">{{ saving ? 'Saving…' : account ? 'Save account' : 'Add account' }} <ArrowRight /></Button>
      <Button type="button" variant="outline" :disabled="saving" @click="emit('cancel')">Cancel</Button>
      <AlertDialog v-if="account">
        <AlertDialogTrigger as-child>
          <Button type="button" variant="ghost" class="ml-auto text-destructive hover:text-destructive" :disabled="saving"><Trash2 /> Delete</Button>
        </AlertDialogTrigger>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>Delete “{{ account.name }}”?</AlertDialogTitle>
            <AlertDialogDescription>This manual account will be removed from tracked net worth. Past snapshots that included it are kept.</AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>Keep account</AlertDialogCancel>
            <AlertDialogAction :class="buttonVariants({ variant: 'destructive' })" @click="emit('delete')">Delete account</AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </SheetFooter>
  </form>
</template>
