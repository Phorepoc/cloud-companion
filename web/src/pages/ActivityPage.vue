<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Activity (owner only, Cloud Companion boards): the board as a task manager shows it, from the host manager (/phe/host/usage,
     internal/host/usage.go): processor and memory use over the last minutes, each core, the temperature, and the processes with
     what each takes, the container each runs in named. Refreshed every two seconds while the page is open. -->
<template>
  <q-page class="ph-page ph-act" data-test="activity">
    <h1>Activity</h1>
    <HdStatusState v-if="!mine.manage" icon="lock" title="This device can't manage Cloud Companion" :text="HOW" />
    <HdStatusState v-else-if="available === false" state="empty" title="Not available on this server"
                   text="Activity is part of Cloud Companion boards. On another server, use its own tools, or Portainer under Services." data-test="activity-unavailable" />
    <HdStatusState v-else-if="!u && !error" state="loading" title="Reading the activity" text="One moment…" />
    <q-banner v-if="error" class="ph-note is-error q-mt-md" role="alert" data-test="activity-error">{{ error }}</q-banner>
    <template v-if="u">
      <div class="ph-act__tiles">
        <section class="ph-card ph-act__tile" aria-labelledby="act-h-cpu" data-test="activity-cpu">
          <h2 id="act-h-cpu">Processor</h2>
          <div class="ph-act__big">{{ pct(u.cpu) }}</div>
          <svg class="ph-act__graph" viewBox="0 0 120 40" preserveAspectRatio="none" aria-hidden="true"><polyline :points="line(cpuHist)" /></svg>
          <div class="ph-act__cores">
            <div v-for="(c, i) in u.cores" :key="i" class="ph-act__core" :title="'Core ' + (i + 1) + ': ' + pct(c)">
              <div class="ph-act__fill" :style="{ height: Math.min(100, c) + '%' }" />
            </div>
          </div>
          <p class="ph-small ph-muted">{{ u.cores.length }} cores · load {{ u.load.map((l) => l.toFixed(2)).join(', ') }}<template v-if="u.temperature"> · {{ u.temperature.toFixed(0) }} °C</template></p>
        </section>
        <section class="ph-card ph-act__tile" aria-labelledby="act-h-mem" data-test="activity-memory">
          <h2 id="act-h-mem">Memory</h2>
          <div class="ph-act__big">{{ size(u.memory.used) }} <span class="ph-muted ph-act__of">of {{ size(u.memory.total) }}</span></div>
          <svg class="ph-act__graph" viewBox="0 0 120 40" preserveAspectRatio="none" aria-hidden="true"><polyline :points="line(memHist)" /></svg>
          <div class="ph-act__bar" role="meter" :aria-valuenow="Math.round(memPct)" aria-valuemin="0" aria-valuemax="100" aria-label="Memory in use">
            <div class="ph-act__used" :style="{ width: memPct + '%' }" /><div class="ph-act__cache" :style="{ width: cachePct + '%' }" />
          </div>
          <p class="ph-small ph-muted">{{ size(u.memory.cache) }} holds files, given back when needed<template v-if="u.memory.swapTotal"> · swap {{ size(u.memory.swapUsed) }} of {{ size(u.memory.swapTotal) }}</template> · up {{ uptime(u.uptime) }}</p>
        </section>
      </div>
      <section class="ph-card" aria-labelledby="act-h-proc" data-test="activity-processes">
        <div class="ph-act__phead">
          <h2 id="act-h-proc">Processes</h2>
          <q-input v-model="filter" dense outlined clearable placeholder="Search" aria-label="Search processes" class="ph-act__search" data-test="activity-search" />
        </div>
        <table class="ph-act__table">
          <thead><tr>
            <th v-for="c in cols" :key="c.id" :class="c.cls" :aria-sort="sortBy === c.id ? 'descending' : undefined">
              <button type="button" class="ph-act__sort" :data-test="'activity-sort-' + c.id" @click="sortBy = c.id">{{ c.title }}{{ sortBy === c.id ? ' ↓' : '' }}</button>
            </th>
          </tr></thead>
          <tbody>
            <tr v-for="p in shown" :key="p.pid" :data-test="'activity-proc-' + p.pid">
              <td class="ph-act__name" :title="p.command">{{ p.name }}<div v-if="p.container" class="ph-small ph-muted">{{ p.container }}</div></td>
              <td class="ph-act__num">{{ pct(p.cpu) }}</td>
              <td class="ph-act__num">{{ size(p.memory) }}</td>
              <td class="ph-act__hide">{{ p.user }}</td>
              <td class="ph-act__num ph-act__hide">{{ p.pid }}</td>
            </tr>
          </tbody>
        </table>
        <p v-if="more > 0" class="ph-small ph-muted" data-test="activity-more">{{ more }} more; search to find them.</p>
      </section>
    </template>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { HdStatusState } from '@etesian-design/vue'
import { HOW, mine } from '../access'
import { apiCall } from '../cloud'

interface Proc { pid: number; name: string; command: string; user: string; cpu: number; memory: number; container?: string }
interface Usage { cpu: number; cores: number[]; memory: { total: number; used: number; cache: number; swapTotal: number; swapUsed: number }; load: number[]; temperature?: number; uptime: number; processes: Proc[] }

const u = ref<Usage | null>(null)
const available = ref<boolean | null>(null)
const error = ref('')
const cpuHist = ref<number[]>([])
const memHist = ref<number[]>([])
const filter = ref('')
const sortBy = ref<'name' | 'cpu' | 'memory' | 'user' | 'pid'>('cpu')
const cols = [
  { id: 'name', title: 'Name', cls: '' },
  { id: 'cpu', title: 'Processor', cls: 'ph-act__num' },
  { id: 'memory', title: 'Memory', cls: 'ph-act__num' },
  { id: 'user', title: 'User', cls: 'ph-act__hide' },
  { id: 'pid', title: 'ID', cls: 'ph-act__num ph-act__hide' },
] as const
const LIMIT = 100

const memPct = computed(() => (u.value && u.value.memory.total ? (u.value.memory.used * 100) / u.value.memory.total : 0))
const cachePct = computed(() => (u.value && u.value.memory.total ? Math.min(100 - memPct.value, (u.value.memory.cache * 100) / u.value.memory.total) : 0))
const matching = computed(() => {
  const q = (filter.value || '').toLowerCase()
  const all = (u.value?.processes || []).filter((p) => !q || [p.name, p.command, p.user, p.container || '', String(p.pid)].some((x) => x.toLowerCase().includes(q)))
  const k = sortBy.value
  return all.sort((a, b) => (k === 'name' || k === 'user' ? a[k].localeCompare(b[k]) : k === 'pid' ? a.pid - b.pid : b[k] - a[k] || b.memory - a.memory))
})
const shown = computed(() => matching.value.slice(0, LIMIT))
const more = computed(() => matching.value.length - shown.value.length)

function pct(x: number) { return (x < 10 ? x.toFixed(1) : Math.round(x).toString()) + '%' }
function size(b: number) {
  if (b >= 1 << 30) return (b / (1 << 30)).toFixed(1) + ' GB'
  if (b >= 1 << 20) return Math.round(b / (1 << 20)) + ' MB'
  return Math.round(b / 1024) + ' KB'
}
function uptime(s: number) {
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60)
  return d ? `${d} d ${h} h` : h ? `${h} h ${m} min` : `${m} min`
}
// a history of percentages as the points of a 120 × 40 graph, the newest at the right
function line(h: number[]) {
  const n = 60
  return h.slice(-n).map((v, i, a) => `${((i + n - a.length) * 120) / (n - 1)},${40 - (Math.min(100, v) * 40) / 100}`).join(' ')
}

let timer = 0
let alive = true
async function tick() {
  try {
    const host = await apiCall('GET', '/phe/host')
    if (!host.available) { available.value = false; return }
    available.value = true
    const next: Usage = await apiCall('GET', '/phe/host/usage')
    u.value = next
    error.value = ''
    cpuHist.value = [...cpuHist.value, next.cpu].slice(-60)
    memHist.value = [...memHist.value, next.memory.total ? (next.memory.used * 100) / next.memory.total : 0].slice(-60)
  } catch (e) {
    error.value = "Couldn't read the activity: " + (e as Error).message
  }
  if (alive) timer = window.setTimeout(tick, 2000)
}
onMounted(() => { if (mine.manage) tick() })
onBeforeUnmount(() => { alive = false; clearTimeout(timer) })
</script>

<style scoped>
.ph-act__tiles { display: grid; grid-template-columns: repeat(auto-fit, minmax(260px, 1fr)); gap: var(--ph-s3); }
.ph-act__tile h2 { margin: 0; }
.ph-act__big { font-size: 28px; font-weight: 300; margin: var(--ph-s2) 0; }
.ph-act__of { font-size: 16px; }
.ph-act__graph { width: 100%; height: 56px; display: block; }
.ph-act__graph polyline { fill: none; stroke: var(--hd-accent); stroke-width: 1.5; vector-effect: non-scaling-stroke; }
.ph-act__cores { display: flex; gap: 4px; height: 28px; margin: var(--ph-s2) 0; }
.ph-act__core { flex: 1; position: relative; background: var(--ph-surface, rgba(127, 127, 127, 0.12)); border-radius: 3px; overflow: hidden; }
.ph-act__fill { position: absolute; left: 0; right: 0; bottom: 0; background: var(--hd-accent); }
.ph-act__bar { display: flex; height: 10px; border-radius: 5px; overflow: hidden; background: var(--ph-surface, rgba(127, 127, 127, 0.12)); margin: var(--ph-s2) 0; }
.ph-act__used { background: var(--hd-accent); }
.ph-act__cache { background: var(--hd-accent); opacity: 0.35; }
.ph-act__phead { display: flex; align-items: center; justify-content: space-between; gap: var(--ph-s3); flex-wrap: wrap; }
.ph-act__search { width: 220px; }
.ph-act__table { width: 100%; border-collapse: collapse; margin-top: var(--ph-s2); }
.ph-act__table th, .ph-act__table td { padding: 6px 8px; text-align: left; border-bottom: 1px solid var(--ph-line, rgba(127, 127, 127, 0.2)); vertical-align: top; }
.ph-act__num { text-align: right !important; font-variant-numeric: tabular-nums; white-space: nowrap; }
.ph-act__name { word-break: break-word; }
.ph-act__sort { all: unset; cursor: pointer; font-weight: 600; }
.ph-act__sort:focus-visible { outline: 2px solid var(--hd-accent); outline-offset: 2px; }
@media (max-width: 600px) { .ph-act__hide { display: none; } }
</style>
