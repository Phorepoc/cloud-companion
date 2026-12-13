<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- The owner's user name and password (server: internal/webui/login.go). Without a password yet: "Set a password". With one: change
     it, proven by the current password or a code from the authenticator app. `first`: the step right after the first owner pairs. -->
<template>
  <div class="ph-pw" data-test="password-settings">
    <template v-if="!info.password">
      <p v-if="!first" class="ph-note" role="note" data-test="password-prompt">
        <q-icon name="sym_o_info" size="20px" aria-hidden="true" />
        Set a password to sign in on a new browser with your user name, without a pairing code or a passkey.
      </p>
    </template>
    <p v-else class="ph-muted" data-test="password-current">Your user name is <strong>{{ info.username }}</strong>.</p>
    <form class="ph-stack" @submit.prevent="save">
      <q-input v-model="username" label="User name" outlined dense autocomplete="username" autocapitalize="none" spellcheck="false" data-test="pw-username" />
      <template v-if="info.password">
        <q-input v-model="current" type="password" label="Current password" outlined dense autocomplete="current-password" data-test="pw-current"
                 :hint="info.totp ? 'Or leave it empty and enter a code from your authenticator app below.' : ''" />
        <q-input v-if="info.totp" v-model="code" label="Authenticator code" outlined dense inputmode="numeric" autocomplete="one-time-code" maxlength="6" data-test="pw-code" />
      </template>
      <q-input v-model="password" type="password" :label="info.password ? 'New password' : 'Password'" outlined dense autocomplete="new-password" hint="At least 10 characters." data-test="pw-new" />
      <q-input v-model="again" type="password" label="Type it again" outlined dense autocomplete="new-password" data-test="pw-again" />
      <p v-if="error" class="ph-error" role="alert" data-test="pw-error"><q-icon name="sym_o_error" size="20px" aria-hidden="true" /> {{ error }}</p>
      <div class="ph-actions">
        <q-btn unelevated color="primary" type="submit" :label="info.password ? 'Change password' : 'Set password'" :loading="busy" data-test="pw-save" />
        <span v-if="saved" class="ph-ok" role="status" data-test="pw-saved"><q-icon name="sym_o_check_circle" size="20px" aria-hidden="true" /> Saved</span>
      </div>
    </form>
  </div>
</template>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { setPassword, type SignInSettings } from '../../cloud'

const props = defineProps<{ info: SignInSettings; first?: boolean }>()
const emit = defineEmits<{ saved: [] }>()
const username = ref(props.info.username || '')
watch(() => props.info.username, (u) => { if (u) username.value = u })
const current = ref('')
const code = ref('')
const password = ref('')
const again = ref('')
const error = ref('')
const busy = ref(false)
const saved = ref(false)

async function save() {
  error.value = ''
  saved.value = false
  if (!username.value.trim()) { error.value = 'Choose a user name.'; return }
  if (password.value.length < 10) { error.value = 'Choose a password of at least 10 characters.'; return }
  if (password.value !== again.value) { error.value = 'The two passwords are not the same.'; return }
  busy.value = true
  try {
    await setPassword({ username: username.value, password: password.value, current: current.value || undefined, code: code.value || undefined })
    current.value = code.value = password.value = again.value = ''
    saved.value = true
    emit('saved')
  } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
</script>

<style scoped>
.ph-pw, .ph-stack { display: flex; flex-direction: column; gap: var(--ph-s3); }
.ph-pw p { margin: 0; }
.ph-note { display: flex; gap: var(--ph-s2); align-items: flex-start; padding: var(--ph-s3); border-radius: var(--hd-radius-card); background: var(--ph-surface-2, var(--ph-bg)); }
.ph-error { display: flex; gap: var(--ph-s2); align-items: flex-start; color: var(--ph-negative); }
.ph-actions { display: flex; align-items: center; gap: var(--ph-s4); }
.ph-ok { display: inline-flex; align-items: center; gap: var(--ph-s1); color: var(--ph-positive); }
</style>
