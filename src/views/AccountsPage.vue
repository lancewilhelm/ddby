<script setup>
import TastytradePanel from '../components/TastytradePanel.vue'
import BrokerBalance from '../components/BrokerBalance.vue'
import { computed, ref } from 'vue'
import { ArrowRight, CircleAlert, Landmark, Pencil, Plus } from '@lucide/vue'
import Decimal from 'decimal.js'
import { toast } from 'vue-sonner'
import { accountTypeLabel, accountTypes, isLiability } from '../account-types.js'
import { date, money } from '../format.js'
import ManualAccountForm from '../components/ManualAccountForm.vue'
import ChoiceCard from '../components/ChoiceCard.vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Card } from '@/components/ui/card'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { RadioGroup } from '@/components/ui/radio-group'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'

const props = defineProps({ refresh: Function, overview: { type: Object, required: true }, saveAccount: { type: Function, required: true }, saveManualAccount: { type: Function, required: true }, deleteManualAccount: { type: Function, required: true } })
const editing = ref(null)
const adding = ref(false)
const form = ref(null)
const saving = ref(false)
const error = ref('')
const liability = computed(() => isLiability(form.value?.accountType))
const amountPattern = /^-?\d{1,15}(?:\.\d{1,8})?$/
const selected = computed(() => props.overview.accounts.find(account => account.key === editing.value))
const reviewOrder = account => !account.included ? 2 : account.account_type === 'unclassified' ? 0 : 1
const sortedAccounts = computed(() => [...props.overview.accounts].sort((a, b) => reviewOrder(a) - reviewOrder(b)))
const sheetOpen = computed(() => adding.value || !!selected.value)
const balanceSource = computed({ get: () => form.value?.useManual ? 'manual' : 'simplefin', set: value => { form.value.useManual = value === 'manual' } })
const preview = computed(() => {
  if (!selected.value || !form.value || form.value.accountType === 'unclassified' || !form.value.signMode) return null
  if (form.value.useManual && !amountPattern.test(form.value.manualBalance.trim())) return null
  try {
    let value = new Decimal(form.value.useManual ? form.value.manualBalance.trim() : selected.value.balance)
    if (!value.isFinite()) return null
    if (!form.value.useManual && form.value.signMode === 'inverted') value = value.negated()
    return value.toFixed()
  } catch { return null }
})
function edit(account) {
  adding.value = false; editing.value = account.key; error.value = ''
  if (account.source === 'manual') { form.value = null; return }
  form.value = { accountType: account.account_type, included: account.included, signMode: account.sign_mode || '', useManual: account.balance_override !== null, manualBalance: account.balance_override ?? '' }
}
function close() { editing.value = null; adding.value = false; form.value = null; error.value = '' }
function add() { close(); adding.value = true }
function onSheetOpen(open) { if (!open && !saving.value) close() }
function changeType(next) {
  const previous = form.value.accountType
  form.value.accountType = next
  if (next === 'unclassified') form.value.signMode = ''
  else if (isLiability(next) && !isLiability(previous)) form.value.signMode = ''
  else if (!isLiability(next) && (isLiability(previous) || previous === 'unclassified')) form.value.signMode = 'as_reported'
}
async function saveManual(values) {
  error.value = ''; saving.value = true
  try {
    const isNew = adding.value
    await props.saveManualAccount(isNew ? values : { ...values, accountKey: editing.value }, isNew)
    toast.success(isNew ? 'Manual account added.' : 'Manual account updated.')
    close()
  } catch (e) { error.value = e.message }
  finally { saving.value = false }
}
async function deleteManual() {
  error.value = ''; saving.value = true
  try {
    await props.deleteManualAccount(editing.value)
    toast.success('Manual account deleted.')
    close()
  } catch (e) { error.value = e.message }
  finally { saving.value = false }
}
async function save() {
  error.value = ''
  if (form.value.included && form.value.accountType !== 'unclassified' && !form.value.signMode) { error.value = liability.value ? 'Choose how the provider reports money owed.' : 'Choose how to use the reported balance.'; return }
  const balanceOverride = form.value.useManual ? form.value.manualBalance.trim() : null
  if (form.value.useManual && !amountPattern.test(balanceOverride)) { error.value = 'Enter a valid amount, such as 1234.56 or -123.45.'; return }
  saving.value = true
  try {
    await props.saveAccount({ accountKey: editing.value, accountType: form.value.accountType, included: form.value.included, signMode: form.value.signMode || null, balanceOverride })
    toast.success('Account updated.')
    close()
  } catch (e) { error.value = e.message }
  finally { saving.value = false }
}
</script>

<template>
  <section class="space-y-5">
    <div class="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
      <div>
        <h1 class="flex items-center gap-2 text-[28px] font-bold tracking-[-0.04em]">Manage accounts <Badge variant="violet">{{ overview.accounts.length }}</Badge></h1>
        <p class="mt-1 text-sm text-muted-foreground">Choose what counts and how each balance is used.</p>
      </div>
      <Button :disabled="saving" @click="add"><Plus /> Add manual account</Button>
    </div>

    <TastytradePanel :overview="overview" :refresh="refresh" />
    <Card v-if="!overview.accounts.length" class="flex-row items-center gap-3.5 border-dashed border-border p-5 shadow-none">
      <div class="grid size-11 flex-none place-items-center rounded-lg bg-violet-soft text-violet-ink"><Landmark class="size-5" /></div>
      <div>
        <strong class="text-sm">No accounts to manage yet</strong>
        <p class="mt-1 text-xs text-muted-foreground"><RouterLink to="/settings" class="underline">Connect a provider in Settings</RouterLink> or add an account manually.</p>
      </div>
    </Card>

    <div v-else class="grid gap-3">
      <Card v-for="account in sortedAccounts" :key="account.key" :class="['flex-row flex-wrap items-center gap-3.5 p-4 sm:flex-nowrap sm:p-5', { 'border-border shadow-none opacity-75 dark:border-border': !account.included }]">
        <div class="grid size-11 flex-none place-items-center rounded-lg bg-violet-soft text-violet-ink"><Landmark class="size-5" /></div>
        <div class="grid min-w-0 flex-1 gap-1">
          <strong class="text-sm [overflow-wrap:anywhere]">{{ account.name }}</strong>
          <span class="text-xs text-muted-foreground">{{ account.institution || (account.source === 'manual' ? 'Manual account' : 'Connected account') }}</span>
          <div class="mt-0.5 flex flex-wrap gap-1.5">
            <Badge v-if="account.source === 'manual'" variant="violet">Manual</Badge>
            <Badge :variant="account.account_type === 'unclassified' ? 'warning' : 'secondary'">{{ accountTypeLabel(account.account_type) }}</Badge>
            <Badge v-if="!account.included" variant="destructive">Excluded</Badge>
            <Badge v-if="account.balance_override !== null" variant="secondary">Manual balance</Badge>
          </div>
        </div>
        <div class="ml-14 grid gap-1 sm:ml-0 sm:text-right">
          <strong class="text-sm">{{ money(account.balance_override ?? account.balance, account.currency) }}</strong>
          <span v-if="account.source === 'manual'" class="text-xs text-muted-foreground">Updated {{ date(account.balance_date) }}</span>
          <BrokerBalance v-else-if="account.source === 'tastytrade'" :account="account" />
          <span v-else-if="account.balance_override !== null" class="text-xs text-muted-foreground">SimpleFIN: {{ money(account.balance, account.currency) }}</span>
          <span v-else class="text-xs text-muted-foreground">SimpleFIN · {{ date(account.balance_date) }}</span>
        </div>
        <Button variant="outline" size="sm" class="ml-auto sm:ml-2" :disabled="saving" @click="edit(account)"><Pencil /> Edit<span class="sr-only"> {{ account.name }}</span></Button>
      </Card>
    </div>

    <Sheet :open="sheetOpen" @update:open="onSheetOpen">
      <SheetContent class="gap-0">
        <!-- Add or edit a manual account -->
        <template v-if="adding || selected?.source === 'manual'">
          <SheetHeader class="border-b-2 border-edge p-6">
            <SheetTitle>{{ adding ? 'Add a manual account' : 'Edit manual account' }}</SheetTitle>
            <SheetDescription>You can update the balance whenever you need to.</SheetDescription>
          </SheetHeader>
          <ManualAccountForm :key="editing ?? 'new'" :account="adding ? null : selected" :saving="saving" :error="error" @save="saveManual" @cancel="close" @delete="deleteManual" />
        </template>

        <!-- Configure a connected account -->
        <form v-else-if="selected && form" class="flex min-h-full flex-col" @submit.prevent="save">
          <SheetHeader class="border-b-2 border-edge p-6">
            <SheetTitle>Make it make sense.</SheetTitle>
            <SheetDescription>{{ selected.name }} · your choices stay put when you sync.</SheetDescription>
          </SheetHeader>

          <div class="grid gap-6 p-6">
            <p v-if="selected.source === 'tastytrade' && selected.account_type === 'unclassified'" class="text-sm text-muted-foreground">
              Exclude any SimpleFIN duplicates before including this account.
              <template v-if="overview.accounts.some(a => a.source === 'manual' && a.account_type === 'investment' && a.currency === 'USD')">
                If you already track it manually, cancel and choose <strong>Match manual accounts</strong> to keep the existing entry.
              </template>
            </p>
            <div class="grid gap-2">
              <Label for="account-type">Account type</Label>
              <Select :model-value="form.accountType" :disabled="saving" @update:model-value="changeType">
                <SelectTrigger id="account-type" class="w-full"><SelectValue /></SelectTrigger>
                <SelectContent><SelectItem v-for="type in accountTypes" :key="type.value" :value="type.value">{{ type.label }}</SelectItem></SelectContent>
              </Select>
            </div>

            <div class="flex items-start justify-between gap-4 rounded-lg border-2 border-border bg-muted p-4">
              <div class="grid gap-1">
                <Label for="account-included">Include in tracked net worth</Label>
                <p class="text-xs leading-relaxed text-muted-foreground">Exclude duplicates or accounts you don’t want counted.</p>
              </div>
              <Switch id="account-included" v-model="form.included" :disabled="saving" />
            </div>

            <div v-if="form.accountType !== 'unclassified'" class="grid gap-2.5" role="group" aria-labelledby="sign-mode-label">
              <Label id="sign-mode-label">{{ liability ? 'When you owe money, the provider reports the balance as:' : 'How should DDBY use the reported balance?' }}</Label>
              <RadioGroup v-model="form.signMode" :disabled="saving" class="grid-cols-2">
                <ChoiceCard value="as_reported">{{ liability ? 'Negative' : 'As reported' }}</ChoiceCard>
                <ChoiceCard value="inverted">{{ liability ? 'Positive' : 'Reverse the sign' }}</ChoiceCard>
              </RadioGroup>
              <p class="text-xs leading-relaxed text-muted-foreground">{{ liability ? 'This also handles a credit balance in the opposite direction.' : 'A negative amount reduces net worth; a positive amount adds to it.' }}</p>
            </div>

            <div class="grid gap-2.5" role="group" aria-labelledby="balance-source-label">
              <Label id="balance-source-label">Balance to use</Label>
              <RadioGroup v-model="balanceSource" :disabled="saving" class="grid-cols-2">
                <ChoiceCard value="simplefin">{{ selected.source === 'tastytrade' ? 'Net Liq' : 'SimpleFIN balance' }}</ChoiceCard>
                <ChoiceCard value="manual">Manual balance</ChoiceCard>
              </RadioGroup>
              <div v-if="form.useManual" class="mt-1 grid gap-2">
                <Label for="manual-balance">Signed amount · {{ selected.currency }}</Label>
                <Input id="manual-balance" v-model="form.manualBalance" :disabled="saving" inputmode="decimal" placeholder="e.g. 1250.00 or -250.00" autocomplete="off" />
                <p class="text-xs leading-relaxed text-muted-foreground">Use a positive amount for an asset or credit, and a negative amount for money owed. This fixed amount won’t update when you sync.</p>
              </div>
            </div>

            <div v-if="preview !== null && form.included" class="flex items-center justify-between gap-4 rounded-lg border-2 border-edge bg-lime px-4 py-3 text-sm text-[#201d2b]">
              <span>Contribution to tracked net worth</span><strong class="font-heading text-base">{{ money(preview, selected.currency) }}</strong>
            </div>
            <div v-else-if="!form.included" class="rounded-lg border-2 border-dashed border-border px-4 py-3 text-sm text-muted-foreground">Excluded from tracked net worth</div>

            <Alert v-if="error" variant="destructive"><CircleAlert /><AlertDescription>{{ error }}</AlertDescription></Alert>
          </div>

          <SheetFooter class="flex-row border-t-2 border-edge p-6">
            <Button type="submit" :disabled="saving">{{ saving ? 'Saving…' : 'Save account' }} <ArrowRight /></Button>
            <Button type="button" variant="outline" :disabled="saving" @click="close">Cancel</Button>
          </SheetFooter>
        </form>
      </SheetContent>
    </Sheet>
  </section>
</template>
