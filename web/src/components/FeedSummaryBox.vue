<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- What an agent wrote about the feeds (docs/feeds.md), above the posts as in Glance: a few points, each with the stories it is from. It is
     there from when the owner chose an agent. Each story opens in the reader. -->
<template>
  <section v-if="summary?.agent" class="ph-fsum" aria-labelledby="ph-fsum-h" :aria-busy="summary.busy" data-test="feed-summary">
    <header class="ph-fsum__head">
      <h2 id="ph-fsum-h">Summary</h2>
      <q-btn v-if="canSetSummary" flat no-caps color="primary" :label="summary.busy ? 'Stop' : summary.error ? 'Try again' : made ? 'Summarise again' : 'Summarise'" :loading="sending" data-test="feed-summary-do" @click="act" />
    </header>
    <p v-if="fail || summary.error" class="ph-fsum__error" role="alert" data-test="feed-summary-error"><q-icon name="sym_o_error" size="18px" aria-hidden="true" />{{ fail || summary.error }}</p>
    <p v-else-if="summary.busy" class="ph-fsum__note" role="status" data-test="feed-summary-busy">{{ name }} is reading the news…</p>
    <p v-else-if="!made" class="ph-fsum__note">{{ name }} can sum up the newest stories of your feeds.</p>
    <template v-if="made">
      <ul class="ph-fsum__points">
        <li v-for="(p, i) in made.points" :key="i" data-test="feed-summary-point">
          {{ p.text }}
          <span class="ph-fsum__from">
            <template v-for="s in p.stories" :key="s.id">
              <button v-if="there(s.id)" type="button" :aria-label="`${s.title}, ${s.source}`" data-test="feed-summary-story" @click="emit('open', s.id)">{{ s.source || s.title }}</button>
              <span v-else>{{ s.source || s.title }}</span>
            </template>
          </span>
        </li>
      </ul>
      <p class="ph-fsum__note" data-test="feed-summary-by">{{ made.agent }} · {{ when }}</p>
    </template>
  </section>
</template>

<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { agents, followAgents } from '../agents'
import { posts } from '../desktop/feeds'
import { canSetSummary, makeSummary, stopSummary, summary } from '../desktop/summary'

const emit = defineEmits<{ open: [post: string] }>()
const made = computed(() => summary.value?.summary)
const name = computed(() => agents.list.find((a) => a.id === summary.value?.agent)?.name || 'Your agent')
const when = computed(() => new Date((made.value?.ts ?? 0) * 1000).toLocaleString(undefined, { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' }))
/** A story can have left its feed since. */
const there = (id: string) => posts.value.some((p) => p.id === id)

const sending = ref(false), fail = ref('')
async function act() {
  sending.value = true; fail.value = ''
  try { await (summary.value?.busy ? stopSummary() : makeSummary()) } catch (e) { fail.value = (e as Error).message } finally { sending.value = false }
}
onMounted(followAgents)
</script>

<style scoped>
.ph-fsum { margin: 0 12px; padding: 4px 0 12px; border-bottom: 1px solid var(--hd-c-divider); color: var(--hd-c-fg); }
.ph-fsum__head { display: flex; align-items: center; justify-content: space-between; min-height: 48px; }
.ph-fsum__head h2 { margin: 0; font: var(--hd-font-weight-light) 1.375rem/1.1 var(--hd-font-family-light); }
.ph-fsum__head .q-btn { min-height: var(--ph-tap); margin-right: -12px; }
.ph-fsum p { margin: 0; }
.ph-fsum__note { color: var(--hd-c-fg-secondary); font-size: var(--ph-text-small); }
.ph-fsum__error { display: flex; align-items: center; gap: 6px; padding-bottom: 8px; font-size: var(--ph-text-small); }
.ph-fsum__error .q-icon { color: var(--ph-negative); }
.ph-fsum__points { margin: 4px 0; padding: 0; list-style: none; max-width: 760px; }
.ph-fsum__points li { padding: 6px 0 0; line-height: 1.4; }
.ph-fsum__from { display: flex; flex-wrap: wrap; gap: 0 8px; margin: 0 -8px; color: var(--hd-c-fg-secondary); font-size: var(--ph-text-small); }
.ph-fsum__from > * { display: inline-flex; align-items: center; min-width: var(--ph-tap); min-height: var(--ph-tap); padding: 0 8px; }
.ph-fsum__from button { border: 0; background: none; color: inherit; font: inherit; text-decoration: underline; text-underline-offset: 3px; cursor: pointer; }
</style>
