<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- The settings of this device and the server's own (weather, security): one part at a time, a page of Settings (SettingsPage.vue). -->
<template>
  <div class="ph-dev-settings">

    <section v-if="part === 'appearance'" class="ph-card ph-section" aria-labelledby="set-appearance">
      <h2 id="set-appearance" class="ph-set-title">Appearance</h2>
      <p class="ph-muted">Hybrid is the N9 look: light pages with dark bars and menus, and dark Music, Photos, Android and Settings. Match system switches between light and dark with your device.</p>
      <q-btn-toggle v-model="choice" no-caps unelevated spread toggle-color="primary" toggle-text-color="on-accent" color="surface-2" text-color="ph"
                    :options="[{ label: 'Hybrid', value: 'hybrid', icon: 'sym_o_routine' }, { label: 'Light', value: 'light', icon: 'sym_o_light_mode' }, { label: 'Dark', value: 'dark', icon: 'sym_o_dark_mode' }, { label: 'Match system', value: 'system', icon: 'sym_o_contrast' }]"
                    data-test="theme" @update:model-value="applyTheme" />
      <template v-if="$q.screen.width >= DESKTOP_MIN_WIDTH">
        <h3 id="set-layout">Layout</h3>
        <p class="ph-muted">Classic shows one section at a time. Desktop opens sections as windows side by side, like a computer. Available on screens at least {{ DESKTOP_MIN_WIDTH }} px wide.</p>
        <q-btn-toggle v-model="layout" no-caps unelevated spread toggle-color="primary" toggle-text-color="on-accent" color="surface-2" text-color="ph"
                      :options="[{ label: 'Classic', value: 'classic', icon: 'sym_o_web' }, { label: 'Desktop', value: 'desktop', icon: 'sym_o_desktop_windows' }]"
                      aria-labelledby="set-layout" data-test="layout" @update:model-value="applyLayout" />
      </template>
    </section>

    <section v-if="part === 'data'" class="ph-card ph-section" aria-labelledby="set-data">
      <h2 id="set-data" class="ph-set-title">Data use</h2>
      <p class="ph-muted">Lower picture quality and grayscale use less data. Text always stays sharp. This only applies to this device.</p>
      <div id="q-label" class="ph-small">Picture quality: {{ q }}</div>
      <q-slider v-model="q" :min="10" :max="95" :step="5" label color="primary" aria-labelledby="q-label" data-test="quality" />
      <q-toggle v-model="gray" label="Grayscale pictures" data-test="gray" />
      <div class="ph-actions">
        <q-btn unelevated color="primary" label="Save" data-test="apply" @click="apply" />
        <span v-if="saved" class="ph-ok" role="status" data-test="saved"><q-icon name="sym_o_check_circle" size="20px" aria-hidden="true" /> Saved</span>
      </div>
    </section>

    <PairNewDevice v-if="part === 'pair'" />

    <WeatherSettings v-if="part === 'weather' && mine.manage" />

    <section v-if="part === 'security' && mine.manage" class="ph-card ph-section" aria-labelledby="set-security" data-test="security">
      <h2 id="set-security" class="ph-set-title">Security</h2>
      <p v-if="blocker" class="ph-note" role="note" data-test="passkey-blocker"><q-icon name="sym_o_info" size="20px" aria-hidden="true" /> {{ blocker }}</p>
      <template v-if="signIn">
        <h3 class="ph-h3">Password</h3>
        <PasswordSettings :info="signIn" @saved="loadKeys" />
        <h3 class="ph-h3">Two-step verification</h3>
        <TwoStepSettings :info="signIn" @changed="loadKeys" />
      </template>
      <h3 class="ph-h3">Passkeys</h3>
      <p v-if="!keys.length" class="ph-muted" data-test="no-passkeys">No passkeys yet. Add one to sign in without a pairing code.</p>
      <ul v-else class="ph-keys" aria-label="Your passkeys">
        <li v-for="k in keys" :key="k.id" data-test="passkey-row">
          <div>
            <strong>{{ k.name || 'Passkey' }}</strong>
            <div class="ph-muted ph-small">Added {{ when(k.created) }} · {{ k.last_used ? 'last used ' + when(k.last_used) : 'never used' }}</div>
          </div>
          <q-btn flat round color="negative" icon="sym_o_delete" :aria-label="'Remove ' + (k.name || 'passkey')" data-test="passkey-remove" @click="askRemove = k" />
        </li>
      </ul>
      <q-input v-model="keyName" label="Name for the new passkey" outlined dense data-test="passkey-name" :disable="!!blocker" />
      <div class="ph-actions">
        <q-btn outline color="primary" icon="sym_o_passkey" label="Add a passkey" :disable="!!blocker" :loading="busy === 'add'" data-test="passkey-add" @click="addKey" />
      </div>
      <h3 class="ph-h3">Recovery code</h3>
      <p class="ph-muted">Use the recovery code to sign in if you lose your passkeys. For security, the server only stores a fingerprint of it, so it can't be shown again. If you've lost it, create a new one. The old one will stop working.</p>
      <div class="ph-actions">
        <q-btn outline color="primary" icon="sym_o_autorenew" label="Create a new recovery code" :disable="!owner" :loading="busy === 'rec'" data-test="recovery-regen" @click="regen" />
      </div>
      <p v-if="error" class="ph-error" role="alert" data-test="security-error"><q-icon name="sym_o_error" size="20px" aria-hidden="true" /> {{ error }}</p>
    </section>

    <LinkListSettings v-if="part === 'security' && mine.manage" />

    <q-dialog :model-value="!!askRemove" @update:model-value="askRemove = null">
      <q-card class="ph-dialog" data-test="remove-dialog">
        <q-card-section>
          <h2 class="ph-h3">Remove this passkey?</h2>
          <p>{{ askRemove && (askRemove.name || 'This passkey') }} will no longer work for signing in. Browsers that are already signed in stay signed in.</p>
        </q-card-section>
        <q-card-actions align="right">
          <q-btn flat no-caps label="Cancel" @click="askRemove = null" />
          <q-btn unelevated color="negative" label="Remove" data-test="remove-confirm" @click="doRemove" />
        </q-card-actions>
      </q-card>
    </q-dialog>

    <q-dialog v-model="recDialog" persistent>
      <q-card class="ph-dialog" data-test="recovery-dialog">
        <q-card-section>
          <h2 class="ph-h3">Save your recovery code</h2>
          <p>This is the only time it's shown. Your previous recovery code no longer works.</p>
          <p class="ph-code" data-test="recovery-shown">{{ shownCode }}</p>
        </q-card-section>
        <q-card-actions align="right">
          <q-btn unelevated color="primary" label="I've saved it" data-test="recovery-saved" @click="recDialog = false; shownCode = ''" />
        </q-card-actions>
      </q-card>
    </q-dialog>

    <section v-if="part === 'browser'" class="ph-card ph-section" aria-labelledby="set-device">
      <h2 id="set-device" class="ph-set-title">This browser</h2>
      <p class="ph-muted">Device ID: <span class="ph-mono">{{ state.dev || 'not connected' }}</span></p>
      <div>
        <h3 id="set-access" class="ph-h3">What this browser may do</h3>
        <dl class="ph-mine" aria-labelledby="set-access" data-test="my-access">
          <template v-for="k in KINDS" :key="k.id"><dt>{{ k.label }}</dt><dd :data-test="'my-' + k.id">{{ LEVEL_NAMES[mine.access[k.id] ?? 'off'] }}</dd></template>
          <dt>{{ MANAGE.label }}</dt><dd data-test="my-manage">{{ mine.manage ? 'On' : 'Off' }}</dd>
        </dl>
        <p class="ph-small ph-muted">{{ mine.manage ? 'You can change that in Settings, Devices.' : HOW }}</p>
      </div>
      <q-btn outline color="negative" label="Disconnect this browser" @click="forgetIt" />
    </section>
  </div>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'

/** which part: appearance, data, pair, weather, security or browser */
defineProps<{ part: string }>()
import { useRouter } from 'vue-router'
import { state, api, forget, connect, passkeyList, passkeyRemove, passkeyAdd, recoveryRegenerate, passkeyBlocker, signInSettings, type SignInSettings } from '../../cloud'
import { KINDS, LEVEL_NAMES, MANAGE, HOW, mine } from '../../access'
import { theme, applyTheme } from '../../theme'
import { getLayout, setLayout, DESKTOP_MIN_WIDTH, type Layout } from '../../desktop/layout'
import type { PasskeyInfo } from '../../proto'
import PairNewDevice from '../PairNewDevice.vue'
import WeatherSettings from '../WeatherSettings.vue'
import PasswordSettings from './PasswordSettings.vue'
import TwoStepSettings from './TwoStepSettings.vue'
import LinkListSettings from './LinkListSettings.vue'

const router = useRouter()
const choice = ref(theme.value)
const layout = ref(getLayout())
/** Switch at once: the desktop opens with Settings in a window; the classic layout shows this page. */
function applyLayout(v: Layout) {
  setLayout(v)
  router.push(v === 'desktop' ? '/desktop?open=settings' : '/settings')
}
const q = ref(state.settings.q)
const gray = ref(state.settings.gray)
const saved = ref(false)
async function apply() {
  try { await connect() } catch (e) { /* ignore */ }
  api.settings(q.value, gray.value)
  saved.value = true
}
// ---- Security ----
const keys = ref<PasskeyInfo[]>([])
const signIn = ref<SignInSettings | null>(null)
const owner = ref(false)
const blocker = passkeyBlocker()
const keyName = ref('This browser')
const busy = ref('')
const error = ref('')
const askRemove = ref<PasskeyInfo | null>(null)
const recDialog = ref(false)
const shownCode = ref('')
const when = (t: number) => new Date(t * 1000).toLocaleDateString(undefined, { year: 'numeric', month: 'short', day: 'numeric' })
async function loadKeys() {
  if (!mine.manage) return
  try { const j = await passkeyList(); keys.value = j.passkeys; owner.value = j.owner } catch (e) { error.value = (e as Error).message }
  try { signIn.value = await signInSettings() } catch (e) { error.value = (e as Error).message }
}
async function guard(kind: string, fn: () => Promise<unknown>) {
  error.value = ''
  busy.value = kind
  try { await fn() } catch (e) { error.value = /NotAllowed|cancel|timed out/i.test((e as Error).message) ? 'The passkey request was cancelled or timed out.' : (e as Error).message } finally { busy.value = '' }
}
const addKey = () => guard('add', async () => {
  const rec = await passkeyAdd(keyName.value.trim() || 'Passkey')
  await loadKeys()
  if (rec) { shownCode.value = rec; recDialog.value = true }
})
const regen = () => guard('rec', async () => { shownCode.value = (await recoveryRegenerate()).recovery; recDialog.value = true })
async function doRemove() {
  const k = askRemove.value
  askRemove.value = null
  if (!k) return
  await guard('rm', async () => { await passkeyRemove(k.id); await loadKeys() })
}
onMounted(loadKeys)

async function forgetIt() {
  await forget()
  router.replace('/pair')
}
</script>

<style scoped>
.ph-section { margin-top: var(--ph-s4); display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-section p { margin: 0; }
.ph-section h3 { margin-top: var(--ph-s3); }
.ph-h3 { font-size: var(--ph-text-h3, 1.1rem); margin: var(--ph-s2) 0 0; }
.ph-mine { display: grid; grid-template-columns: 1fr auto; gap: var(--ph-s2) var(--ph-s4); margin: var(--ph-s2) 0; }
.ph-mine dd { margin: 0; color: var(--ph-text-muted); }
.ph-keys { list-style: none; margin: 0; padding: 0; display: flex; flex-direction: column; gap: var(--ph-s2); }
.ph-keys li { display: flex; align-items: center; justify-content: space-between; gap: var(--ph-s3); padding: var(--ph-s3) 0; border-bottom: 1px solid var(--hd-c-divider); }
.ph-note { display: flex; gap: var(--ph-s2); align-items: flex-start; padding: var(--ph-s3); border-radius: var(--hd-radius-card); background: var(--ph-surface-2, var(--ph-bg)); }
.ph-error { display: flex; gap: var(--ph-s2); align-items: flex-start; color: var(--ph-negative); }
.ph-dialog { width: min(92vw, 440px); background: var(--hd-surface-overlay); color: var(--hd-c-fg); }
.ph-dialog p { margin: var(--ph-s3) 0 0; }
.ph-code { font-family: ui-monospace, Menlo, Consolas, monospace; font-size: 1.15rem; letter-spacing: 0.04em; padding: var(--ph-s3); border-radius: var(--ph-r-control); background: var(--ph-surface-2, var(--ph-bg)); word-break: break-all; user-select: all; }
.ph-actions { display: flex; align-items: center; gap: var(--ph-s4); }
.ph-ok { display: inline-flex; align-items: center; gap: var(--ph-s1); color: var(--ph-positive); }
.ph-mono { font-family: var(--ph-font-mono); font-size: var(--ph-text-small); overflow-wrap: anywhere; }

</style>
