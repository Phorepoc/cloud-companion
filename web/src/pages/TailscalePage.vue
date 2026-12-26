<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Tailscale (owner only, on a board set up by the host manager; docs/tailscale.md): the server's private address away from home.
     For people who have never seen a terminal: install, open Tailscale's own sign-in (or scan it), and the page notices by itself
     when that is done, when the machine is approved, and when MagicDNS and HTTPS are switched on. The states come from the
     manager (internal/host/tailscale.go, GET /phe/host/tailscale); a server set up by hand has none: the page says where to look. -->
<template>
  <q-page class="ph-page ph-ts" data-test="tailscale" :data-state="ts?.state" :data-https="ts?.https">
    <h1>Tailscale</h1>
    <HdStatusState v-if="!mine.manage" icon="lock" title="This device can't manage Cloud Companion" :text="HOW" />
    <HdStatusState v-else-if="available === null || (available && !ts)" state="loading" title="Connecting to the server" text="One moment…" />
    <p v-else-if="!available && unreachable" class="ph-muted" data-test="ts-unreachable">This server's system manager isn't answering
      yet. It can take a few minutes after the server starts; this page keeps trying.</p>
    <p v-else-if="!available" class="ph-muted" data-test="ts-by-hand">This server wasn't installed from a Cloud Companion image, so
      Tailscale can't be managed here. <a :href="DOCS" target="_blank" rel="noopener noreferrer">How to add it yourself</a>.</p>
    <template v-else-if="ts">
      <!-- not installed -->
      <template v-if="ts.state === 'off'">
        <p>Use this server when you're away from home, at a private HTTPS address that only your own devices can open. Nothing is opened to
          the internet, and your router needs no changes.</p>
        <ul class="ph-ts__facts">
          <li>You need a Tailscale account, and the Tailscale app on each phone or computer you want to use.</li>
          <li>Your data is encrypted between your devices, and Tailscale can't read it. Tailscale does see your account, the names of your
            devices and when they connect.</li>
        </ul>
        <p v-if="fit" class="ph-muted" data-test="ts-wont-fit">{{ fit }}</p>
        <div v-else class="ph-ts__acts">
          <HdButton variant="accent" :disabled="installing" data-test="ts-install" @click="install">{{ installing ? 'Installing…' : 'Install Tailscale' }}</HdButton>
          <HdButton variant="plain" href="https://tailscale.com/" target="_blank" rel="noopener noreferrer">About Tailscale</HdButton>
        </div>
        <HdProgressBar v-if="installing" indeterminate label="Installing Tailscale" />
      </template>

      <!-- every state's words are the manager's (internal/host/tailscale_words.go), the same as in the board's setup page -->
      <HdStatusState v-else-if="ts.state === 'busy' || ts.state === 'starting'" state="loading" :title="ts.words.title" :text="ts.words.text" />
      <section v-else-if="ts.state === 'failing'" class="ph-ts__hero is-bad" role="alert">
        <q-icon name="sym_o_error" size="24px" aria-hidden="true" />
        <div><h2>{{ ts.words.title }}</h2><p>{{ ts.words.text }}</p><p data-test="ts-home">{{ ts.home }}</p></div>
      </section>

      <!-- a sign-in is open: the link, the same as a code, and nothing else to do here -->
      <section v-else-if="ts.state === 'waiting'" class="ph-ts__wait" data-test="ts-waiting">
        <h2>{{ ts.words.title }}</h2>
        <p>{{ ts.words.text }}</p>
        <img v-if="ts.qr" :src="ts.qr" alt="QR code of Tailscale's sign-in page" class="ph-ts__qr" data-test="ts-qr">
        <div class="ph-ts__acts">
          <HdButton variant="accent" :href="ts.authUrl" target="_blank" rel="noopener noreferrer" data-test="ts-open-login">{{ ts.words.link?.label }}</HdButton>
          <HdButton @click="copy(ts.authUrl || '', 'link')">{{ copied === 'link' ? 'Copied' : 'Copy link' }}</HdButton>
        </div>
        <p class="ph-ts__line" role="status"><q-spinner size="20px" aria-hidden="true" /> {{ ts.words.after }}</p>
        <div class="ph-ts__acts">
          <HdButton variant="plain" size="small" :disabled="!!busy" data-test="ts-new-link" @click="connect(true)">{{ busy === 'connect' ? 'Getting a new link…' : 'Get a new link' }}</HdButton>
          <HdButton v-if="!ts.account" variant="plain" size="small" :disabled="!!busy" data-test="ts-cancel" @click="disconnect">Cancel</HdButton>
        </div>
      </section>

      <section v-else-if="ts.state === 'approval'" class="ph-ts__hero" role="status" data-test="ts-approval">
        <q-icon name="sym_o_hourglass_top" size="24px" aria-hidden="true" />
        <div>
          <h2>{{ ts.words.title }}</h2>
          <p><Words :text="ts.words.text" /> {{ ts.words.after }}</p>
          <div class="ph-ts__acts">
            <HdButton variant="accent" :href="ts.words.link?.url" target="_blank" rel="noopener noreferrer">{{ ts.words.link?.label }}</HdButton>
            <HdButton variant="plain" :disabled="!!busy" @click="disconnect">Cancel</HdButton>
          </div>
        </div>
      </section>

      <!-- signed out, or the sign-in or its link ended: connect -->
      <template v-else-if="ts.words.connect">
        <section v-if="ts.state !== 'signed-out'" class="ph-ts__hero is-bad" role="alert" data-test="ts-ended">
          <q-icon name="sym_o_error" size="24px" aria-hidden="true" />
          <div>
            <h2>{{ ts.words.title }}</h2>
            <p>{{ ts.words.text }}</p>
            <p v-if="ts.state !== 'link-expired'" data-test="ts-home">{{ ts.home }}</p>
          </div>
        </section>
        <p v-if="ts.message && ts.state === 'signed-out'" class="ph-err" role="alert">{{ ts.message }}.</p>
        <form class="ph-ts__form" data-test="ts-form" @submit.prevent="connect(false)">
          <template v-if="ts.state === 'signed-out'">
            <h2>{{ ts.words.title }}</h2>
            <HdTextField v-model="name" label="Name of this server" autocomplete="off" :helper="ts.form?.nameHelp" data-test="ts-name" />
          </template>
          <template v-if="useKey">
            <HdTextField v-model="key" type="password" label="Auth key" autocomplete="off" :helper="ts.form?.keyHelp" data-test="ts-key" />
            <p class="ph-muted ph-ts__p"><Words :text="ts.form?.keyHow" /></p>
          </template>
          <div class="ph-ts__acts">
            <HdButton type="submit" variant="accent" :disabled="!!busy" data-test="ts-connect">{{ busy === 'connect' ? 'Connecting…' : useKey ? 'Connect' : ts.words.connect }}</HdButton>
            <HdButton variant="plain" :disabled="!!busy" data-test="ts-use-key" @click="useKey = !useKey; key = ''">{{ useKey ? 'Sign in instead' : 'Use an auth key' }}</HdButton>
          </div>
        </form>
      </template>

      <!-- in: the address, what is still missing for it, and what is set -->
      <template v-else>
        <section class="ph-ts__hero" :class="{ 'is-ok': ts.words.kind === 'ok', 'is-bad': ts.words.kind === 'bad' }" role="status" data-test="ts-status">
          <q-icon :name="ts.state === 'offline' ? 'sym_o_cloud_off' : { ok: 'sym_o_check_circle', bad: 'sym_o_error', wait: 'sym_o_hourglass_top', ask: 'sym_o_hourglass_top' }[ts.words.kind]" size="24px" aria-hidden="true" />
          <div>
            <h2>{{ ts.words.title }}</h2>
            <p><Words :text="ts.words.text" /></p>
            <template v-if="ts.words.kind === 'ok'">
              <p class="ph-ts__addr" data-test="ts-url">{{ ts.url }}</p>
              <div class="ph-ts__acts">
                <HdButton variant="accent" :href="ts.url" target="_blank" rel="noopener noreferrer" data-test="ts-open">Open</HdButton>
                <HdButton data-test="ts-copy" @click="copy(ts.url || '', 'url')">{{ copied === 'url' ? 'Copied' : 'Copy' }}</HdButton>
              </div>
            </template>
            <p v-if="ts.httpsError" class="ph-muted ph-small" data-test="ts-https-error">{{ ts.httpsError }}</p>
            <ol v-if="ts.words.steps" class="ph-ts__steps" data-test="ts-https-steps">
              <li v-for="s in ts.words.steps" :key="s.text" :class="{ 'is-done': s.done }">
                <q-icon v-if="s.done" name="sym_o_check" size="20px" aria-label="Done:" /> <Words :text="s.text" /></li>
            </ol>
            <div v-if="ts.words.link" class="ph-ts__acts">
              <HdButton variant="accent" :href="ts.words.link.url" target="_blank" rel="noopener noreferrer" data-test="ts-open-dns">{{ ts.words.link.label }}</HdButton>
            </div>
            <p v-if="ts.words.after" class="ph-muted ph-ts__p">{{ ts.words.after }}</p>
            <p v-if="ts.words.kind === 'bad'" data-test="ts-home">{{ ts.home }}</p>
          </div>
        </section>

        <section v-if="ts.keyExpiring" class="ph-ts__hero is-bad" role="alert" data-test="ts-expiring">
          <q-icon name="sym_o_schedule" size="24px" aria-hidden="true" />
          <div>
            <h2>Sign in again by {{ day(ts.keyExpiry) }}</h2>
            <p>After that, your devices can't reach this server through Tailscale. Sign in again now, or keep it signed in for good: open
              <a :href="ADMIN + 'machines'" target="_blank" rel="noopener noreferrer">Tailscale's machines</a>, find <b>{{ ts.name }}</b>, open its menu and
              select <b>Disable key expiry</b>.</p>
            <div class="ph-ts__acts"><HdButton :disabled="!!busy" data-test="ts-renew" @click="asking = 'renew'">Sign in again</HdButton></div>
          </div>
        </section>

        <div class="ph-ts__list" data-test="ts-details">
          <HdListItem title="Account" :subtitle="ts.account || 'Unknown'" data-test="ts-account" />
          <HdListItem v-if="ts.tailnet && ts.tailnet !== ts.account" title="Tailnet" :subtitle="ts.tailnet" data-test="ts-tailnet" />
          <HdListItem title="Name of this server" :subtitle="ts.name" drilldown clickable data-test="ts-rename" @click="startRename" />
          <HdListItem title="Address for phones" :subtitle="phone" data-test="ts-phone">
            <template #trailing><HdButton size="small" @click="copy(phone, 'phone')">{{ copied === 'phone' ? 'Copied' : 'Copy' }}</HdButton></template>
          </HdListItem>
          <HdListItem v-if="!ts.keyExpiring" title="Signed in until" :subtitle="ts.keyExpiry ? day(ts.keyExpiry) : 'No end date'" data-test="ts-expiry" />
        </div>

        <h2 class="ph-ts__sub">Good to know</h2>
        <ul class="ph-ts__facts">
          <li>Each phone and computer needs <a href="https://tailscale.com/download" target="_blank" rel="noopener noreferrer">the Tailscale app</a>, signed in to
            the same account.</li>
          <li v-if="ts.words.kind !== 'bad'" data-test="ts-home">{{ ts.home }}</li>
          <li>To your browser, the Tailscale address is a new place: connect there once. <b>Passkeys made at another address don't work
            there</b>; add one when you're connected. A password works there together with two-step verification.</li>
        </ul>
        <div class="ph-ts__acts">
          <HdButton variant="negative" size="small" :disabled="!!busy" data-test="ts-disconnect" @click="asking = 'disconnect'">Disconnect</HdButton>
        </div>
      </template>
      <p v-if="error" class="ph-err" role="alert" data-test="ts-error">{{ error }}</p>
    </template>

    <q-dialog :model-value="!!asking" @update:model-value="(v: boolean) => { if (!v) asking = '' }">
      <q-card class="ph-dialog" data-test="ts-dialog">
        <form @submit.prevent="confirm">
          <q-card-section class="ph-ts__dlg">
            <template v-if="asking === 'disconnect'">
              <h2>Disconnect from Tailscale?</h2>
              <p>Your devices can't reach this server through Tailscale until you connect it again. Its address at home keeps working.</p>
            </template>
            <template v-else-if="asking === 'renew'">
              <h2>Sign in again?</h2>
              <p>The Tailscale address stops working until you finish signing in.</p>
            </template>
            <template v-else>
              <h2>Rename this server</h2>
              <p>The address changes with the name. Devices connect again at the new one, and passkeys made at the old one don't work there.</p>
              <HdTextField v-model="name" label="Name" autocomplete="off" helper="Listed publicly when the address gets its certificate." data-test="ts-new-name" />
            </template>
            <p v-if="here" class="ph-err" data-test="ts-here"><b>You're using the Tailscale address right now</b>, so this page will stop answering.
              Open the server at its address at home first.</p>
          </q-card-section>
          <q-card-actions align="right">
            <HdButton variant="plain" @click="asking = ''">Cancel</HdButton>
            <HdButton type="submit" :variant="asking === 'disconnect' ? 'negative' : 'accent'" data-test="ts-confirm">{{ asking === 'disconnect' ? 'Disconnect' : asking === 'renew' ? 'Sign in again' : 'Rename' }}</HdButton>
          </q-card-actions>
        </form>
      </q-card>
    </q-dialog>
  </q-page>
</template>

<script setup lang="ts">
import { computed, h, onBeforeUnmount, ref, watch } from 'vue'
import { HdButton, HdListItem, HdProgressBar, HdStatusState, HdTextField } from '@etesian-design/vue'
import { HOW, mine } from '../access'
import { apiCall } from '../cloud'
import { toast } from '../toast'

interface Tailscale {
  on: boolean
  state: 'off' | 'busy' | 'starting' | 'failing' | 'signed-out' | 'waiting' | 'link-expired' | 'approval' | 'expired' | 'stopped' | 'offline' | 'connected'
  message?: string; authUrl?: string; qr?: string; account?: string; tailnet?: string; name?: string; dnsName?: string; ips?: string[]
  https?: 'magicdns-off' | 'https-off' | 'getting' | 'failed' | 'ready'; httpsError?: string; url?: string; keyExpiry?: string; keyExpiring?: boolean
  words: { kind: 'wait' | 'ask' | 'ok' | 'bad'; title: string; text: string; steps?: { text: string; done?: boolean }[]; link?: { label: string; url: string }; after?: string; connect?: string }
  form?: { nameHelp: string; keyHelp: string; keyHow: string }
  home?: string // the other way in, when this one has a problem
}
/** The manager's words: **bold** and [link](https://...). */
const Words = (p: { text?: string }) => (p.text || '').split(/(\*\*.+?\*\*|\[.+?\]\(https:.+?\))/).map((x) => {
  const l = /^\[(.+)\]\((https:.+)\)$/.exec(x)
  return l ? h('a', { href: l[2], target: '_blank', rel: 'noopener noreferrer' }, l[1]) : x.startsWith('**') ? h('b', x.slice(2, -2)) : x
})
Words.props = ['text']
const ADMIN = 'https://console.tailscale.com/admin/'
const DOCS = 'https://github.com/Phorepoc/cloud-companion/blob/main/docs/tailscale.md'

const available = ref<boolean | null>(null)
const unreachable = ref(false)
const ts = ref<Tailscale | null>(null)
const fit = ref('') // why it can't be installed here
const installing = ref(false)
const busy = ref<'' | 'connect' | 'disconnect' | 'rename'>('')
const error = ref('')
const name = ref('')
const key = ref('')
const useKey = ref(false)
const copied = ref('')
const asking = ref<'' | 'disconnect' | 'renew' | 'rename'>('')

const phone = computed(() => (ts.value?.https === 'magicdns-off' ? ts.value.ips?.[0] : ts.value?.dnsName) + ':7400')
const here = computed(() => !!ts.value?.dnsName && location.hostname === ts.value.dnsName)
const day = (iso?: string) => (iso ? new Date(iso).toLocaleDateString([], { day: 'numeric', month: 'long', year: 'numeric' }) : '')

/** The answer of the manager; the name field follows the server's until someone types in it. */
function show(t: Tailscale) {
  if (!asking.value && (!name.value || name.value === ts.value?.name)) name.value = t.name || ''
  ts.value = t
}
async function load() {
  try {
    if (!available.value) {
      const h = await apiCall('GET', '/phe/host')
      available.value = !!h.available
      unreachable.value = !h.available && !!h.board
      if (!h.available) return
    }
    if (busy.value) return
    const t = await apiCall('GET', '/phe/host/tailscale') as Tailscale
    if (busy.value) return // asked before the change that is under way
    if (t.state === 'off' && ts.value?.state !== 'off') await loadFit()
    show(t)
  } catch (e) {
    if (available.value === null) { available.value = false; unreachable.value = true }
    else if (!ts.value) error.value = (e as Error).message
    /* a moment without an answer (Cloud Companion restarts when the feature is installed): the page keeps what it shows and asks again */
  }
}
async function loadFit() {
  const f = ((await apiCall('GET', '/phe/host/features')).features || []).find((x: { id: string }) => x.id === 'tailscale')
  fit.value = !f ? 'This version of the server has no Tailscale. Install the latest update first.' : f.fits ? '' : (f.why || 'Not available on this server')
}

// the page asks often while the person is doing something on Tailscale's pages, and now and then otherwise
let timer = 0
let gone = false
async function tick() {
  if (mine.manage && !document.hidden) await load()
  if (gone) return
  const t = ts.value
  const soon = !t || installing.value || t.https === 'getting' || t.https === 'magicdns-off' || t.https === 'https-off' || ['waiting', 'approval', 'starting', 'busy'].includes(t.state)
  timer = window.setTimeout(tick, soon ? 2500 : 10000)
}
// at once: the page can open before the connection says this device is the owner, and people come back to it from Tailscale's page
function now() { clearTimeout(timer); void tick() }
const back = () => { if (!document.hidden) now() }
watch(() => mine.manage, now, { immediate: true })
document.addEventListener('visibilitychange', back)
onBeforeUnmount(() => { gone = true; clearTimeout(timer); document.removeEventListener('visibilitychange', back) })

// installing restarts Cloud Companion, this page's server included: the job is followed through that gap
async function install() {
  error.value = ''
  installing.value = true
  try {
    let j = await apiCall('POST', '/phe/host/features/tailscale', { settings: {} })
    for (let away = 0; j.state === 'running';) {
      await new Promise((r) => setTimeout(r, 1000))
      try { j = await apiCall('GET', '/phe/host/jobs/' + j.id); away = 0 } catch (e) {
        if ((e as Error).message.includes('no such job')) break
        if (++away > 600) throw e
      }
    }
    if (j.state === 'failed') error.value = "Couldn't install Tailscale: " + (j.error || 'unknown error') + '. Nothing was changed.'
  } catch (e) { error.value = (e as Error).message }
  finally { installing.value = false; now() }
}

async function ask(what: 'connect' | 'disconnect' | 'rename', method: string, path: string, body?: unknown) {
  error.value = ''
  busy.value = what
  try { show(await apiCall(method, '/phe/host/tailscale/' + path, body) as Tailscale); return true } catch (e) {
    error.value = (e as Error).message.replace(/([^.])$/, '$1.')
    return false
  } finally { busy.value = ''; now() }
}
async function connect(renew: boolean) {
  if (useKey.value && !key.value.trim()) { error.value = 'Enter an auth key.'; return }
  const k = key.value.trim()
  key.value = '' // not kept on the page either
  if (await ask('connect', 'POST', 'connect', { name: ts.value?.state === 'signed-out' ? name.value.trim() : ts.value?.name, authKey: k, renew })) useKey.value = false
}
async function disconnect() { if (await ask('disconnect', 'POST', 'disconnect')) toast('Disconnected from Tailscale') }
function startRename() { name.value = ts.value?.name || ''; asking.value = 'rename' }
async function confirm() {
  const a = asking.value
  asking.value = ''
  if (a === 'disconnect') await disconnect()
  if (a === 'renew') await connect(true)
  if (a === 'rename' && name.value.trim() !== ts.value?.name && (await ask('rename', 'PUT', 'name', { name: name.value.trim() }))) toast('Renamed')
}

// at http:// addresses browsers have no clipboard API, and this page is mostly opened at one
async function copy(text: string, what: string) {
  try { await navigator.clipboard.writeText(text) } catch {
    const t = Object.assign(document.createElement('textarea'), { value: text })
    document.body.append(t)
    t.select()
    const ok = document.execCommand('copy')
    t.remove()
    if (!ok) return
  }
  copied.value = what
  setTimeout(() => { if (copied.value === what) copied.value = '' }, 2000)
}
</script>

<style scoped>
.ph-ts h2 { font-size: var(--ph-text-title-s); margin: 0 0 var(--ph-s2); }
.ph-ts__hero { display: flex; gap: var(--ph-s3); align-items: flex-start; padding: var(--ph-s4); margin: var(--ph-s3) 0; border: 1px solid var(--hd-c-divider); border-radius: var(--ph-r-card, 16px); }
.ph-ts__hero > div { flex: 1; min-width: 0; }
.ph-ts__hero > .q-icon { color: var(--ph-accent); margin-top: 2px; }
.ph-ts__hero.is-ok > .q-icon { color: var(--ph-positive); }
.ph-ts__hero.is-bad > .q-icon { color: var(--ph-negative); }
.ph-ts__hero p, .ph-ts__p { margin: 0 0 var(--ph-s3); }
.ph-ts__hero p:last-child { margin-bottom: 0; }
.ph-ts__addr { font-size: var(--ph-text-title-s); overflow-wrap: anywhere; user-select: all; }
.ph-ts__acts { display: flex; flex-wrap: wrap; gap: var(--ph-s2); margin: var(--ph-s3) 0; }
.ph-ts__wait { margin-top: var(--ph-s3); }
/* a code is read in dark on white, in dark mode too */
.ph-ts__qr { display: block; width: 216px; height: 216px; padding: var(--ph-s2); background: #fff; border: 1px solid var(--hd-c-divider); border-radius: var(--ph-r-control); image-rendering: pixelated; }
.ph-ts__line { display: flex; align-items: center; gap: var(--ph-s2); margin: var(--ph-s3) 0; }
.ph-ts__form { display: flex; flex-direction: column; gap: var(--ph-s3); max-width: 520px; margin-top: var(--ph-s3); }
.ph-ts__form .ph-ts__acts, .ph-ts__form .ph-ts__p, .ph-ts__form h2 { margin: 0; }
.ph-ts__steps, .ph-ts__facts { margin: 0 0 var(--ph-s3); padding-left: 1.4em; }
.ph-ts__steps li, .ph-ts__facts li { margin-bottom: var(--ph-s2); }
.ph-ts__steps .is-done { color: var(--ph-text-muted); }
.ph-ts__steps .q-icon { color: var(--ph-positive); }
.ph-ts__list { margin: var(--ph-s3) 0; }
.ph-ts__sub { margin-top: var(--ph-s6) !important; }
.ph-ts__dlg { display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-ts__dlg p { margin: 0; }
.ph-ts p a, .ph-ts li a { color: var(--ph-accent); }
.ph-err { color: var(--ph-negative); margin: var(--ph-s3) 0 0; }
</style>
