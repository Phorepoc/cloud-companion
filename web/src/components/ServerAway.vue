<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Says why a paired browser is not connected (cloud.ts `away`), once it has not been for a few seconds, and offers the way to
     the browser's own word on it: "Try again" asks the browser for the server itself (direct.ts), which shows the browser's
     certificate warning when the server's certificate is one it does not accept. Measured with a certificate accepted by
     hand and then renewed (web/test/certrenew.sh): the open page stays connected through the renewal and loses its server
     for good once nothing of the old connection is left (Caddy started again). -->
<template>
  <div v-if="shown" class="ph-away">
    <q-banner class="ph-note is-error" role="alert" data-test="away">
      <div class="ph-away__title" data-test="away-title">{{ said.title }}</div>
      <div class="ph-away__text" data-test="away-text">{{ said.text }}</div>
      <template #action>
        <q-btn flat no-caps label="Try again" data-test="away-retry" @click="again" />
      </template>
    </q-banner>
  </div>
</template>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { creds, state, connectNow } from '../cloud'
import { directUrl } from '../direct'

/** How long the app may be without its server before it says so: a restart for a backup is over sooner. */
const AFTER_MS = 6000
const shown = ref(false)
let timer: ReturnType<typeof setTimeout> | undefined
watch(() => !!creds.value && state.status !== 'online' && state.away !== '', (away) => {
  clearTimeout(timer)
  if (away) timer = setTimeout(() => { shown.value = true }, AFTER_MS)
  else shown.value = false
}, { immediate: true })
watch(() => state.status, (s) => { if (s === 'online') { clearTimeout(timer); shown.value = false } })
onBeforeUnmount(() => clearTimeout(timer))

// the device itself has no network: nothing to ask the browser about, and the saved copy of the app is all there is
const noNetwork = ref(!navigator.onLine)
const net = () => { noNetwork.value = !navigator.onLine }
window.addEventListener('online', net)
window.addEventListener('offline', net)
onBeforeUnmount(() => { window.removeEventListener('online', net); window.removeEventListener('offline', net) })

const said = computed(() => {
  if (noNetwork.value) return { title: 'This device has no network connection', text: 'Cloud Companion connects again when the network is back.' }
  if (state.away === 'error') return { title: 'Your server refused this browser', text: state.error }
  if (state.away === 'refused') return {
    title: 'Your server answers, but the live connection does not open',
    text: 'Something between this browser and your server stops it: a proxy that does not pass WebSockets, or a certificate of your server that the browser has not accepted. Select Try again to let the browser check.',
  }
  return {
    title: 'Can\u2019t reach your server',
    text: 'It may be off or restarting, or this device is on another network. If your server makes its own certificate and this browser was told to accept it, it may have a new one that the browser has to ask you about: select Try again.',
  }
})

// the browser itself is asked for the server: it opens the app when the server answers, and shows its own page when not
function again() {
  if (noNetwork.value) connectNow()
  else location.assign(directUrl(location))
}
</script>

<style scoped>
.ph-away { position: fixed; left: 50%; bottom: 72px; transform: translateX(-50%); width: min(560px, calc(100vw - 24px)); z-index: 5900; }
.ph-away__title { font-weight: 600; }
.ph-away__text { margin-top: 2px; }
</style>
