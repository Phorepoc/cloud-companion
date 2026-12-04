<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<template>
  <q-page class="ph-page">
    <h1>Devices</h1>
    <p class="ph-muted">The phones, computers and browsers connected to your account.</p>
    <HdStatusState v-if="!state.admin" icon="lock" title="Only admin devices can manage devices"
                text="The first device you connect is an admin. To add more, run phecloud paircode --admin on the server." />
    <q-banner v-if="state.adminError" inline-actions class="ph-note is-error q-mb-md" role="alert">{{ state.adminError }}</q-banner>
    <HdStatusState v-if="state.admin && !state.deviceList.length" state="loading" title="Loading devices" text="One moment…" />
    <ul v-if="state.admin && state.deviceList.length" class="ph-list" data-test="device-list">
      <li v-for="d in state.deviceList" :key="d.id" class="q-item ph-row" :class="{ 'is-revoked': d.revoked }" :data-test="'device-' + d.id">
        <HdThumbnail :icon="/phone|n9|android|symbian/i.test(d.name || '') ? 'phone' : 'globe'" :size="32" :color="d.admin ? '#F77219' : '#4591FF'" />
        <div class="ph-row-main">
          <div class="ph-row-title">
            {{ d.name || d.id }}
            <q-badge v-if="d.id === state.dev" color="positive" text-color="white" label="This browser" />
            <q-badge v-if="d.admin" outline color="primary" label="Admin" />
            <q-badge v-if="d.revoked" outline color="grey-8" label="Signed out" />
          </div>
          <div class="ph-small ph-muted">Connected {{ fmt(d.created) }}. Last seen {{ d.seen ? fmt(d.seen) : 'never' }}.</div>
        </div>
        <q-btn v-if="d.id !== state.dev" flat color="negative" label="Sign out" :disable="d.revoked" :data-test="'revoke-' + d.id"
               :aria-label="'Sign out ' + (d.name || d.id)" @click="confirm(d)" />
      </li>
    </ul>
    <q-btn v-if="state.admin" flat icon="sym_o_refresh" label="Refresh" class="q-mt-sm" @click="api.devices()" />

    <section v-if="state.admin" class="ph-apppw" aria-labelledby="apppw-h">
      <div class="ph-head2">
        <HdSectionHeader id="apppw-h" title="App passwords" class="col" />
        <q-btn unelevated color="primary" icon="sym_o_add" label="Add a device" :disable="noHub" data-test="apppw-new" @click="addOpen = true; addName = ''; addDays = 0; addError = ''" />
      </div>
      <p class="ph-muted">Phones and apps that can't sign in the usual way (for mail, calendar and contacts) each get their own password. You can revoke it here at any time.</p>
      <p v-if="noHub" class="ph-note" role="note" data-test="apppw-no-hub"><q-icon name="sym_o_info" size="20px" aria-hidden="true" /> Mail, contacts and calendar isn't set up on this server, so app passwords aren't available.</p>
      <q-banner v-else-if="apppwError" inline-actions class="ph-note is-error q-mb-md" role="alert">{{ apppwError }}</q-banner>
      <HdStatusState v-if="apppwLoaded && !apppws.length && !apppwError && !noHub" icon="lock" title="No app passwords yet" text="Add a device to get a password for it." />
      <ul v-if="apppws.length" class="ph-list" data-test="apppw-list">
        <li v-for="p in apppws" :key="p.id" class="ph-row" :data-test="'apppw-row-' + p.id">
          <HdThumbnail icon="lock" :size="32" color="#6A6A6A" />
          <div class="ph-row-main">
            <div class="ph-row-title">{{ p.name }}</div>
            <div class="ph-small ph-muted">Created {{ p.created ? new Date(p.created).toLocaleDateString() : 'earlier' }}. {{ p.expires ? 'Expires ' + new Date(p.expires).toLocaleDateString() + '.' : 'Does not expire.' }}</div>
          </div>
          <q-btn flat color="negative" label="Revoke" :aria-label="'Revoke the password for ' + p.name" :data-test="'apppw-revoke-' + p.id" @click="revokePw(p)" />
        </li>
      </ul>
    </section>

    <q-dialog :model-value="!!asking" @update:model-value="(v: boolean) => { if (!v && !askBusy) asking = null }">
      <q-card class="ph-dialog" data-test="devices-confirm">
        <q-card-section><h2>{{ asking?.title }}</h2><p>{{ asking?.text }}</p></q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Cancel" :disable="askBusy" data-test="devices-confirm-cancel" @click="asking = null" />
          <q-btn unelevated color="negative" :label="asking?.ok" :loading="askBusy" data-test="devices-confirm-ok" @click="askOk" />
        </q-card-actions>
      </q-card>
    </q-dialog>

    <q-dialog v-model="addOpen" persistent>
      <q-card class="ph-dialog" data-test="apppw-form">
        <form @submit.prevent="createPw">
          <q-card-section class="ph-formcol">
            <h2>Add a device</h2>
            <q-input v-model="addName" label="Device name" outlined autofocus hint="For example: Old phone" data-test="apppw-name" />
            <q-select v-model="addDays" :options="[{ label: 'Never expires', value: 0 }, { label: 'In 30 days', value: 30 }, { label: 'In a year', value: 365 }]" label="Expires" outlined emit-value map-options />
            <p v-if="addError" class="ph-err" role="alert">{{ addError }}</p>
          </q-card-section>
          <q-card-actions align="right">
            <q-btn flat label="Cancel" :disable="adding" @click="addOpen = false" />
            <q-btn unelevated color="primary" label="Create password" type="submit" :loading="adding" data-test="apppw-create" />
          </q-card-actions>
        </form>
      </q-card>
    </q-dialog>

    <q-dialog v-model="secretOpen" persistent>
      <q-card class="ph-dialog" data-test="apppw-secret-dialog">
        <q-card-section class="ph-formcol">
          <h2>Password for {{ created.name }}</h2>
          <p><strong>Copy it now.</strong> It's only shown once. If you lose it, revoke it and create a new one.</p>
          <dl class="ph-facts">
            <dt>User name</dt><dd class="ph-mono">{{ created.owner }}</dd>
            <dt>Password</dt><dd class="ph-mono" data-test="apppw-secret">{{ created.secret }}</dd>
            <dt>Server</dt><dd class="ph-mono">{{ created.domain || 'Your server address' }}</dd>
          </dl>
        </q-card-section>
        <q-card-actions align="right">
          <q-btn flat icon="sym_o_content_copy" label="Copy password" @click="copySecret" />
          <q-btn unelevated color="primary" label="Done" data-test="apppw-done" @click="secretOpen = false" />
        </q-card-actions>
      </q-card>
    </q-dialog>
  </q-page>
</template>

<script setup lang="ts">
import { ref, onMounted } from 'vue'
import { state, api, connect, hubCall } from '../cloud'
import type { AppPassword, DeviceInfo } from '../proto'
import { toast } from '../toast'
import { HdSectionHeader, HdStatusState, HdThumbnail } from '@etesian-design/vue'

const fmt = (t: number) => new Date(t * 1000).toLocaleString()
// asking first, in the app's own dialog (the browser's pop-up looked foreign and can be switched off for a site)
const asking = ref<{ title: string; text: string; ok: string; run: () => Promise<void> } | null>(null)
const askBusy = ref(false)
async function askOk() {
  const a = asking.value
  if (!a || askBusy.value) return
  askBusy.value = true
  try { await a.run() } finally { askBusy.value = false; asking.value = null }
}
function confirm(d: DeviceInfo) {
  asking.value = { title: 'Sign out ' + (d.name || d.id) + '?', text: 'It will need a new code to connect again.', ok: 'Sign out',
    run: async () => { api.revoke(d.id); await new Promise((r) => setTimeout(r, 300)); api.devices() } }
}

// ---- app passwords (the hub's per-device passwords) ----
const apppws = ref<AppPassword[]>([])
const apppwLoaded = ref(false)
const apppwError = ref('')
const noHub = ref(false)   // the mail hub is not set up: app passwords are for it, so there are none to add
const addOpen = ref(false)
const addName = ref('')
const addDays = ref(0)
const addError = ref('')
const adding = ref(false)
const secretOpen = ref(false)
// the password just made: shown once, with what a mail app needs
const created = ref({ name: '', secret: '', owner: '', domain: '' })

async function loadPw() {
  if (!state.admin) return
  apppwError.value = ''
  noHub.value = false
  try {
    apppws.value = (await hubCall({ op: 'apppw.list' })).apppws || []
  } catch (e) {
    noHub.value = /not set up/i.test((e as Error).message)
    if (!noHub.value) apppwError.value = (e as Error).message
  } finally {
    apppwLoaded.value = true
  }
}
async function createPw() {
  adding.value = true
  addError.value = ''
  try {
    const r = await hubCall({ op: 'apppw.add', name: addName.value, days: addDays.value || undefined })
    created.value = { name: addName.value, secret: r.secret ?? '', owner: r.owner ?? '', domain: r.domain ?? '' }
    addOpen.value = false
    secretOpen.value = true
    await loadPw()
  } catch (e) {
    addError.value = (e as Error).message
  } finally {
    adding.value = false
  }
}
function revokePw(p: AppPassword) {
  asking.value = { title: 'Revoke the password for ' + p.name + '?', text: 'That device can no longer read your mail, calendar or contacts.', ok: 'Revoke',
    run: async () => {
      try {
        await hubCall({ op: 'apppw.revoke', id2: p.id })
        toast('Password revoked')
      } catch (e) {
        apppwError.value = (e as Error).message
      }
      await loadPw()
    } }
}
async function copySecret() {
  try { await navigator.clipboard.writeText(created.value.secret); toast('Password copied') } catch (e) { toast('Couldn\'t copy. Select the password and copy it manually.') }
}
onMounted(async () => {
  try { await connect() } catch (e) { /* the status in the top bar shows it */ }
  api.devices()
  loadPw()
})
</script>

<style scoped>
.ph-list { list-style: none; padding: 0; margin: var(--ph-s4) 0 0; }
.ph-row { display: flex; align-items: center; gap: 12px; padding: 8px 12px; border-bottom: 1px solid var(--hd-c-divider); }
.ph-row.is-revoked { opacity: .6; }
.ph-row-main { flex: 1; min-width: 0; }
.ph-row-title { font: 400 var(--hd-font-size-large)/1.25 var(--hd-font-family-light); display: flex; flex-wrap: wrap; gap: var(--ph-s2); align-items: center; overflow-wrap: anywhere; }
.ph-apppw { margin-top: var(--ph-s6); }
.ph-head2 { display: flex; align-items: center; gap: var(--ph-s3); margin-bottom: var(--ph-s2); }
.ph-head2 .hd-section-header { padding-left: 0; }
.ph-dialog { width: min(94vw, 480px); }
.ph-formcol { display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-err { color: var(--ph-negative); margin: 0; }
.ph-facts { display: grid; grid-template-columns: auto 1fr; gap: var(--ph-s1) var(--ph-s3); margin: 0; }
.ph-facts dt { color: var(--ph-text-muted); }
.ph-facts dd { margin: 0; overflow-wrap: anywhere; }
.ph-mono { font-family: var(--ph-font-mono); font-size: var(--ph-text-small); }
</style>
