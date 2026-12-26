// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// The summary of the feeds that one of the owner's agents writes (docs/feeds.md, internal/news). The server makes it and says when it
// changed; this shows what is there.
import { computed, ref, watch } from 'vue'
import { may, mine } from '../access'
import { apiCall, follow, state } from '../cloud'
import type { FeedSummary } from '../proto'

const kept = ref<FeedSummary | null>(null)
/** This server makes one, and this device may see it. */
const offered = computed(() => state.features.includes('newssummary') && may('feeds') && may('ai'))
export const summary = computed(() => (offered.value ? kept.value : null))
/** This device chooses who makes it and when, and has one made now. */
export const canSetSummary = computed(() => offered.value && may('feeds', 'change'))

let ticket = 0
async function load() {
  const t = ++ticket
  if (!offered.value) { kept.value = null; return }
  try { const s = await apiCall('GET', '/phe/feeds/summary'); if (t === ticket) kept.value = s } catch { /* what was there stays; it is read again with the next change */ }
}

let following = false
export function followSummary() {
  if (following) return
  following = true
  watch(() => JSON.stringify([mine.access, state.features]), () => { void load() })
  follow('feeds', { on: (kind) => { if (kind === 'summary') void load() }, again: () => { void load() } })
}

/** Each throws a sentence that says why it did not work. */
async function send(method: string, path: string, body: object) {
  await apiCall(method, '/phe/feeds/summary' + path, body)
  await load()
}
export const setSummary = (s: { agent: string; hour: number | null; zone: string }) => send('PUT', '', s)
export const makeSummary = () => send('POST', '/make', {})
export const stopSummary = () => send('POST', '/stop', {})
