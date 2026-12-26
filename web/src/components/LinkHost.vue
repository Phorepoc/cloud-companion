<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Before an address from a message opens (links.ts): where it leads, and that nobody's name makes it safe. -->
<template>
  <q-dialog :model-value="!!asked" @update:model-value="(v: boolean) => { if (!v) asked = '' }">
    <!-- Escape ends the question alone, and not what is open behind it (the desktop's Overview) -->
    <q-card v-if="asked" class="ph-linkask" data-test="link-dialog" @keydown.esc.stop.prevent="asked = ''">
      <q-card-section>
        <h2>{{ listed.length ? 'This link may be harmful' : reasons.length ? 'Be careful with this link' : 'Open this link?' }}</h2>
        <p class="ph-linkask__site" data-test="link-site">{{ site(asked) }}</p>
        <p class="ph-small ph-muted ph-linkask__all" data-test="link-address">{{ asked }}</p>
        <p v-if="listed.length" class="ph-linkask__why" role="alert" data-test="link-listed">This site is on a list of harmful sites: {{ listed.join(' and ') }}.</p>
        <p v-for="r in reasons" :key="r.why" class="ph-linkask__why" data-test="link-why">{{ says(r) }}</p>
        <p v-if="look" class="ph-small ph-muted" role="status" data-test="link-look">{{ look }}</p>
        <p>Links can be harmful, whoever sends them: people you know and agents can be tricked or hacked too. Open it only if you expected it and know this site.</p>
      </q-card-section>
      <q-card-actions align="right">
        <q-btn flat no-caps label="Copy the address" data-test="link-copy" @click="copy" />
        <q-btn flat no-caps autofocus label="Cancel" data-test="link-cancel" @click="asked = ''" />
        <q-btn :unelevated="!listed.length" :flat="!!listed.length" no-caps :color="listed.length ? 'negative' : 'primary'" :label="listed.length ? 'Open anyway' : 'Open'" type="a" :href="asked" target="_blank" rel="noopener noreferrer" data-test="link-open" @click="opened" />
      </q-card-actions>
    </q-card>
  </q-dialog>
</template>

<script setup lang="ts">
import { copyToClipboard } from 'quasar'
import { computed, ref, watch } from 'vue'
import { apiCall, state } from '../cloud'
import { asked, site } from '../links'
import { suspect, type Reason } from '../suspect'
import { toast } from '../toast'

const reasons = computed(() => (asked.value ? suspect(asked.value) : []))
const says = (r: Reason) => (r.why === 'pretends' ? `It begins with “${r.name}”, but it does not lead there.`
  : r.why === 'letters' ? 'Its name has letters of another alphabet that look like Latin ones.'
  : r.why === 'number' ? 'It leads to a number and not to a name. Links to real sites hardly ever do.'
  : 'It leads to a device in your own network, such as your router.')

// The server has lists of harmful sites (docs/links.md) and is told the site's name, not the address. The question is there before the
// answer, and without one it stays as it is.
const listed = ref<string[]>([]), look = ref('')
watch(asked, async (a) => {
  listed.value = []; look.value = ''
  if (!a || !state.features.includes('linkcheck')) return
  look.value = 'Looking for this site in the lists of harmful sites…'
  let says = 'The lists of harmful sites could not be asked.'
  try {
    const j = await Promise.race([apiCall('POST', '/phe/linkcheck/check', { site: new URL(a).hostname }), new Promise<never>((_, no) => { setTimeout(() => no(new Error('late')), 5000) })])
    if (asked.value !== a) return
    listed.value = j.ready ? j.lists : []
    says = !j.ready || j.lists.length ? '' : 'This site is not on the lists of harmful sites. New ones can be missing there.'
  } catch { /* says so */ }
  if (asked.value === a) look.value = says
})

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
