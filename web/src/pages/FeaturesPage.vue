<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Features (owner only): on a board set up by the host manager (docs/host-manager.md), the parts of Cloud Companion that run as their
     own containers, each as a card with Install (or Remove) and More info (the service's own website). Installing asks for the feature's settings if it has any, then shows the manager's progress
     until it is running or put back. A server set up by hand has no manager: the page says how its features are chosen there. -->
<template>
  <q-page class="ph-page ph-feat" data-test="features">
    <h1>Features</h1>
    <HdStatusState v-if="!mine.manage" icon="lock" title="This device can't manage Cloud Companion" :text="HOW" />
    <HdStatusState v-else-if="available === null" state="loading" title="Connecting to the server" text="One moment…" />
    <p v-else-if="!available && unreachable" class="ph-muted" data-test="features-unreachable">This server's system manager
      isn't answering yet. It can take a few minutes after the server starts; this page keeps trying.</p>
    <template v-else-if="!available">
      <p class="ph-muted" data-test="features-by-hand">This server wasn't installed from a Cloud Companion image, so its features are set in
        its compose files. See “Optional services” in the README.</p>
    </template>
    <template v-else>
      <p class="ph-muted" data-test="features-board">{{ boardText }}</p>
      <p v-if="loadError" class="ph-err" role="alert">{{ loadError }}</p>
      <p v-if="other" class="ph-muted" role="status" data-test="features-waiting">{{ otherText }}</p>
      <template v-for="g in groups" :key="g.title">
        <HdSectionHeader v-if="g.items.length" :title="g.title" />
        <div class="ph-feat__list" :data-test="'features-' + g.id">
          <template v-for="f in g.items" :key="f.id">
          <HdListItem :title="f.title" :subtitle="rowText(f)" :data-test="'feature-' + f.id" :data-on="String(f.on)" :data-state="health[f.id]?.state"
                      :class="{ 'ph-feat__row--bad': f.on && health[f.id]?.state === 'failing' }">
            <template #leading>
              <HdSquircle :size="43" lighting="lit" :color="f.logo?.color || 'var(--hd-c-fg-tertiary)'" :alt="f.logo ? f.title : undefined">
                <img v-if="f.logo" :src="f.logo.src" alt="" class="ph-feat__glyph">
                <span v-else class="ph-feat__initial" aria-hidden="true">{{ f.title.charAt(0) }}</span>
              </HdSquircle>
            </template>
            <template #trailing>
              <HdButton v-if="!f.on && !f.core" variant="default" size="small" :disabled="!canSwitch(f)" :aria-label="'Install ' + f.title"
                        :data-test="'feature-install-' + f.id" @click="flip(f, true)">{{ jobs[f.id]?.state === 'running' ? 'Installing…' : 'Install' }}</HdButton>
              <HdToolIcon icon="chevron-right" :label="'About ' + f.title" :data-test="'feature-details-' + f.id" @click="open = f.id" />
            </template>
          </HdListItem>
          <div v-if="jobs[f.id]?.state === 'running'" class="ph-feat__progress"><HdProgressBar indeterminate :label="(f.on ? 'Removing ' : 'Installing ') + f.title" /></div>
          <div v-if="jobs[f.id]" class="ph-small ph-feat__job" :class="{ 'ph-err': jobs[f.id].state === 'failed' }" role="status"
               :data-test="'feature-job-' + f.id">{{ jobText(jobs[f.id]) }}</div>
          </template>
        </div>
      </template>
      <!-- a feature's own page (N9 sheet): what it is, where it comes from, Install or Remove -->
      <HdSheet :open="!!shown" :title="shown?.title" :accept-label="shown && !shown.core ? (shown.on ? 'Remove' : 'Install') : 'Done'" reject-label="Close"
               :accept-disabled="!!shown && !shown.core && !canSwitch(shown)" data-test="feature-sheet"
               @accept="shown && !shown.core && flip(shown, !shown.on)" @update:open="(v: boolean) => { if (!v) open = '' }">
        <div v-if="shown" class="ph-feat__sheet">
          <HdSquircle :size="64" lighting="lit" :color="shown.logo?.color || 'var(--hd-c-fg-tertiary)'" :alt="shown.logo ? shown.title : undefined">
            <img v-if="shown.logo" :src="shown.logo.src" alt="" class="ph-feat__glyph ph-feat__glyph--big">
            <span v-else class="ph-feat__initial" aria-hidden="true">{{ shown.title.charAt(0) }}</span>
          </HdSquircle>
          <p>{{ shown.about }}</p>
          <p v-if="note(shown)" class="ph-small ph-muted" :data-test="'feature-note-' + shown.id">{{ note(shown) }}</p>
          <p v-if="shown.on" class="ph-small" :data-test="'feature-installed-' + shown.id">{{ shown.core ? 'Always on' : 'Installed' }}</p>
          <p v-if="shown.id === 'tls' && shown.on && features.some((f) => f.id === 'tailscale' && f.on)" class="ph-small" data-test="feature-tls-only">If
            you remove this, the Tailscale address is the only one with HTTPS. The address at home still opens Cloud Companion, but without encryption.</p>
          <!-- how it is doing: its containers, and when something is wrong, what and the end of their logs -->
          <div v-if="shown.on && health[shown.id]" class="ph-feat__health" :class="'ph-feat__health--' + health[shown.id].state" :data-test="'feature-health-' + shown.id">
            <p class="ph-feat__state" role="status">{{ stateTitle(health[shown.id]) }}</p>
            <p v-if="health[shown.id].message" class="ph-small">{{ health[shown.id].message }}</p>
            <ul class="ph-feat__ctrs">
              <li v-for="c in health[shown.id].containers" :key="c.service" class="ph-small">
                <span class="ph-feat__dot" :class="'ph-feat__dot--' + dotOf(c.state)" aria-hidden="true" />
                <b>{{ c.name || c.service }}</b> {{ containerText(c) }}
              </li>
            </ul>
            <template v-if="health[shown.id].logs">
              <p class="ph-small ph-muted">Its latest log lines:</p>
              <pre class="ph-feat__logs" :data-test="'feature-logs-' + shown.id">{{ health[shown.id].logs }}</pre>
            </template>
          </div>
          <HdListItem v-if="shown.on && !shown.core && (shown.settings || []).some((x) => !x.generate)" title="Settings" :subtitle="settingsSummary(shown)"
                      drilldown :disabled="!canSwitch(shown)" :data-test="'feature-edit-' + shown.id" @click="ask(shown)" />
          <HdListItem v-if="shown.on && shown.id === 'tailscale'" title="Set up Tailscale" :subtitle="health[shown.id]?.message || 'Your account and address'"
                      drilldown clickable data-test="feature-open-tailscale" @click="openTailscale" />
          <HdListItem v-if="shown.url" :title="'More about ' + shown.title" subtitle="Opens its website" :href="shown.url" target="_blank" rel="noopener noreferrer"
                      drilldown :data-test="'feature-info-' + shown.id" />
        </div>
      </HdSheet>
    </template>

    <q-dialog v-model="asking">
      <q-card class="ph-dialog" data-test="feature-settings">
        <form @submit.prevent="confirmSettings">
          <q-card-section class="ph-formcol">
            <h2>{{ askFor?.title }}</h2>
            <q-input v-for="s in askSettings" :key="s.key" v-model="values[s.key]" :label="s.label" outlined :type="s.secret ? 'password' : 'text'"
                     :hint="s.secret && askFor?.on ? 'Leave empty to keep the current one' : s.min ? `At least ${s.min} characters` : undefined"
                     :data-test="'feature-setting-' + s.key" />
          </q-card-section>
          <q-card-actions align="right">
            <q-btn flat no-caps label="Cancel" @click="asking = false" />
            <q-btn unelevated no-caps color="primary" :label="askFor?.on ? 'Save' : 'Install'" type="submit" data-test="feature-settings-ok" />
          </q-card-actions>
        </form>
      </q-card>
    </q-dialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, reactive, ref, watch, onBeforeUnmount } from 'vue'
import { HdButton, HdListItem, HdProgressBar, HdSectionHeader, HdSheet, HdSquircle, HdStatusState, HdToolIcon } from '@etesian-design/vue'
import { useRoute, useRouter } from 'vue-router'
import { HOW, mine } from '../access'
import { apiCall } from '../cloud'
import { settingsPage } from '../settingsNav'

// Tailscale has a page of its own in Settings, beside this one
const route = useRoute()
const router = useRouter()
function openTailscale() {
  open.value = ''
  settingsPage.value = 'tailscale'
  if (route.path.startsWith('/settings')) router.replace('/settings/tailscale')
}

/* the N9 Store layout: installed first, then what can be added; each row's action at its end, its own page behind the chevron */
const open = ref('')
const shown = computed(() => features.value.find((f) => f.id === open.value))
const groups = computed(() => [
  { id: 'installed', title: 'Installed', items: features.value.filter((f) => f.on) },
  { id: 'available', title: 'Available', items: features.value.filter((f) => !f.on) },
])
function rowText(f: Feature) {
  const j = jobs[f.id]
  if (j?.state === 'running') return f.on ? 'Removing…' : 'Installing…'
  const h = f.on ? health[f.id] : undefined
  if (h?.state === 'failing') return 'Not working: ' + h.message
  if (h?.state === 'parked') return 'Parked: starts when it is opened'
  if (h?.state === 'starting') return 'Starting…'
  if (f.core) return 'Always on'
  if (h?.state === 'ok' && h.message) return h.message // running, and something to say: Tailscale that isn't connected yet
  if (!f.on && note(f)) return note(f)
  return f.about
}

interface Setting { key: string; label: string; generate?: boolean; secret?: boolean; required?: boolean; min?: number }
interface Feature { id: string; title: string; about: string; core?: boolean; on: boolean; fits: boolean; why?: string; requiredBy?: string[]; settings?: Setting[]; url?: string; logo?: { src: string; color: string }; values?: Record<string, string>; needs?: { memory?: string } }
interface Job { id: string; kind?: string; feature?: string; state: 'running' | 'done' | 'failed'; error?: string; log: string[] }
interface Container { name?: string; service: string; state: string; exitCode?: number; restarts?: number; startedAt?: string; problem?: string }
interface Health { id: string; state: 'ok' | 'starting' | 'parked' | 'failing'; message?: string; containers: Container[]; logs?: string }
interface Board { model?: string; arch?: string; memory?: number }

const available = ref<boolean | null>(null)
const unreachable = ref(false)
const board = ref<Board>({})
const features = ref<Feature[]>([])
const loadError = ref('')
const jobs = reactive<Record<string, Job>>({})
// how each installed feature is doing (the manager's /v1/features/status), refreshed while the page is open
const health = reactive<Record<string, Health>>({})
async function loadHealth() {
  try {
    const hs: Health[] = (await apiCall('GET', '/phe/host/features/status')).features || []
    for (const k of Object.keys(health)) delete health[k]
    for (const h of hs) health[h.id] = h
  } catch { /* an older manager, or a moment without an answer: the rows say nothing about it */ }
}
function stateTitle(h: Health) {
  return { ok: 'Running', starting: 'Starting', parked: 'Parked', failing: 'Not working' }[h.state]
}
const dotOf = (s: string) => (s === 'running' ? 'ok' : s === 'starting' || s === 'parked' ? 'wait' : 'bad')
function since(iso?: string) {
  if (!iso) return ''
  const m = Math.round((Date.now() - Date.parse(iso)) / 60000)
  return m < 1 ? 'just now' : m < 60 ? `${m} min ago` : m < 1440 ? `${Math.round(m / 60)} h ago` : `${Math.round(m / 1440)} days ago`
}
function containerText(c: Container) {
  const words: Record<string, string> = { running: 'running', starting: 'starting', parked: 'parked', unhealthy: 'unhealthy', restarting: 'restarting',
    stopped: 'stopped', failed: 'stopped with an error', missing: 'not there' }
  const bits = [words[c.state] || c.state]
  if (c.exitCode && c.state !== 'running') bits.push(`exit code ${c.exitCode}`)
  if (c.restarts) bits.push(`${c.restarts} restart${c.restarts === 1 ? '' : 's'}`)
  if (c.startedAt) bits.push((c.state === 'running' || c.state === 'starting' ? 'started ' : 'last started ') + since(c.startedAt))
  return '· ' + bits.join(' · ')
}
// an update, a backup or a restore running (started at night, or in another browser): Cloud Companion is paused, so changes wait
const other = ref<Job | null>(null)
const busy = computed(() => !!other.value || Object.values(jobs).some((j) => j.state === 'running'))
const otherText = computed(() => {
  const k = other.value?.kind
  const what = k === 'update' ? 'An update is being installed' : k === 'restore' ? 'A backup is being restored' : 'A backup is running'
  return `${what}. Features can be installed or removed when it's done.`
})

const boardText = computed(() => {
  const b = board.value
  const mem = b.memory ? `, ${Math.round(b.memory / 2 ** 30)} GB memory` : ''
  return `${b.model || 'This server'}${mem}. Installing a feature downloads and starts it. Removing it stops it but keeps its data.`
})

const titleOf = (id: string) => features.value.find((f) => f.id === id)?.title || id
function note(f: Feature) {
  if (!f.fits) return f.why || 'Not available on this server'
  if (f.on && f.requiredBy?.length) return 'Required by ' + f.requiredBy.map(titleOf).join(', ')
  return ''
}
function canSwitch(f: Feature) {
  return !busy.value && !f.core && (f.on ? !f.requiredBy?.length : f.fits)
}
function jobText(j: Job) {
  if (j.state === 'failed') return "Couldn't change this feature: " + (j.error || 'unknown error') + '. Nothing was changed.'
  if (j.state === 'done') return ''
  const last = [...(j.log || [])].reverse().find((l) => l.trim() && !l.startsWith('docker '))
  return last ? last.trim() : 'Working…'
}

async function load() {
  try {
    const h = await apiCall('GET', '/phe/host')
    available.value = !!h.available
    unreachable.value = !h.available && !!h.board
    board.value = h.system?.board || {}
    if (!h.available) return
    const fs: Feature[] = (await apiCall('GET', '/phe/host/features')).features || []
    features.value = fs.sort((a, b) => Number(!!b.core) - Number(!!a.core) || a.title.localeCompare(b.title)) // Cloud Companion first
    loadError.value = ''
    loadHealth()
  } catch (e) {
    loadError.value = (e as Error).message
    if (available.value === null) { available.value = false; unreachable.value = true }
  }
}

const asking = ref(false)
const askFor = ref<Feature | null>(null)
const values = reactive<Record<string, string>>({})
const askSettings = computed(() => (askFor.value?.settings || []).filter((s) => !s.generate))

function flip(f: Feature, on: boolean) {
  if (!on) return run(f, 'DELETE')
  if ((f.settings || []).some((s) => !s.generate)) return ask(f)
  run(f, 'POST', {})
}
// the settings dialog: before installing, or to change them on a feature that is on (a secret is never shown back: empty keeps it)
function ask(f: Feature) {
  open.value = '' // the sheet closes: the dialog is the one thing on screen
  askFor.value = f
  for (const k of Object.keys(values)) delete values[k]
  Object.assign(values, f.values || {})
  asking.value = true
}
function settingsSummary(f: Feature) {
  return (f.settings || []).filter((s) => !s.generate).map((s) => s.label.replace(/ \(.*\)$/, '')).join(', ')
}
function confirmSettings() {
  asking.value = false
  if (askFor.value) run(askFor.value, 'POST', { ...values })
}

// switching a feature can restart Cloud Companion, this page's server included: the job is followed through that gap
async function run(f: Feature, method: 'POST' | 'DELETE', settings?: Record<string, string>) {
  let j: Job
  try { j = await apiCall(method, '/phe/host/features/' + f.id, method === 'POST' ? { settings } : undefined) } catch (e) {
    jobs[f.id] = { id: '', state: 'failed', error: (e as Error).message, log: [] }
    return
  }
  await follow(f.id, j)
}
async function follow(id: string, j: Job) {
  try {
    jobs[id] = j
    let away = 0
    while (j.state === 'running') {
      await new Promise((r) => setTimeout(r, 1000))
      try {
        j = await apiCall('GET', '/phe/host/jobs/' + j.id)
        away = 0
      } catch (e) {
        if ((e as Error).message.includes('no such job')) break // the manager restarted: the result is in what load() shows
        if (++away > 600) throw e // ten minutes without an answer
        continue
      }
      jobs[id] = j
    }
    if (j.state === 'running') delete jobs[id] // forgotten by a restarted manager: the list shows where it ended up
  } catch (e) {
    jobs[id] = { id: '', state: 'failed', error: (e as Error).message, log: [] }
  }
  for (let i = 0; i < 60; i++) { // the list again, once the server answers
    await load()
    if (!loadError.value) break
    await new Promise((r) => setTimeout(r, 1000))
  }
}

// the page can open before the connection says this device is the owner (a reload, a link): load once it does
async function waitFor(j: Job) {
  other.value = j
  for (let away = 0; j.state === 'running' && away < 600;) {
    await new Promise((r) => setTimeout(r, 2000))
    try { j = await apiCall('GET', '/phe/host/jobs/' + j.id); away = 0 } catch (e) { if ((e as Error).message.includes('no such job')) break; away++ }
  }
  other.value = null
  await load()
}

// opened (or reloaded) while features are being switched: each one shows its progress again
async function rejoin() {
  try {
    for (const j of ((await apiCall('GET', '/phe/host/jobs')).jobs as Job[]) || []) {
      if (j.feature && !jobs[j.feature]) follow(j.feature, j)
      else if (['update', 'backup', 'restore', 'backup-setup'].includes(j.kind || '') && !other.value) waitFor(j)
    }
  } catch { /* nothing running, or an older manager */ }
}
watch(() => mine.manage, async (a) => { if (a && available.value === null) { await load(); if (available.value) rejoin() } }, { immediate: true })
// a board whose manager isn't up yet (first boot waits for the network): try again until it answers
const retry = setInterval(() => { if (unreachable.value && mine.manage) load() }, 5000)
const healthTick = setInterval(() => { if (available.value && mine.manage && !busy.value) loadHealth() }, 15000)
onBeforeUnmount(() => { clearInterval(retry); clearInterval(healthTick) })
</script>

<style scoped>
.ph-feat__list { margin-bottom: var(--hd-space-xlarge); }
.ph-feat__glyph { width: 24px !important; height: 24px !important; object-fit: contain; }
.ph-feat__glyph--big { width: 36px !important; height: 36px !important; }
.ph-feat__initial { font-size: var(--hd-font-size-large); font-weight: var(--hd-font-weight-bold); color: #fff; }
.ph-feat__progress, .ph-feat__job { padding: 0 var(--hd-space-xlarge) var(--hd-space-medium); }
.ph-feat__sheet { display: flex; flex-direction: column; align-items: flex-start; gap: var(--hd-space-large); padding: var(--hd-space-xlarge); }
.ph-feat__sheet p { margin: 0; }
.ph-feat__sheet :deep(.hd-list-item) { padding-left: 0; padding-right: 0; }
.ph-feat__row--bad :deep(.hd-list-item__subtitle) { color: var(--ph-error, #D6222A); }
.ph-feat__health { display: flex; flex-direction: column; gap: var(--hd-space-small); width: 100%; }
.ph-feat__state { font-weight: var(--hd-font-weight-bold); }
.ph-feat__health--failing .ph-feat__state { color: var(--ph-error, #D6222A); }
.ph-feat__ctrs { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: 4px; }
.ph-feat__dot { display: inline-block; width: 8px; height: 8px; border-radius: 50%; margin-right: 6px; vertical-align: middle; }
.ph-feat__dot--ok { background: #3e8e1e; }
.ph-feat__dot--wait { background: var(--hd-c-fg-tertiary, #8a8f98); }
.ph-feat__dot--bad { background: var(--ph-error, #D6222A); }
.ph-feat__logs { margin: 0; max-height: 14em; overflow: auto; width: 100%; box-sizing: border-box; padding: var(--hd-space-medium); border-radius: 12px;
  font-size: 12px; white-space: pre-wrap; overflow-wrap: anywhere; background: var(--ph-surface-2, rgba(127, 127, 127, .12)); }
.ph-err { color: var(--ph-error, #D6222A); }
</style>
