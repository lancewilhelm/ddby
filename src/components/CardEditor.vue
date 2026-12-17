<script setup>
import { computed, reactive, ref, watch } from 'vue'
import { ArrowRight, CircleAlert, Plus, Trash2 } from '@lucide/vue'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { AlertDialog, AlertDialogAction, AlertDialogCancel, AlertDialogContent, AlertDialogDescription, AlertDialogFooter, AlertDialogHeader, AlertDialogTitle, AlertDialogTrigger } from '@/components/ui/alert-dialog'
import { Button, buttonVariants } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Select, SelectContent, SelectItem, SelectTrigger, SelectValue } from '@/components/ui/select'
import { Sheet, SheetContent, SheetDescription, SheetFooter, SheetHeader, SheetTitle } from '@/components/ui/sheet'
import { Switch } from '@/components/ui/switch'
import { MONTHS, amountText, dollars, periodLabel } from '../cards.js'
import { date } from '../format.js'
import { read } from '../workspace.js'

// target is either a linked card from the report or an unlinked candidate account.
const props = defineProps({ open: Boolean, target: Object, products: Array, periods: Array })
const emit = defineEmits(['update:open', 'changed'])

const linked = computed(() => !!props.target?.product)
const form = reactive({ product: '', owner: '', anniversary: '1', fee: '' })
const amounts = ref({})
const custom = reactive({ name: '', amount: '', period: 'monthly', pattern: '' })
const saving = ref(false)
const error = ref('')

// Reset the form only when a different account opens, so a reload after a
// benefit edit doesn't throw away what is being typed in the setup fields.
watch(
  () => props.target?.account,
  () => {
    const t = props.target
    if (!t) return
    Object.assign(form, {
      product: t.product || t.suggested || 'custom',
      owner: t.owner || '',
      anniversary: String(t.anniversary || 1),
      fee: t.product && t.fee !== t.defaultFee ? t.fee : '',
    })
    Object.assign(custom, { name: '', amount: '', period: 'monthly', pattern: '' })
    error.value = ''
  },
  { immediate: true },
)
watch(
  () => props.target?.benefits,
  (benefits) => {
    amounts.value = Object.fromEntries((benefits || []).map((b) => [b.id, b.baseAmount !== b.defaultAmount ? b.baseAmount : '']))
  },
  { immediate: true },
)

const product = computed(() => props.products.find((p) => p.id === form.product))
const productName = computed(() => props.products.find((p) => p.id === props.target?.suggested)?.name)

async function run(work) {
  saving.value = true
  error.value = ''
  try {
    await work()
    emit('changed')
    return true
  } catch (e) {
    error.value = e.message
    return false
  } finally {
    saving.value = false
  }
}
const saveLink = () =>
  run(() => read('cards/link', { account: props.target.account, product: form.product, owner: form.owner, anniversary: Number(form.anniversary), fee: form.fee }, 'PUT'))
const saveBenefit = (b, changes) =>
  run(() => read('cards/benefit', { account: props.target.account, benefit: b.id, amount: amounts.value[b.id] ?? '', hidden: !b.tracked, ...changes }, 'PUT'))
async function addCustom() {
  if (await run(() => read('cards/custom', { account: props.target.account, ...custom }))) Object.assign(custom, { name: '', amount: '', pattern: '' })
}
const deleteCustom = (b) => run(() => read('cards/custom', { account: props.target.account, benefit: b.id }, 'DELETE'))
const deleteUse = (use) => run(() => read('cards/uses', { id: Number(use.id) }, 'DELETE'))
async function unlink() {
  if (await run(() => read('cards/link', { account: props.target.account }, 'DELETE'))) emit('update:open', false)
}
</script>

<template>
  <Sheet :open="open" @update:open="emit('update:open', $event)">
    <SheetContent class="gap-0 overflow-y-auto sm:max-w-xl">
      <form v-if="target" class="flex min-h-full flex-col" @submit.prevent="saveLink">
        <SheetHeader class="border-b-2 border-edge p-6">
          <SheetTitle>{{ linked ? target.productName : 'Track this card' }}</SheetTitle>
          <SheetDescription>{{ target.name }} · {{ target.institution }}</SheetDescription>
        </SheetHeader>

        <div class="grid gap-5 p-6">
          <div class="grid gap-2">
            <Label for="card-product">Card product</Label>
            <Select v-model="form.product" :disabled="saving">
              <SelectTrigger id="card-product" class="w-full"><SelectValue /></SelectTrigger>
              <SelectContent><SelectItem v-for="p in products" :key="p.id" :value="p.id">{{ p.name }}</SelectItem></SelectContent>
            </Select>
            <p v-if="!linked && productName && form.product === target.suggested" class="text-xs text-positive">Suggested from the account name “{{ target.name }}”.</p>
            <p v-else-if="form.product === 'custom'" class="text-xs text-muted-foreground">Add this card’s benefits yourself after you save it.</p>
          </div>
          <div class="grid gap-2">
            <Label for="card-owner">Owner <span class="font-normal text-muted-foreground">(optional)</span></Label>
            <Input id="card-owner" v-model="form.owner" :disabled="saving" maxlength="40" placeholder="Such as Lance or Partner" autocomplete="off" />
          </div>
          <div class="grid grid-cols-2 gap-3">
            <div class="grid gap-2">
              <Label for="card-anniversary">Card anniversary</Label>
              <Select v-model="form.anniversary" :disabled="saving">
                <SelectTrigger id="card-anniversary" class="w-full"><SelectValue /></SelectTrigger>
                <SelectContent><SelectItem v-for="(m, i) in MONTHS" :key="m" :value="String(i + 1)">{{ m }}</SelectItem></SelectContent>
              </Select>
            </div>
            <div class="grid gap-2">
              <Label for="card-fee">Annual fee</Label>
              <Input id="card-fee" v-model="form.fee" :disabled="saving" inputmode="decimal" :placeholder="product ? dollars(product.fee) : ''" autocomplete="off" />
            </div>
          </div>
          <p class="-mt-2 text-xs leading-relaxed text-muted-foreground">The anniversary month sets when cardmember-year benefits reset. Most Amex credits reset on the calendar instead. Leave the fee blank to use the usual fee.</p>
          <Alert v-if="error" variant="destructive"><CircleAlert /><AlertDescription>{{ error }}</AlertDescription></Alert>
        </div>

        <template v-if="linked">
          <section class="grid gap-3 border-t-2 border-edge p-6">
            <div>
              <h3 class="text-base font-bold">Benefits</h3>
              <p class="text-xs text-muted-foreground">Change an amount if your issuer changes it. Turn off anything you don’t use, so that it stays out of your totals.</p>
            </div>
            <div v-for="b in target.benefits" :key="b.id" class="flex flex-wrap items-center gap-3 border-t border-border pt-3 first-of-type:border-t-0 first-of-type:pt-0">
              <Switch :model-value="b.tracked" :disabled="saving" :aria-label="`Track ${b.name}`" @update:model-value="saveBenefit(b, { hidden: !$event })" />
              <div class="min-w-0 flex-1" :class="!b.tracked && 'text-muted-foreground'">
                <div class="font-bold">{{ b.name }}</div>
                <div class="text-xs text-muted-foreground">
                  {{ periodLabel(b) }} ·
                  <span v-if="b.patterns.length" class="font-mono">{{ b.patterns.join(', ') }}</span>
                  <span v-else>logged by hand</span>
                </div>
              </div>
              <Input v-if="b.unit === 'usd'" v-model="amounts[b.id]" class="h-8 w-24 font-mono text-sm" inputmode="decimal" :placeholder="b.defaultAmount" :aria-label="`${b.name} amount`" :disabled="saving" @change="saveBenefit(b)" />
              <span v-else class="w-24 text-right text-xs text-muted-foreground">{{ amountText(b, b.amount) }}</span>
              <Button v-if="b.custom" type="button" variant="ghost" size="icon-sm" :aria-label="`Delete ${b.name}`" :disabled="saving" @click="deleteCustom(b)"><Trash2 /></Button>
            </div>
          </section>

          <section class="grid gap-3 border-t-2 border-edge p-6">
            <h3 class="text-base font-bold">Add a custom benefit</h3>
            <div class="grid grid-cols-2 gap-3">
              <div class="col-span-2 grid gap-2">
                <Label for="custom-name">Name</Label>
                <Input id="custom-name" v-model="custom.name" maxlength="60" placeholder="Such as Cell phone protection" autocomplete="off" />
              </div>
              <div class="grid gap-2">
                <Label for="custom-amount">Amount</Label>
                <Input id="custom-amount" v-model="custom.amount" inputmode="decimal" placeholder="25" autocomplete="off" />
              </div>
              <div class="grid gap-2">
                <Label for="custom-period">Resets</Label>
                <Select v-model="custom.period">
                  <SelectTrigger id="custom-period" class="w-full"><SelectValue /></SelectTrigger>
                  <SelectContent><SelectItem v-for="p in periods" :key="p" :value="p">{{ periodLabel({ period: p }) }}</SelectItem></SelectContent>
                </Select>
              </div>
              <div class="col-span-2 grid gap-2">
                <Label for="custom-pattern">Statement text <span class="font-normal text-muted-foreground">(optional)</span></Label>
                <Input id="custom-pattern" v-model="custom.pattern" maxlength="60" placeholder="Text in the credit’s description, such as Hotel Credit" autocomplete="off" />
              </div>
            </div>
            <Button type="button" variant="outline" class="justify-self-start" :disabled="saving || !custom.name || !custom.amount" @click="addCustom"><Plus /> Add benefit</Button>
          </section>

          <section v-if="target.recent.length" class="grid gap-2 border-t-2 border-edge p-6">
            <h3 class="text-base font-bold">Recent credits</h3>
            <div v-for="use in target.recent" :key="(use.manual ? 'm' : 't') + use.id" class="flex flex-wrap items-center gap-x-3 gap-y-1 border-t border-border pt-2 text-sm first-of-type:border-t-0">
              <span class="min-w-0 flex-1">
                <span :class="!use.manual && 'font-mono text-xs'">{{ use.manual ? use.description || 'Logged by hand' : use.description }}</span>
                <span class="block text-xs text-muted-foreground">{{ use.benefitName }} · {{ date(use.posted) }}<template v-if="use.manual"> · logged by hand</template></span>
              </span>
              <strong class="text-positive">+{{ amountText(use, use.amount, target.currency) }}</strong>
              <Button v-if="use.manual" type="button" variant="ghost" size="icon-sm" :aria-label="`Remove ${use.benefitName} use`" :disabled="saving" @click="deleteUse(use)"><Trash2 /></Button>
            </div>
          </section>
        </template>

        <SheetFooter class="mt-auto flex-row flex-wrap items-center border-t-2 border-edge p-6">
          <Button type="submit" :disabled="saving">{{ saving ? 'Saving…' : linked ? 'Save card' : 'Track card' }} <ArrowRight /></Button>
          <Button type="button" variant="outline" :disabled="saving" @click="emit('update:open', false)">Close</Button>
          <AlertDialog v-if="linked">
            <AlertDialogTrigger as-child>
              <Button type="button" variant="ghost" class="ml-auto text-destructive hover:text-destructive" :disabled="saving"><Trash2 /> Stop tracking</Button>
            </AlertDialogTrigger>
            <AlertDialogContent>
              <AlertDialogHeader>
                <AlertDialogTitle>Stop tracking {{ target.productName }}?</AlertDialogTitle>
                <AlertDialogDescription>DDBY removes this card’s owner, amounts, custom benefits and the uses you logged by hand. Your transactions stay as they are.</AlertDialogDescription>
              </AlertDialogHeader>
              <AlertDialogFooter>
                <AlertDialogCancel>Keep tracking</AlertDialogCancel>
                <AlertDialogAction :class="buttonVariants({ variant: 'destructive' })" @click="unlink">Stop tracking</AlertDialogAction>
              </AlertDialogFooter>
            </AlertDialogContent>
          </AlertDialog>
        </SheetFooter>
      </form>
    </SheetContent>
  </Sheet>
</template>
