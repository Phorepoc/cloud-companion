<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Two-step verification for the password sign-in: an authenticator app (TOTP, the QR code comes from the server) and the passkeys,
     each of which also counts as a second step. Required while the server can be reached from outside (server: login.go). -->
<template>
  <div class="ph-2fa" data-test="twostep-settings">
    <p v-if="info.required && !info.totp && !info.passkeys" class="ph-note ph-warn" role="alert" data-test="twostep-required">
      <q-icon name="sym_o_warning" size="20px" aria-hidden="true" />
      This server can be reached from outside your home, so a password alone can't sign in. Set up an authenticator app or add a passkey.
    </p>
    <p v-else-if="!info.required" class="ph-muted">Optional while this server is only reachable at home, and recommended. After your password, sign-in also asks for a code from an app or for a passkey.</p>
    <p v-else class="ph-muted">Required: this server can be reached from outside your home.</p>

    <div class="ph-row" data-test="twostep-totp">
      <div>
        <strong>Authenticator app</strong>
        <div class="ph-muted ph-small">{{ info.totp ? 'On. Sign-in asks for the 6-digit code it shows.' : 'Off.' }}</div>
      </div>
      <q-btn v-if="!info.totp && !enrol" outline color="primary" label="Set up" :disable="!info.password" :loading="busy === 'begin'" data-test="totp-begin" @click="begin" />
      <q-btn v-if="info.totp" flat color="negative" label="Turn off" data-test="totp-remove" @click="askRemove = true" />
    </div>
    <p v-if="!info.password" class="ph-muted ph-small">Set a password first: the app is the second step after it.</p>

    <div v-if="enrol" class="ph-stack" data-test="totp-enrol">
      <p>Scan this code with an authenticator app (for example Aegis, FreeOTP or Google Authenticator), then enter the code it shows.</p>
      <img v-if="enrol.qr" :src="enrol.qr" alt="QR code for your authenticator app" class="ph-qr" data-test="totp-qr" />
      <p class="ph-muted ph-small">Can't scan it? Enter this key by hand: <span class="ph-mono" data-test="totp-secret">{{ grouped(enrol.secret) }}</span></p>
      <q-input v-model="code" label="Code from the app" outlined dense inputmode="numeric" autocomplete="one-time-code" maxlength="6" data-test="totp-code" @keyup.enter="confirm" />
      <div class="ph-actions">
        <q-btn unelevated color="primary" label="Turn on" :loading="busy === 'confirm'" data-test="totp-confirm" @click="confirm" />
        <q-btn flat no-caps label="Cancel" @click="enrol = null" />
      </div>
    </div>

    <div class="ph-row" data-test="twostep-passkeys">
      <div>
        <strong>Passkeys</strong>
        <div class="ph-muted ph-small">{{ info.passkeys ? `${info.passkeys} ${info.passkeys === 1 ? 'passkey' : 'passkeys'}: each also works as the second step.` : 'None yet. A passkey also works as the second step.' }}</div>
      </div>
    </div>
    <p v-if="error" class="ph-error" role="alert" data-test="twostep-error"><q-icon name="sym_o_error" size="20px" aria-hidden="true" /> {{ error }}</p>

    <q-dialog v-model="askRemove">
      <q-card class="ph-dialog" data-test="totp-remove-dialog">
        <q-card-section class="ph-stack">
          <h2 class="ph-h3">Turn off the authenticator app?</h2>
          <p>Enter your password, or a code from the app, to confirm.</p>
          <q-input v-model="current" type="password" label="Password" outlined dense autocomplete="current-password" data-test="totp-remove-password" />
          <q-input v-model="removeCode" label="Or a code from the app" outlined dense inputmode="numeric" maxlength="6" data-test="totp-remove-code" />
        </q-card-section>
        <q-card-actions align="right">
          <q-btn flat no-caps label="Cancel" @click="askRemove = false" />
          <q-btn unelevated color="negative" label="Turn off" :loading="busy === 'remove'" data-test="totp-remove-confirm" @click="remove" />
        </q-card-actions>
      </q-card>
    </q-dialog>
  </div>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { totpBegin, totpConfirm, totpRemove, type SignInSettings } from '../../cloud'

defineProps<{ info: SignInSettings }>()
const emit = defineEmits<{ changed: [] }>()
const enrol = ref<{ secret: string; qr: string } | null>(null)
const code = ref('')
const busy = ref('')
const error = ref('')
const askRemove = ref(false)
const current = ref('')
const removeCode = ref('')
const grouped = (s: string) => s.replace(/(.{4})/g, '$1 ').trim()

async function run(kind: string, fn: () => Promise<unknown>) {
  error.value = ''
  busy.value = kind
  try { await fn(); return true } catch (e) { error.value = (e as Error).message; return false } finally { busy.value = '' }
}
const begin = () => run('begin', async () => { const r = await totpBegin(); enrol.value = { secret: r.secret, qr: r.qr }; code.value = '' })
const confirm = () => run('confirm', async () => { await totpConfirm(code.value.trim()); enrol.value = null; emit('changed') })
async function remove() {
  const ok = await run('remove', async () => { await totpRemove({ current: current.value || undefined, code: removeCode.value || undefined }); emit('changed') })
  current.value = removeCode.value = ''
  if (ok) askRemove.value = false
}
</script>

<style scoped>
.ph-2fa, .ph-stack { display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-2fa p { margin: 0; }
.ph-row { display: flex; align-items: center; justify-content: space-between; gap: var(--ph-s3); padding: var(--ph-s2) 0; border-bottom: 1px solid var(--hd-c-divider); }
.ph-note { display: flex; gap: var(--ph-s2); align-items: flex-start; padding: var(--ph-s3); border-radius: var(--hd-radius-card); background: var(--ph-surface-2, var(--ph-bg)); }
.ph-error { display: flex; gap: var(--ph-s2); align-items: flex-start; color: var(--ph-negative); }
.ph-actions { display: flex; align-items: center; gap: var(--ph-s4); }
.ph-qr { width: 200px; height: 200px; image-rendering: pixelated; background: #fff; padding: 8px; border-radius: var(--ph-r-control); }
.ph-mono { font-family: var(--ph-font-mono); overflow-wrap: anywhere; user-select: all; }
.ph-h3 { font-size: var(--ph-text-h3, 1.1rem); margin: 0; }
.ph-dialog { width: min(92vw, 440px); background: var(--hd-surface-overlay); color: var(--hd-c-fg); }
</style>
