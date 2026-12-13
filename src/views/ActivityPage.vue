<script setup>
import { ref, onUnmounted, onMounted } from 'vue'
import { Card } from '@/components/ui/card'
import { Badge } from '@/components/ui/badge'
const props = defineProps({ overview: Object })
const activity = ref(null),
  error = ref('')
const stamp = (t) => (t ? new Date(t * 1000).toLocaleString() : 'No recorded sync')
let timer
const controller = new AbortController()
async function refresh() {
  try {
    const res = await fetch('/api/activity', { signal: controller.signal })
    if (!res.ok) throw new Error()
    activity.value = await res.json()
    error.value = ''
  } catch {
    error.value = 'Unable to refresh sync activity.'
  }
  if (!controller.signal.aborted) timer = setTimeout(refresh, 10000)
}
onMounted(refresh)
onUnmounted(() => {
  controller.abort()
  clearTimeout(timer)
})
</script>
<template>
  <section class="space-y-5 text-sm">
    <div>
      <div class="kicker">Connections</div>
      <h1 class="mt-1 text-[28px] font-bold tracking-tight">Sync activity</h1>
    </div>
    <p v-if="error" role="alert">{{ error }}</p>
    <template v-if="activity">
      <Card class="gap-3 p-5">
        <h2 class="text-lg font-bold">Last sync by account</h2>
        <p class="text-muted-foreground">
          Automatic sync {{ activity.interval === '0s' ? 'is off' : 'runs every ' + activity.interval }}. These times show
          when DDBY received each account. The bank balance may be older.
        </p>
        <div
          v-for="a in props.overview.accounts.filter((a) => a.source !== 'manual')"
          :key="a.key"
          class="flex flex-wrap justify-between gap-2 border-t pt-3"
        >
          <strong>{{ a.name }} · {{ a.institution }}</strong
          >{{ stamp(activity.refreshed[a.key]) }}
        </div>
      </Card>
      <Card class="gap-3 p-5">
        <h2 class="text-lg font-bold">Recent imports</h2>
        <p v-if="!activity.runs.length">No imports logged yet.</p>
        <div v-for="(r, i) in activity.runs" :key="i" class="border-t pt-3">
          <div class="flex flex-wrap items-center gap-2">
            <strong class="capitalize">{{ r.action }}</strong
            ><Badge :variant="r.status === 'complete' ? 'lime' : r.status === 'running' ? 'violet' : 'warning'">{{
              r.status
            }}</Badge
            ><span class="ml-auto">{{ stamp(r.started) }}</span>
          </div>
          <p v-if="r.detail" class="mt-2 text-muted-foreground">{{ r.detail }}</p>
        </div>
      </Card>
    </template>
  </section>
</template>
