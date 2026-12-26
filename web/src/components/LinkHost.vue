<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Before an address from a message opens (links.ts): where it leads, and that nobody's name makes it safe. -->
<template>
  <q-dialog :model-value="!!asked" @update:model-value="(v: boolean) => { if (!v) asked = '' }">
    <!-- Escape ends the question alone, and not what is open behind it (the desktop's Overview) -->
    <q-card v-if="asked" class="ph-linkask" data-test="link-dialog" @keydown.esc.stop.prevent="asked = ''">
      <q-card-section>
        <h2>{{ reasons.length ? 'Be careful with this link' : 'Open this link?' }}</h2>
        <p class="ph-linkask__site" data-test="link-site">{{ site(asked) }}</p>
        <p class="ph-small ph-muted ph-linkask__all" data-test="link-address">{{ asked }}</p>
        <p v-for="r in reasons" :key="r.why" class="ph-linkask__why" data-test="link-why">{{ says(r) }}</p>
        <p>Links can be harmful, whoever sends them: people you know and agents can be tricked or hacked too. Open it only if you expected it and know this site.</p>
      </q-card-section>
      <q-card-actions align="right">
        <q-btn flat no-caps label="Copy the address" data-test="link-copy" @click="copy" />
        <q-btn flat no-caps autofocus label="Cancel" data-test="link-cancel" @click="asked = ''" />
        <q-btn unelevated no-caps color="primary" label="Open" type="a" :href="asked" target="_blank" rel="noopener noreferrer" data-test="link-open" @click="opened" />
      </q-card-actions>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { copyToClipboard } from 'quasar'
import { computed } from 'vue'
import { asked, site } from '../links'
import { suspect, type Reason } from '../suspect'
import { toast } from '../toast'

const reasons = computed(() => (asked.value ? suspect(asked.value) : []))
const says = (r: Reason) => (r.why === 'pretends' ? `It begins with “${r.name}”, but it does not lead there.`
  : r.why === 'letters' ? 'Its name has letters of another alphabet that look like Latin ones.'
  : r.why === 'number' ? 'It leads to a number and not to a name. Links to real sites hardly ever do.'
  : 'It leads to a device in your own network, such as your router.')

/** the browser follows the link itself; the question goes after that */
function opened() { setTimeout(() => { asked.value = '' }) }
async function copy() {
  const a = asked.value
  asked.value = ''
  try { await copyToClipboard(a); toast('Address copied') } catch { toast('The browser did not allow copying') }
}
</script>

<style scoped>
.ph-linkask { width: min(92vw, 460px); }
.ph-linkask h2 { margin-bottom: var(--ph-s2); }
.ph-linkask p { overflow-wrap: anywhere; }
.ph-linkask__site { margin: 0; font-weight: 700; }
.ph-linkask__why { color: var(--ph-negative); font-weight: 600; }
.ph-linkask__all { max-height: 8em; overflow-y: auto; }
</style>
