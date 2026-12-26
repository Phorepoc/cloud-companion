<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- AI (for a device that can manage): the agents (AgentsSection), and the services Cloud Companion's AI gateway uses (/phe/ai/connections, internal/webui/ai.go, docs/ai.md), connected
     once here: Ollama servers, OpenAI, Anthropic, Nous Portal, OpenRouter, any OpenAI-compatible server. Their keys are sealed on the
     server and never shown again. Paired phones use the gateway with no key; other apps get an API key below. -->
<template>
  <q-page class="ph-page ph-ai" data-test="ai">
    <h1>AI</h1>
    <HdStatusState v-if="!mine.manage" icon="lock" title="This device can't manage Cloud Companion" :text="HOW" />
    <HdStatusState v-else-if="!cfg && !error" state="loading" title="Connecting to the server" text="One moment…" />
    <q-banner v-else-if="!cfg" class="ph-note is-error" role="alert">{{ error }}</q-banner>
    <template v-else>
      <p class="ph-muted">Connect AI services once. Phones paired with this server use them with no key of their own, and every
        service's models show in one list, such as <b>nous/Hermes-4-70B</b> or <b>local/qwen3:1.7b</b>. Keys stay on the server.</p>

      <section class="ph-card" aria-labelledby="ai-h-conns" data-test="ai-conns">
        <h2 id="ai-h-conns">Services</h2>
        <p v-if="!cfg.connections.length" class="ph-muted" data-test="ai-empty">No services yet. Add one below, or turn on
          <b>AI models on this server</b> in Settings → Features to run models on this board.</p>
        <ul v-else class="ph-ai__list">
          <li v-for="c in cfg.connections" :key="c.id" class="ph-ai__row" :data-test="'ai-row-' + c.id">
            <div class="ph-ai__main">
              <div class="ph-ai__title">{{ c.name }}
                <q-badge :color="badge(c).color" :outline="badge(c).outline" :label="badge(c).label" :data-test="'ai-state-' + c.id" />
              </div>
              <div class="ph-small ph-muted">{{ kindName(c.kind) }} · {{ c.id }}/…<template v-if="c.url"> · {{ c.url }}</template></div>
              <div v-if="c.enabled && c.error" class="ph-small ph-ai__err" :data-test="'ai-error-' + c.id">{{ c.error }}</div>
            </div>
            <template v-if="!c.fixed">
              <q-btn flat label="Edit" :aria-label="'Edit ' + c.name" :data-test="'ai-edit-' + c.id" @click="edit(c)" />
              <q-btn flat color="negative" label="Remove" :aria-label="'Remove ' + c.name" :data-test="'ai-remove-' + c.id" @click="askRemove(c)" />
            </template>
            <span v-else class="ph-small ph-muted">This board</span>
          </li>
        </ul>
        <div class="ph-ai__acts"><HdButton variant="accent" data-test="ai-add" @click="add">Add a service</HdButton></div>
      </section>

      <AgentsSection />

      <section class="ph-card" aria-labelledby="ai-h-use" data-test="ai-use">
        <h2 id="ai-h-use">Other apps</h2>
        <p class="ph-muted">Any app that speaks OpenAI's API can use these models: give it the address below and an API key.</p>
        <p class="ph-ai__addr" data-test="ai-address"><code>{{ address }}</code></p>
        <p v-if="cfg.openWebUI" class="ph-muted" data-test="ai-owui">Open WebUI on this board uses the same services, with a key of its own.</p>
        <ul v-if="keys.length" class="ph-ai__list">
          <li v-for="k in keys" :key="k.id" class="ph-ai__row" :data-test="'ai-key-' + k.name">
            <div class="ph-ai__main">
              <div class="ph-ai__title">{{ k.name }}</div>
              <div class="ph-small ph-muted">…{{ k.last4 }} · made {{ new Date(k.created * 1000).toLocaleDateString() }}</div>
            </div>
            <q-btn flat color="negative" label="Revoke" :aria-label="'Revoke ' + k.name" :data-test="'ai-revoke-' + k.name" @click="askRevoke(k)" />
          </li>
        </ul>
        <div class="ph-ai__acts"><HdButton data-test="ai-newkey" @click="keyName = ''; naming = true">New API key</HdButton></div>
      </section>
    </template>

    <q-dialog v-model="editing" @hide="form = null">
      <q-card v-if="form" class="ph-ai__dialog" data-test="ai-form">
        <form @submit.prevent="save">
          <q-card-section class="ph-ai__form">
            <h2>{{ form.id ? 'Edit ' + form.name : 'Add a service' }}</h2>
            <q-select v-if="!form.id" v-model="form.kind" :options="cfg?.presets.map((p) => ({ label: p.name, value: p.kind })) ?? []" emit-value map-options
                      outlined label="Service" data-test="ai-kind" @update:model-value="pickKind" />
            <p class="ph-small ph-muted" data-test="ai-hint">{{ preset?.hint }}</p>
            <HdTextField v-model="form.name" label="Name" :placeholder="preset?.name" data-test="ai-name" />
            <HdTextField v-if="preset?.needsUrl || form.url" v-model="form.url" label="Address" type="url" autocomplete="url"
                         :placeholder="preset?.needsUrl ? 'http://192.168.1.20:11434' : preset?.url" data-test="ai-url" />
            <HdTextField v-if="preset?.keyAllowed" v-model="form.key" label="API key" type="password" autocomplete="off"
                         :helper="form.hasKey ? 'Leave empty to keep the current key.' : (preset.keyRequired ? '' : 'Only if the server asks for one.')" data-test="ai-key" />
            <p v-if="preset?.keyAllowed && !cfg?.canKeepKeys" class="ph-ai__err" role="alert">This server cannot keep API keys.</p>
            <HdCheckBox v-model="form.enabled" label="On" data-test="ai-enabled" />
            <p v-if="formError" class="ph-ai__err" role="alert" data-test="ai-form-error">{{ formError }}</p>
          </q-card-section>
          <q-card-actions align="right">
            <q-btn flat label="Cancel" :disable="busy" data-test="ai-cancel" @click="editing = false" />
            <q-btn unelevated color="primary" type="submit" :label="busy ? 'Connecting…' : 'Save'" :loading="busy" data-test="ai-save" />
          </q-card-actions>
        </form>
      </q-card>
    </q-dialog>

    <q-dialog v-model="naming">
      <q-card class="ph-ai__dialog" data-test="ai-keyform">
        <form @submit.prevent="makeKey">
          <q-card-section class="ph-ai__form">
            <h2>New API key</h2>
            <HdTextField v-model="keyName" label="What is it for?" placeholder="Laptop" data-test="ai-keyname" />
          </q-card-section>
          <q-card-actions align="right">
            <q-btn flat label="Cancel" :disable="busy" @click="naming = false" />
            <q-btn unelevated color="primary" type="submit" label="Make key" :loading="busy" data-test="ai-makekey" />
          </q-card-actions>
        </form>
      </q-card>
    </q-dialog>

    <q-dialog :model-value="!!made" @update:model-value="(v: boolean) => { if (!v) made = '' }">
      <q-card class="ph-ai__dialog" data-test="ai-made">
        <q-card-section>
          <h2>Your new API key</h2>
          <p>Copy it now: it is not shown again.</p>
          <p class="ph-ai__addr"><code data-test="ai-made-key">{{ made }}</code></p>
        </q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Copy" data-test="ai-copy" @click="copy" />
          <q-btn flat label="Done" data-test="ai-done" @click="made = ''" />
        </q-card-actions>
      </q-card>
    </q-dialog>

    <q-dialog :model-value="!!asking" @update:model-value="(v: boolean) => { if (!v && !busy) asking = null }">
      <q-card class="ph-ai__dialog" data-test="ai-confirm">
        <q-card-section><h2>{{ asking?.title }}</h2><p>{{ asking?.text }}</p></q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Cancel" :disable="busy" @click="asking = null" />
          <q-btn unelevated color="negative" :label="asking?.ok" :loading="busy" data-test="ai-confirm-ok" @click="askOk" />
        </q-card-actions>
      </q-card>
    </q-dialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { HdButton, HdCheckBox, HdStatusState, HdTextField } from '@etesian-design/vue'
import { HOW, mine } from '../access'
import AgentsSection from '../components/AgentsSection.vue'
import { apiCall } from '../cloud'
import { toast } from '../toast'

interface Preset { kind: string; name: string; url?: string; keyRequired: boolean; keyAllowed: boolean; needsUrl: boolean; hint: string }
interface Conn { id: string; kind: string; name: string; url: string; defaultUrl?: string; enabled: boolean; hasKey: boolean; fixed: boolean; models?: number; error?: string }
interface Config { connections: Conn[]; presets: Preset[]; canKeepKeys: boolean; openWebUI: boolean }
interface Key { id: string; name: string; last4: string; created: number }
interface Form { id: string; kind: string; name: string; url: string; key: string; enabled: boolean; hasKey: boolean }

const cfg = ref<Config | null>(null)
const keys = ref<Key[]>([])
const error = ref('')
const busy = ref(false)
const editing = ref(false)
const form = ref<Form | null>(null)
const formError = ref('')
const naming = ref(false)
const keyName = ref('')
const made = ref('')
const asking = ref<{ title: string; text: string; ok: string; run: () => Promise<void> } | null>(null)
const address = computed(() => location.origin + '/phe/ai/v1')
const preset = computed(() => cfg.value?.presets.find((p) => p.kind === form.value?.kind))

function kindName(k: string) { return cfg.value?.presets.find((p) => p.kind === k)?.name ?? k }
function badge(c: Conn) {
  if (!c.enabled) return { label: 'Off', color: 'grey-8', outline: true }
  if (c.error) return { label: 'Not answering', color: 'negative', outline: true }
  return { label: c.models === 1 ? '1 model' : `${c.models ?? 0} models`, color: 'positive', outline: false }
}
async function load() {
  try {
    cfg.value = await apiCall('GET', '/phe/ai/connections') as Config
    keys.value = ((await apiCall('GET', '/phe/ai/keys')) as { keys: Key[] }).keys
  } catch (e) { error.value = (e as Error).message }
}
function add() {
  formError.value = ''
  form.value = { id: '', kind: 'openai', name: '', url: '', key: '', enabled: true, hasKey: false }
  editing.value = true
}
function pickKind() { if (form.value) { form.value.url = ''; form.value.name = '' } }
function edit(c: Conn) {
  formError.value = ''
  form.value = { id: c.id, kind: c.kind, name: c.name, url: c.url, key: '', enabled: c.enabled, hasKey: c.hasKey }
  editing.value = true
}
async function save() {
  const f = form.value
  if (!f || busy.value) return
  formError.value = ''
  if (preset.value?.needsUrl && !/^https?:\/\/\S+$/i.test(f.url.trim())) { formError.value = 'Enter the address with http:// or https://.'; return }
  if (preset.value?.keyRequired && !f.key.trim() && !f.hasKey) { formError.value = 'Enter an API key.'; return }
  busy.value = true
  try {
    await apiCall('POST', '/phe/ai/connections', { id: f.id, kind: f.kind, name: f.name.trim(), url: f.url.trim(), key: f.key.trim(), enabled: f.enabled })
    editing.value = false
    toast(f.id ? 'Saved' : 'Connected')
    await load()
  } catch (e) { formError.value = (e as Error).message }
  finally { busy.value = false }
}
function askRemove(c: Conn) {
  asking.value = { title: `Remove ${c.name}?`, ok: 'Remove', text: 'Its models leave the list, and its key is deleted from this server.',
    run: async () => { await apiCall('DELETE', '/phe/ai/connections/' + encodeURIComponent(c.id)); toast('Removed'); await load() } }
}
async function makeKey() {
  if (busy.value) return
  busy.value = true
  try {
    const r = await apiCall('POST', '/phe/ai/keys', { name: keyName.value.trim() }) as { key: string }
    naming.value = false
    made.value = r.key
    await load()
  } catch (e) { toast((e as Error).message) }
  finally { busy.value = false }
}
async function copy() {
  try { await navigator.clipboard.writeText(made.value); toast('Copied') } catch { toast('Select the key and copy it') }
}
function askRevoke(k: Key) {
  asking.value = { title: `Revoke ${k.name}?`, ok: 'Revoke', text: 'Apps using this key stop working with this server.',
    run: async () => { await apiCall('DELETE', '/phe/ai/keys/' + encodeURIComponent(k.id)); toast('Revoked'); await load() } }
}
async function askOk() {
  const a = asking.value
  if (!a || busy.value) return
  busy.value = true
  try { await a.run() } catch (e) { error.value = (e as Error).message } finally { busy.value = false; asking.value = null }
}
onMounted(() => { if (mine.manage) void load() })
</script>

<style scoped>
.ph-ai__list { list-style: none; padding: 0; margin: 0; }
.ph-ai__row { display: flex; align-items: center; gap: 12px; min-height: var(--ph-tap); padding: 8px 12px; border-bottom: 1px solid var(--hd-c-divider); }
.ph-ai__main { flex: 1; min-width: 0; }
.ph-ai__title { font: 400 var(--hd-font-size-large)/1.25 var(--hd-font-family-light); display: flex; flex-wrap: wrap; gap: var(--ph-s2); align-items: center; overflow-wrap: anywhere; }
.ph-ai__main .ph-small { overflow-wrap: anywhere; }
.ph-ai__acts { display: flex; flex-wrap: wrap; gap: var(--ph-s2); margin-top: var(--ph-s3); }
.ph-ai__dialog { width: min(94vw, 560px); }
.ph-ai__form { display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-ai__err { color: var(--ph-negative); margin: 0; }
.ph-ai__addr code { font-family: var(--ph-font-mono); overflow-wrap: anywhere; }
</style>
