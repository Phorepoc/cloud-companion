<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- The AI workspace in the Overview, under its windows (docs/agents.md): the newest question with its answers, what is in the workspace,
     the field that asks its agents, and who reads all that. The whole conversation is in Chats. A window's words are read from its page
     here, when a question is asked, and sent with it. -->
<template>
  <HdStatusState v-if="missing" icon="lock" title="Not open to this device" :text="missing" data-test="ai-missing" />
  <XAiPage v-else v-model:text="text" :things="things" :placeholder="within.length ? 'Write to ' + names : 'Drag an agent here first'" :disabled="!within.length" :busy="sending" :note="note"
           data-test="ai-space" @out="out" @send="send">
    <p v-if="error" class="ph-aisp__err" role="alert" data-test="ai-space-error">{{ error }}</p>
    <div v-if="chat && turn.length" ref="talk" class="x-ai__talk" aria-live="polite" data-test="ai-talk" @scroll="onScroll">
      <template v-for="(m, i) in turn" :key="m.id">
        <p v-if="m.role === 'user'" class="x-ai__me" data-test="ai-asked"><LinkedText :text="m.body" /></p>
        <div v-else class="x-ai__it" data-test="ai-answer" :data-state="m.state || 'done'" :aria-busy="m.state === 'writing'">
          <HdAvatar :name="nameOf(m.sender)" :src="agentOf(m.sender)?.picture" :size="32" />
          <div class="x-ai__say">
            <b>{{ nameOf(m.sender) }}</b>
            <AgentText v-if="m.body" :text="m.body" />
            <span v-else-if="m.state === 'writing'" class="ph-aisp__wait" role="status"><HdBusyIndicator :size="18" label="" />Writing…</span>
            <p v-if="m.buttons?.length && !may('calendar', 'change')" class="ph-aisp__state" data-test="ai-button-why">{{ CALENDAR_READ_ONLY }}</p>
            <p v-if="m.error || m.state && m.state !== 'writing'" class="ph-aisp__state">{{ m.error || (m.state === 'stopped' ? 'Stopped' : 'No answer') }}</p>
            <div v-if="m.buttons?.length || i === turn.length - 1" class="x-ai__do">
              <HdButton v-for="b in m.buttons" :key="b.button" size="small" variant="accent" icon="calendar" data-test="ai-button" :disabled="!may('calendar', 'change')" @click="openPrepared(b)">{{ b.label }}</HdButton>
              <template v-if="i === turn.length - 1">
                <HdButton v-if="busy" size="small" variant="dark" data-test="ai-stop" @click="run('stop')">Stop</HdButton>
                <HdButton size="small" variant="dark" data-test="ai-open-chats" @click="openChats">Open in Chats</HdButton>
              </template>
            </div>
          </div>
        </div>
      </template>
      <div v-if="turn.length === 1" class="x-ai__do"><HdButton size="small" variant="dark" data-test="ai-open-chats" @click="openChats">Open in Chats</HdButton></div>
      <div v-if="chat.state === 'paused'" class="ph-aisp__paused" role="status" data-test="ai-paused">
        <span>The agents wait for you. Still to speak: {{ (chat.next || []).map(nameOf).join(', ') }}.</span>
        <HdButton size="small" variant="accent" @click="run('goon')">Go on</HdButton><HdButton size="small" variant="dark" @click="run('stop')">End</HdButton>
      </div>
    </div>
  </XAiPage>
</template>

<script setup lang="ts">
import { computed, inject, nextTick, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { HdAvatar, HdBusyIndicator, HdButton, HdStatusState } from '@etesian-design/vue'
import { SHELL, XAiPage, type AiPageThing } from '@etesian-design/shell'
import AgentText from '../components/AgentText'
import { LinkedText } from '../links'
import { CALENDAR_READ_ONLY, may } from '../access'
import { act, agentOf, agents, closeThread, openThread, type Thread } from '../agents'
import { sections } from '../nav'
import type { AgentButton, WorkspaceItem } from '../proto'
import { ask, isPicture, missing, prepared, readWindows, spaceChat, takeOut, wantedChat, within } from '../workspace'

/** opens an app outside this workspace, so that what is opened from here is not something the agents read next */
const emit = defineEmits<{ open: [app: string] }>()
const shell = inject(SHELL)!
const chat = spaceChat
const text = ref(''), error = ref(''), sending = ref(false)
const busy = computed(() => !!chat.value?.state && chat.value.state !== 'paused')
const nameOf = (id?: string) => chat.value?.members.find((m) => m.id === id)?.name || 'Agent'
const list = (l: string[]) => (l.length < 2 ? l.join('') : l.slice(0, -1).join(', ') + ' and ' + l[l.length - 1])
const names = computed(() => list(within.value.map((a) => a.name)))

// ---- what is in it ----
const section = (id: string) => { const s = sections.find((x) => x.id === id)!; return { icon: s.glyph, color: s.color } }
const LOOK: Record<WorkspaceItem['kind'], { icon: string; color: string }> = {
  event: section('calendar'), mail: section('mail'), file: section('files'), post: section('feeds'), chat: section('chats'), text: { icon: 'edit', color: '#8C9199' },
}
const DOES: Record<string, string> = { calendar: 'Reads events, prepares new ones' }
const things = computed<AiPageThing[]>(() => [
  ...within.value.map((a) => ({ id: 'agent ' + a.id, title: a.name, note: 'Agent', person: true, src: a.picture })),
  ...agents.workspace.apps.map((a) => ({ id: 'app ' + a.app, title: a.title, note: DOES[a.app] ?? a.reads, ...section(a.app) })),
  ...agents.workspace.items.map((i) => ({ id: 'item ' + i.item, title: i.name, note: i.problem ?? (i.source || (i.kind === 'text' ? 'Text' : '')), problem: !!i.problem, ...LOOK[i.kind] })),
])
const windows = computed(() => shell.wm.recent.value.map((w) => ({ id: w.id, name: sections.find((s) => s.id === w.id)?.label ?? w.id })))
const note = computed(() => {
  const l = within.value
  if (!l.length) return 'No agent works here yet. Drag one here from Events, or drop Chats here to choose.'
  const out = [`${l.length > 1 ? 'They' : l[0].name} can read ${windows.value.length ? 'the windows above and ' : ''}what is listed here, nothing else.`]
  const there = l.filter((a) => a.where)
  if (there.length) out.push(there.map((a, i) => `${a.name} ${i ? '' : 'runs '}${a.where === 'On this server' ? 'on this server' : 'at ' + a.where}`).join(', ') + '.')
  for (const a of l) if (!a.where) out.push(`${a.name}'s service is not connected.`)
  for (const w of windows.value) if (isPicture(w.id)) out.push(`${w.name} shows a picture, which can't be read.`)
  return out.join(' ')
})
async function tried(f: () => Promise<unknown>) { error.value = ''; try { await f(); return true } catch (e) { error.value = (e as Error).message; return false } }
function out(id: string) {
  const [kind, ref] = [id.slice(0, id.indexOf(' ')), id.slice(id.indexOf(' ') + 1)]
  void tried(() => takeOut(kind === 'agent' ? { agents: [ref] } : kind === 'app' ? { apps: [ref] } : { items: [Number(ref)] }))
}

// ---- asking, and the newest answers ----
async function send() {
  const t = text.value
  if (!t.trim() || sending.value) return
  sending.value = true
  atEnd = true
  try { if (await tried(() => ask(t, readWindows(windows.value))) && text.value === t) text.value = '' } finally { sending.value = false }
}
const run = (op: 'stop' | 'goon') => tried(() => act(chat.value!.id, op))
const thread = shallowRef<Thread | null>(null)
watch([() => chat.value?.id, () => thread.value?.deleted], ([id]) => {
  if (thread.value && (thread.value.id !== id || thread.value.deleted)) { closeThread(thread.value); thread.value = null }
  if (id && !thread.value) thread.value = openThread(id)
}, { immediate: true })
/** the newest question, and what was answered to it */
const turn = computed(() => {
  const l = (thread.value?.messages ?? []).filter((m) => m.role !== 'note')
  let from = l.length - 1
  while (from > 0 && l[from].role !== 'user') from--
  return from < 0 ? [] : l.slice(from)
})
function openPrepared(b: AgentButton) { prepared.value = { ...b.event }; emit('open', b.app) }
function openChats() { wantedChat.value = chat.value!.id; emit('open', 'chats') }

const talk = ref<HTMLElement | null>(null)
let atEnd = true
function onScroll() { const el = talk.value; if (el) atEnd = el.scrollHeight - el.scrollTop - el.clientHeight < 40 }
watch(() => [turn.value.length, turn.value[turn.value.length - 1]?.body.length, turn.value[turn.value.length - 1]?.state, chat.value?.state], () => nextTick(() => { const el = talk.value; if (el && atEnd) el.scrollTop = el.scrollHeight }))
// it is read once it is seen here
watch(() => [thread.value?.loaded, chat.value?.unread], () => { if (!document.hidden && thread.value?.loaded && chat.value?.unread) void act(chat.value.id, 'read').catch(() => { /* the next one tries again */ }) }, { immediate: true })
onBeforeUnmount(() => { if (thread.value) closeThread(thread.value) })
</script>

<style scoped>
.ph-aisp__err { margin: 0 0 12px; color: var(--hd-color-palette-warning); }
.ph-aisp__wait { display: inline-flex; align-items: center; gap: 8px; margin: 4px 0 12px; color: var(--hd-c-fg-secondary); }
.ph-aisp__state { color: var(--hd-c-fg-secondary); }
.ph-aisp__paused { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; }
.ph-aisp__paused > span { flex: 1 1 200px; }
.x-ai__say :deep(.ph-said) { margin: 4px 0 12px; line-height: 1.4; }
.x-ai__say :deep(.ph-said p) { margin: 0; }
</style>
