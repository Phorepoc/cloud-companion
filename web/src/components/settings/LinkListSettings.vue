<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- Settings → Security: the lists of harmful sites that the question before a link looks in (docs/links.md), on or off for all devices. -->
<template>
  <section v-if="info || error" class="ph-card ph-section" aria-labelledby="set-links" data-test="link-lists">
    <h2 id="set-links" class="ph-set-title">Links that may be harmful</h2>
    <HdListItem v-if="info" title="Look links up in lists of harmful sites" subtitle="Your server fetches the lists twice a day and looks in them itself. No link leaves it.">
      <template #trailing><HdSwitch :model-value="info.on" aria-label="Look links up in lists of harmful sites" :disabled="busy" data-test="link-lists-on" @update:model-value="set" /></template>
    </HdListItem>
    <template v-if="info?.on">
      <p v-for="l in info.lists" :key="l.name" class="ph-linklist" data-test="link-list">
        <a :href="l.home" target="_blank" rel="noopener noreferrer">{{ l.name }}</a><br>
        <span class="ph-muted ph-small">{{ l.ts ? `${l.sites.toLocaleString()} ${l.sites === 1 ? 'site' : 'sites'}, checked ${when(l.ts)}` : 'It is fetched soon.' }} {{ l.error }}</span>
      </p>
    </template>
    <p v-if="error" class="ph-error" role="alert"><q-icon name="sym_o_error" size="20px" aria-hidden="true" /> {{ error }}</p>
  </section>
</template>

<script setup lang="ts">
import { onMounted, ref } from 'vue'
import { HdListItem, HdSwitch } from '@etesian-design/vue'
import { apiCall, state } from '../../cloud'

interface Info { on: boolean; lists: { name: string; home: string; sites: number; ts?: number; error?: string }[] }
const info = ref<Info | null>(null), busy = ref(false), error = ref('')
const when = (ts: number) => new Date(ts * 1000).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
async function call(method: string, body?: object) {
  busy.value = true; error.value = ''
  try { info.value = await apiCall(method, '/phe/linkcheck', body) } catch (e) { error.value = (e as Error).message } finally { busy.value = false }
}
const set = (on: boolean) => call('PUT', { on })
onMounted(() => { if (state.features.includes('linkcheck')) void call('GET') })
</script>

<style scoped>
.ph-linklist { margin: var(--ph-s2) 0 0; padding-inline: 11px; } /* in line with the row above */
</style>
