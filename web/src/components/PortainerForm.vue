<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Services: connect a Portainer of your own (its address and an access token). The server tries them before it keeps them, and
     seals the token; an empty token keeps the one stored. -->
<template>
  <form class="ph-pform" data-test="svc-form" @submit.prevent="save">
    <HdTextField v-model="url" label="Portainer address" type="url" autocomplete="url" placeholder="https://192.168.1.20:9443"
                 helper="The address you open Portainer at." data-test="svc-url" />
    <HdTextField v-model="token" label="Access token" type="password" autocomplete="off"
                 :helper="cfg.hasToken ? 'Leave empty to keep the current token.' : 'In Portainer, open My account, then Access tokens, and add a token.'" data-test="svc-token" />
    <HdCheckBox v-model="insecure" label="Accept Portainer's own certificate (self-signed)" data-test="svc-insecure" />
    <p v-if="!cfg.canKeepKeys" class="ph-pform__err" role="alert">This server cannot keep access tokens. Set PHECLOUD_PORTAINER_URL and PHECLOUD_PORTAINER_TOKEN instead.</p>
    <p v-if="error" class="ph-pform__err" role="alert" data-test="svc-form-error">{{ error }}</p>
    <div class="ph-pform__acts">
      <HdButton v-if="cancel" type="button" :disabled="busy" @click="emit('cancel')">Cancel</HdButton>
      <HdButton type="submit" variant="accent" :disabled="busy || !cfg.canKeepKeys" data-test="svc-connect">{{ busy ? 'Connecting…' : 'Connect' }}</HdButton>
    </div>
  </form>
</template>

<script setup lang="ts">
import { ref } from 'vue'
import { HdButton, HdCheckBox, HdTextField } from '@etesian-design/vue'
import { apiCall } from '../cloud'
import { toast } from '../toast'

export interface PortainerConfig { configured: boolean; fromEnv: boolean; url: string; insecure: boolean; hasToken: boolean; canKeepKeys: boolean }
const props = defineProps<{ cfg: PortainerConfig; cancel?: boolean }>()
const emit = defineEmits<{ saved: []; cancel: [] }>()
const url = ref(props.cfg.url || '')
const token = ref('')
const insecure = ref(props.cfg.insecure)
const busy = ref(false)
const error = ref('')

async function save() {
  error.value = ''
  if (!/^https?:\/\/\S+$/i.test(url.value.trim())) { error.value = 'Enter the address with http:// or https://, such as https://192.168.1.20:9443.'; return }
  if (!token.value.trim() && !props.cfg.hasToken) { error.value = 'Enter an access token.'; return }
  busy.value = true
  try {
    await apiCall('POST', '/phe/services/config', { url: url.value.trim(), token: token.value.trim(), insecure: insecure.value })
    token.value = ''
    toast('Portainer connected')
    emit('saved')
  } catch (e) { error.value = (e as Error).message }
  finally { busy.value = false }
}
</script>

<style scoped>
.ph-pform { display: flex; flex-direction: column; gap: var(--ph-s3); max-width: 520px; margin-top: var(--ph-s4); }
.ph-pform__acts { display: flex; gap: var(--ph-s2); }
.ph-pform__err { color: var(--ph-negative); margin: 0; }
</style>
