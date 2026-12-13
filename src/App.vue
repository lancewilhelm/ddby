<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import { RouterLink, RouterView, useRoute } from 'vue-router'
import { Popover, PopoverContent, PopoverTrigger } from '@/components/ui/popover'
import { CalendarDays, Inbox, Menu, ChartColumn, History, CircleAlert, Landmark, TriangleAlert, LayoutDashboard, Monitor, Moon, Sun, WalletCards, X } from '@lucide/vue'
import { toast } from 'vue-sonner'
import { Alert, AlertDescription, AlertTitle } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Toaster } from '@/components/ui/sonner'
import { Tooltip, TooltipContent, TooltipProvider, TooltipTrigger } from '@/components/ui/tooltip'

const route = useRoute()
const overview = ref({ accounts: [], imports: [], transactionCount: 0, configured: null, netWorth: { groups: [], included: 0, unclassified: 0, excluded: 0, invalid: 0 } })
const loading = ref(true)
const busy = ref('')
const error = ref('')
const warnings = ref([])
const THEMES = [
  { value: 'light', label: 'Light', icon: Sun },
  { value: 'dark', label: 'Dark', icon: Moon },
  { value: 'system', label: 'System', icon: Monitor },
]
function savedTheme() {
  try {
    const saved = localStorage.getItem('ddby-theme') ?? localStorage.getItem('ledger-theme')
    return THEMES.some(option => option.value === saved) ? saved : 'system'
  } catch { return 'system' }
}
const theme = ref(savedTheme())
// 'system' follows the OS live, including automatic light/dark switching during the day.
const systemQuery = matchMedia('(prefers-color-scheme: dark)')
const systemDark = ref(systemQuery.matches)
const onSystemChange = event => { systemDark.value = event.matches }
systemQuery.addEventListener('change', onSystemChange)
onUnmounted(() => systemQuery.removeEventListener('change', onSystemChange))
const dark = computed(() => theme.value === 'dark' || (theme.value === 'system' && systemDark.value))
watch(dark, value => document.documentElement.classList.toggle('dark', value), { immediate: true })
watch(theme, value => { try { localStorage.setItem('ddby-theme', value) } catch {} })
const currentTheme = computed(() => THEMES.find(option => option.value === theme.value))
const nextTheme = computed(() => THEMES[(THEMES.indexOf(currentTheme.value) + 1) % THEMES.length])

const menu = ref(false)
const navItems = [
  { to: '/', name: 'overview', label: 'Overview', icon: LayoutDashboard },
  { to: '/accounts', name: 'accounts', label: 'Accounts', icon: Landmark },
  { to: '/transactions', name: 'transactions', label: 'Transactions', icon: WalletCards },
  { to: '/insights', name: 'insights', label: 'Insights', icon: ChartColumn },
  { to: '/review', name: 'review', label: 'Review', icon: Inbox },
  { to: '/planning', name: 'planning', label: 'Planning', icon: CalendarDays },
  { to: '/activity', name: 'activity', label: 'Sync activity', icon: History },
]
const pageLabel = computed(() => navItems.find(item => item.name === route.name)?.label ?? 'Overview')

async function api(path, options) {
  const response = await fetch(path, options)
  const result = await response.json()
  if (!response.ok) throw new Error(result.error || 'Something went wrong.')
  return result
}
let revision = 0
async function loadOverview(background = false) {
  const request = ++revision
  const next = await api('/api/overview')
  if (request === revision && (!background || JSON.stringify(next) !== JSON.stringify(overview.value))) overview.value = next
}
const refreshTimer = setInterval(() => {
  if (!document.hidden && !busy.value && !loading.value) loadOverview(true).catch(() => {})
}, 60000)
onUnmounted(() => clearInterval(refreshTimer))
async function connectSimpleFin(token) {
  busy.value = 'setup'
  error.value = ''
  try {
    const response = await fetch('/api/simplefin/setup', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ token }),
    }).catch(() => null)
    if (!response) throw new Error('Connection interrupted. Refresh the page to check whether setup finished.')
    const result = await response.json().catch(() => null)
    if (!response.ok || !result?.configured) {
      if (response.status === 409) await Promise.allSettled([loadOverview()])
      throw new Error(result?.error || 'Could not confirm setup. Refresh the page before trying again.')
    }
    revision++
    overview.value = { ...overview.value, configured: true }
    toast.success('SimpleFIN connected. Select Sync accounts to import your data.')
  } finally {
    busy.value = ''
  }
}
async function saveAccount(settings) {
  await api('/api/account-settings', { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(settings) })
  try { await loadOverview() } catch { error.value = 'Account saved, but the overview could not refresh. Reload the page to try again.' }
}
async function saveManualAccount(settings, isNew) {
  await api('/api/manual-accounts', { method: isNew ? 'POST' : 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(settings) })
  try { await loadOverview() } catch { error.value = 'Account saved, but the overview could not refresh. Reload the page to try again.' }
}
async function deleteManualAccount(accountKey) {
  await api('/api/manual-accounts', { method: 'DELETE', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ accountKey }) })
  try { await loadOverview() } catch { error.value = 'Account deleted, but the overview could not refresh. Reload the page to try again.' }
}
async function run(action) {
  busy.value = action; error.value = ''; warnings.value = []
  try {
    const result = await api(`/api/${action}`, { method: 'POST' })
    await loadOverview()
    if (result.warnings?.length) warnings.value = result.warnings
    else toast.success(action === 'sync' ? 'Your accounts are up to date.' : 'Another month of history has been requested.')
  } catch (e) {
    error.value = e.message
    // Earlier chunks may have succeeded even if a later request failed.
    await Promise.allSettled([loadOverview()])
  } finally { busy.value = '' }
}
onMounted(async () => { try { await loadOverview() } catch (e) { error.value = e.message } finally { loading.value = false } })

const navClass = active => [
  'flex md:h-11 items-center gap-3 rounded-lg border-2 md:px-3 text-sm font-semibold transition-[background-color,color,box-shadow]',
  active
    ? 'border-edge bg-lime text-[#201d2b] shadow-brutal-sm dark:border-lime'
    : 'border-transparent text-muted-foreground hover:bg-muted hover:text-foreground',
]
</script>

<template>
  <TooltipProvider :delay-duration="200">
    <div class="min-h-screen md:flex">
      <!-- Desktop sidebar -->
      <aside class="fixed inset-y-0 left-0 z-10 hidden w-60 flex-col overflow-y-auto border-r-2 border-edge bg-card px-5 pt-8 pb-5 md:flex">
        <RouterLink to="/" class="flex items-center gap-2.5 font-heading text-[29px] font-bold tracking-[-0.07em]" aria-label="DDBY home">
          <span class="grid size-10 -rotate-[7deg] place-items-center rounded-lg border-2 border-[#201d2b] bg-lime pr-1 text-xl tracking-[-0.2em] text-[#201d2b]" aria-hidden="true">$$</span>
          <span>DDBY<span class="text-violet">.</span></span>
        </RouterLink>
        <p class="mt-3 font-mono text-[10px] text-muted-foreground">dollar-dollar bills, y’all.</p>

        <div class="kicker mt-14 mb-3 px-3">Your space</div>
        <nav class="grid gap-1.5" aria-label="Main navigation">
          <RouterLink v-for="item in navItems" :key="item.name" :to="item.to" :class="navClass(route.name === item.name)">
            <component :is="item.icon" class="size-[18px]" /> {{ item.label }}
          </RouterLink>
        </nav>

        <div class="mt-auto grid gap-2 rounded-lg border-2 border-border bg-muted p-3">
          <span id="theme-label" class="text-sm font-semibold">Appearance</span>
          <div role="radiogroup" aria-labelledby="theme-label" class="grid grid-cols-3 gap-1">
            <button
              v-for="option in THEMES" :key="option.value" type="button" role="radio" :aria-checked="theme === option.value"
              :class="['flex h-12 flex-col items-center justify-center gap-1 rounded-md border-2 text-[11px] font-semibold transition-[background-color,color,box-shadow] outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50',
                       theme === option.value ? 'border-edge bg-lime text-[#201d2b] shadow-brutal-sm dark:border-lime' : 'border-transparent text-muted-foreground hover:bg-card hover:text-foreground']"
              @click="theme = option.value"
            >
              <component :is="option.icon" class="size-4" /> {{ option.label }}
            </button>
          </div>
        </div>
      </aside>

      <main class="min-w-0 flex-1 md:ml-60">
        <!-- Top bar (doubles as mobile nav) -->
        <header class="sticky top-0 z-10 flex h-14 items-center justify-between gap-1 border-b-2 border-edge bg-card px-4 md:static md:h-[72px] md:border-b md:border-border md:px-12">
          <RouterLink to="/" class="flex items-center gap-2 font-heading text-2xl font-bold tracking-[-0.07em] md:hidden" aria-label="DDBY home">
            <span class="grid size-8 -rotate-[7deg] place-items-center rounded-md border-2 border-[#201d2b] bg-lime pr-0.5 text-base tracking-[-0.2em] text-[#201d2b]" aria-hidden="true">$$</span>
            <span class="hidden min-[345px]:inline">DDBY<span class="text-violet">.</span></span>
          </RouterLink>
          <div class="hidden font-mono text-[11px] tracking-wide text-muted-foreground uppercase md:block">
            DDBY <span class="mx-2.5 opacity-40">/</span> <span class="text-foreground">{{ pageLabel }}</span>
          </div>
          <nav class="flex items-center gap-0.5 md:hidden" aria-label="Main navigation">
            <Tooltip v-for="item in navItems.slice(0, 4)" :key="item.name">
              <TooltipTrigger as-child>
                <RouterLink :to="item.to" :aria-label="item.label" :class="[navClass(route.name === item.name), 'h-10 w-8 min-[370px]:w-10 justify-center']">
                  <component :is="item.icon" class="size-[18px]" />
                </RouterLink>
              </TooltipTrigger>
              <TooltipContent>{{ item.label }}</TooltipContent>
            </Tooltip>
            <Popover v-model:open="menu">
              <PopoverTrigger as-child>
                <Button aria-label="More pages" :variant="navItems.slice(4).some(item => item.name === route.name) ? 'default' : 'ghost'" size="icon-sm"><Menu /></Button>
              </PopoverTrigger>
              <PopoverContent align="end" class="grid w-52 gap-2">
                <RouterLink v-for="item in navItems.slice(4)" :key="item.name" :to="item.to" :class="[navClass(route.name === item.name), 'h-10 px-2']" @click="menu = false">
                  <component :is="item.icon" class="size-4" /> {{ item.label }}
                </RouterLink>
              </PopoverContent>
            </Popover>
            <Tooltip>
              <TooltipTrigger as-child>
                <Button variant="ghost" size="icon-sm" :aria-label="`Appearance: ${currentTheme.label}. Switch to ${nextTheme.label}`" @click="theme = nextTheme.value">
                  <component :is="currentTheme.icon" />
                </Button>
              </TooltipTrigger>
              <TooltipContent>Appearance: {{ currentTheme.label }}</TooltipContent>
            </Tooltip>
          </nav>
        </header>

        <div class="mx-auto max-w-[1470px] px-4 pt-7 pb-6 sm:px-7 md:px-12 md:pt-10">
          <Alert v-if="error" variant="destructive" class="mb-6 pr-12">
            <CircleAlert />
            <AlertDescription>{{ error }}</AlertDescription>
            <Button variant="ghost" size="icon-sm" class="absolute top-2 right-2 text-current" aria-label="Dismiss" @click="error = ''"><X /></Button>
          </Alert>
          <Alert v-if="warnings.length" variant="warning" class="mb-6 pr-12">
            <TriangleAlert />
            <AlertTitle>Some connections didn't sync</AlertTitle>
            <AlertDescription>
              <p>The accounts that worked were updated. Accounts on these connections keep their last known balance and will catch up on the next sync once they're fixed in SimpleFIN Bridge.</p>
              <ul class="mt-1 list-disc pl-5">
                <li v-for="warning in warnings" :key="warning">{{ warning }}</li>
              </ul>
            </AlertDescription>
            <Button variant="ghost" size="icon-sm" class="absolute top-2 right-2 text-current" aria-label="Dismiss" @click="warnings = []"><X /></Button>
          </Alert>

          <RouterView v-slot="{ Component }">
            <component :is="Component" v-if="route.name === 'overview'" :overview="overview" :loading="loading" :busy="busy" :connect="connectSimpleFin" @sync="run('sync')" @history="run('history')" />
            <component :is="Component" v-else-if="route.name === 'accounts'" :overview="overview" :save-account="saveAccount" :save-manual-account="saveManualAccount" :delete-manual-account="deleteManualAccount" />
            <component :is="Component" v-else :overview="overview" @error="error = $event" />
          </RouterView>

          <footer class="mt-10 border-t border-border pt-5 font-mono text-[10px] tracking-wide text-muted-foreground uppercase">Dollar-dollar bills, y’all.</footer>
        </div>
      </main>
    </div>
    <Toaster position="bottom-right" :toast-options="{ class: 'font-sans border-2! border-edge! shadow-brutal!' }" />
  </TooltipProvider>
</template>
