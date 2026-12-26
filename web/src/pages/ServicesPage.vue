<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Services (owner only): the containers on the server, through Portainer (/phe/services, internal/webui/services.go): Cloud
     Companion's own and the others, each with its state, start, stop and restart, and its recent logs; a link to Portainer's own
     pages. When the server's configuration does not name a Portainer, the owner connects one here with its address and an access token. -->
<template>
  <q-page class="ph-page ph-svc" data-test="services">
    <h1>Services</h1>
    <section v-if="mine.manage && ai?.configured" class="ph-card" aria-labelledby="svc-h-ai" data-test="svc-ai">
      <h2 id="svc-h-ai">AI</h2>
      <div class="ph-svc__head">
        <p class="ph-muted ph-svc__lead" data-test="svc-ai-text">
          <template v-if="ai.gateway">Cloud Companion's AI gateway reaches {{ ai.gateway.providers.map((p) => p.name).join(', ') }}. Paired phones use it with no key.</template>
          <template v-if="ai.url">{{ ai.gateway ? ' ' : '' }}{{ ai.kind === 'ollama' ? 'Ollama' : 'Open WebUI' }} at {{ ai.url }}<template v-if="!ai.reachable"> is not answering.</template><template v-else>.</template></template>
        </p>
        <HdButton data-test="svc-ai-settings" @click="openAI">AI settings</HdButton>
        <HdButton v-if="ai.url && ai.kind !== 'ollama'" :href="ai.url" target="_blank" rel="noopener noreferrer" data-test="svc-ai-open">Open Open WebUI</HdButton>
      </div>
    </section>
    <HdStatusState v-if="!mine.manage" icon="lock" title="This device can't manage Cloud Companion" :text="HOW" />
    <HdStatusState v-else-if="cfg === null && !error" state="loading" title="Connecting to the server" text="One moment…" />
    <template v-else-if="cfg && !cfg.configured">
      <HdStatusState v-if="cfg.fromEnv" state="empty" title="Portainer is not fully set up"
                     text="The server's configuration names Portainer but no access token. Set PHECLOUD_PORTAINER_TOKEN and restart Cloud Companion." data-test="svc-env-incomplete" />
      <template v-else>
        <p class="ph-muted">Connect Portainer to see and manage every container on your server, including the ones Cloud Companion did not install.
          On a Cloud Companion board, turn on Portainer in <b>Settings → Features</b> instead.</p>
        <PortainerForm :cfg="cfg" @saved="loadAll" />
      </template>
    </template>
    <template v-else-if="cfg">
      <div class="ph-svc__head">
        <p class="ph-muted ph-svc__lead">The containers on your server, from Portainer.</p>
        <HdButton v-if="list?.open" :href="list.open" target="_blank" rel="noopener noreferrer" data-test="svc-open">Open Portainer</HdButton>
      </div>
      <q-select v-if="list && list.endpoints.length > 1" v-model="endpoint" :options="list.endpoints.map((e) => ({ label: e.name + (e.up ? '' : ' (offline)'), value: e.id }))"
                emit-value map-options outlined dense label="Environment" class="ph-svc__env" data-test="svc-endpoint" @update:model-value="load" />
      <q-banner v-if="error" class="ph-note is-error q-mt-md" role="alert" data-test="svc-error">{{ error }}
        <template #action><q-btn flat label="Try again" data-test="svc-retry" @click="load" /></template>
      </q-banner>
      <HdStatusState v-if="!list && !error" state="loading" title="Loading the containers" text="One moment…" />
      <template v-if="list">
        <section v-for="g in groups" :key="g.id" class="ph-card" :aria-labelledby="'svc-h-' + g.id" :data-test="'svc-group-' + g.id">
          <h2 :id="'svc-h-' + g.id">{{ g.title }}</h2>
          <p v-if="!g.items.length" class="ph-muted">{{ g.empty }}</p>
          <ul v-else class="ph-svc__list">
            <li v-for="c in g.items" :key="c.id" class="ph-svc__row" :data-test="'svc-row-' + c.name">
              <div class="ph-svc__main">
                <div class="ph-svc__title">{{ c.name }}
                  <q-badge :color="c.state === 'running' ? 'positive' : 'grey-8'" :outline="c.state !== 'running'" :label="stateWord(c.state)" :data-test="'svc-state-' + c.name" />
                </div>
                <div class="ph-small ph-muted">{{ c.image }} · {{ c.status }}<template v-if="c.stack"> · {{ c.stack }}</template></div>
              </div>
              <q-btn flat label="Manage" :aria-label="'Manage ' + c.name" :data-test="'svc-manage-' + c.name" @click="openItem(c)" />
            </li>
          </ul>
        </section>
        <section v-if="list.stacks.length" class="ph-card" aria-labelledby="svc-h-stacks" data-test="svc-stacks">
          <h2 id="svc-h-stacks">Stacks in Portainer</h2>
          <p class="ph-muted">{{ list.stacks.map((s) => s.name + (s.active ? '' : ' (stopped)')).join(', ') }}</p>
        </section>
      </template>
      <section v-if="!cfg.fromEnv" class="ph-card" aria-labelledby="svc-h-conn" data-test="svc-connection">
        <h2 id="svc-h-conn">Connection</h2>
        <template v-if="!changing">
          <p class="ph-muted">Connected to {{ cfg.url }}.</p>
          <div class="ph-svc__acts">
            <HdButton data-test="svc-change" @click="changing = true">Change</HdButton>
            <HdButton variant="negative" data-test="svc-disconnect" @click="askDisconnect">Disconnect</HdButton>
          </div>
        </template>
        <PortainerForm v-else :cfg="cfg" cancel @saved="changing = false; loadAll()" @cancel="changing = false" />
      </section>
    </template>
    <q-banner v-else-if="error" class="ph-note is-error q-mt-md" role="alert">{{ error }}</q-banner>

    <q-dialog :model-value="!!item" @update:model-value="(v: boolean) => { if (!v && !busy) item = null }">
      <q-card v-if="item" class="ph-svc__dialog" data-test="svc-dialog">
        <q-card-section>
          <h2>{{ item.name }}</h2>
          <dl class="ph-svc__facts">
            <dt>State</dt><dd data-test="svc-dialog-state">{{ stateWord(item.state) }} ({{ item.status }})</dd>
            <dt>Image</dt><dd>{{ item.image }}</dd>
            <template v-if="item.stack"><dt>Stack</dt><dd>{{ item.stack }}</dd></template>
            <dt>Created</dt><dd>{{ new Date(item.created * 1000).toLocaleString() }}</dd>
            <template v-if="item.ports.length"><dt>Ports</dt><dd>{{ item.ports.map(portText).join(', ') }}</dd></template>
          </dl>
          <p v-if="actError" class="ph-svc__err" role="alert" data-test="svc-act-error">{{ actError }}</p>
          <div v-if="logs !== null" class="ph-svc__logs">
            <h3>Recent log</h3>
            <pre tabindex="0" aria-label="Recent log" data-test="svc-logs">{{ logs || 'The container has not written anything.' }}</pre>
          </div>
        </q-card-section>
        <q-card-actions align="right" class="ph-svc__dlgacts">
          <q-btn flat label="Show log" :disable="busy" data-test="svc-logs-btn" @click="loadLogs" />
          <q-btn v-if="item.state !== 'running'" flat label="Start" :loading="busy" data-test="svc-start" @click="act('start')" />
          <template v-else>
            <q-btn flat label="Restart" :disable="busy" data-test="svc-restart" @click="act('restart')" />
            <q-btn flat color="negative" label="Stop" :disable="busy" data-test="svc-stop" @click="askStop" />
          </template>
          <q-btn flat label="Close" :disable="busy" data-test="svc-close" @click="item = null" />
        </q-card-actions>
      </q-card>
    </q-dialog>

    <q-dialog :model-value="!!asking" @update:model-value="(v: boolean) => { if (!v && !busy) asking = null }">
      <q-card class="ph-svc__dialog" data-test="svc-confirm">
        <q-card-section><h2>{{ asking?.title }}</h2><p>{{ asking?.text }}</p></q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Cancel" :disable="busy" data-test="svc-confirm-cancel" @click="asking = null" />
          <q-btn unelevated color="negative" :label="asking?.ok" :loading="busy" data-test="svc-confirm-ok" @click="askOk" />
        </q-card-actions>
      </q-card>
    </q-dialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { HdButton, HdStatusState } from '@etesian-design/vue'
import { useRoute, useRouter } from 'vue-router'
import { HOW, mine } from '../access'
import { apiCall } from '../cloud'
import { settingsPage } from '../settingsNav'
import { toast } from '../toast'
import PortainerForm from '../components/PortainerForm.vue'
import type { PortainerConfig } from '../components/PortainerForm.vue'

interface Port { ip?: string; private: number; public?: number; type: string }
interface Container { id: string; name: string; image: string; state: string; status: string; created: number; ports: Port[]; stack?: string; official: boolean }
interface Endpoint { id: number; name: string; up: boolean }
interface Stack { id: number; name: string; endpoint: number; active: boolean }
interface List { configured: boolean; open?: string; endpoints: Endpoint[]; endpoint?: number; containers: Container[]; stacks: Stack[] }

interface AI { configured: boolean; kind?: string; url?: string; reachable?: boolean; gateway?: { path: string; url: string; providers: { id: string; kind: string; name: string }[] } }
const ai = ref<AI | null>(null)
const route = useRoute()
const router = useRouter()
function openAI() { // the AI page of Settings, beside this one
  settingsPage.value = 'ai'
  if (route.path.startsWith('/settings')) router.replace('/settings/ai')
}
const cfg = ref<PortainerConfig | null>(null)
const list = ref<List | null>(null)
const endpoint = ref<number | null>(null)
const error = ref('')
const changing = ref(false)
const item = ref<Container | null>(null)
const logs = ref<string | null>(null)
const actError = ref('')
const busy = ref(false)
const asking = ref<{ title: string; text: string; ok: string; run: () => Promise<void> } | null>(null)

const WORDS: Record<string, string> = { running: 'Running', exited: 'Stopped', created: 'Not started', paused: 'Paused', restarting: 'Restarting', dead: 'Failed', removing: 'Being removed' }
const stateWord = (s: string) => WORDS[s] ?? s
const portText = (p: Port) => (p.public ? `${p.public} → ${p.private}` : String(p.private)) + (p.type === 'tcp' ? '' : '/' + p.type)

const groups = computed(() => {
  const cs = list.value?.containers ?? []
  return [
    { id: 'official', title: 'Cloud Companion', items: cs.filter((c) => c.official), empty: 'Cloud Companion runs on another Docker engine than this environment.' },
    { id: 'other', title: 'Other services', items: cs.filter((c) => !c.official), empty: 'There are no other containers in this environment.' },
  ]
})

async function load() {
  error.value = ''
  try {
    const q = endpoint.value != null ? '?endpoint=' + endpoint.value : ''
    const l = await apiCall('GET', '/phe/services' + q) as List
    list.value = l.configured ? l : null
    if (l.endpoint != null) endpoint.value = l.endpoint
  } catch (e) { error.value = (e as Error).message }
}
async function loadAll() {
  error.value = ''
  try {
    cfg.value = await apiCall('GET', '/phe/services/config') as PortainerConfig
    if (cfg.value.configured) await load()
    else list.value = null
  } catch (e) { error.value = (e as Error).message }
}

function openItem(c: Container) { item.value = c; logs.value = null; actError.value = '' }
async function loadLogs() {
  const c = item.value
  if (!c) return
  busy.value = true; actError.value = ''
  try { logs.value = (await apiCall('GET', `/phe/services/${endpoint.value}/${encodeURIComponent(c.id)}/logs`)).logs as string }
  catch (e) { actError.value = (e as Error).message }
  finally { busy.value = false }
}
const DONE: Record<string, string> = { start: 'Started', stop: 'Stopped', restart: 'Restarted' }
async function act(a: 'start' | 'stop' | 'restart') {
  const c = item.value
  if (!c) return
  busy.value = true; actError.value = ''
  try {
    await apiCall('POST', `/phe/services/${endpoint.value}/${encodeURIComponent(c.id)}/${a}`)
    toast(`${DONE[a]} ${c.name}`)
    await load()
    item.value = list.value?.containers.find((x) => x.id === c.id) ?? null
  } catch (e) { actError.value = (e as Error).message }
  finally { busy.value = false }
}
function askStop() {
  const c = item.value
  if (!c) return
  asking.value = { title: `Stop ${c.name}?`, ok: 'Stop',
    text: c.official ? 'This is part of Cloud Companion. Features that use it stop working until you start it again.' : 'It stays stopped until you start it again.',
    run: () => act('stop') }
}
function askDisconnect() {
  asking.value = { title: 'Disconnect Portainer?', ok: 'Disconnect', text: 'Services no longer lists your containers. Portainer itself is not changed.',
    run: async () => { await apiCall('POST', '/phe/services/config', { clear: true }); list.value = null; toast('Portainer disconnected'); await loadAll() } }
}
async function askOk() {
  const a = asking.value
  if (!a || busy.value) return
  try { await a.run() } catch (e) { error.value = (e as Error).message } finally { asking.value = null }
}
onMounted(() => {
  if (!mine.manage) return
  void loadAll()
  apiCall('GET', '/phe/ai').then((a) => { ai.value = a as AI }, () => { ai.value = null }) // (docs/ai.md) shown only when set up
})
</script>

<style scoped>
.ph-svc__head { display: flex; flex-wrap: wrap; align-items: center; gap: var(--ph-s3); }
.ph-svc__lead { flex: 1; min-width: 200px; margin: 0; }
.ph-svc__env { max-width: 320px; margin-top: var(--ph-s3); }
.ph-svc__list { list-style: none; padding: 0; margin: 0; }
.ph-svc__row { display: flex; align-items: center; gap: 12px; min-height: var(--ph-tap); padding: 8px 12px; border-bottom: 1px solid var(--hd-c-divider); }
.ph-svc__main { flex: 1; min-width: 0; }
.ph-svc__title { font: 400 var(--hd-font-size-large)/1.25 var(--hd-font-family-light); display: flex; flex-wrap: wrap; gap: var(--ph-s2); align-items: center; overflow-wrap: anywhere; }
.ph-svc__main .ph-small { overflow-wrap: anywhere; }
.ph-svc__acts { display: flex; flex-wrap: wrap; gap: var(--ph-s2); }
.ph-svc__dialog { width: min(94vw, 640px); }
.ph-svc__facts { display: grid; grid-template-columns: auto 1fr; gap: var(--ph-s1) var(--ph-s3); margin: 0; }
.ph-svc__facts dt { color: var(--ph-text-muted); }
.ph-svc__facts dd { margin: 0; overflow-wrap: anywhere; }
.ph-svc__err { color: var(--ph-negative); margin: var(--ph-s3) 0 0; }
.ph-svc__logs h3 { margin: var(--ph-s4) 0 var(--ph-s2); }
.ph-svc__logs pre { max-height: 40vh; overflow: auto; margin: 0; padding: var(--ph-s2); white-space: pre-wrap; overflow-wrap: anywhere;
  font-family: var(--ph-font-mono); font-size: var(--ph-text-small); border: 1px solid var(--hd-c-divider); }
.ph-svc__dlgacts { flex-wrap: wrap; }
</style>
