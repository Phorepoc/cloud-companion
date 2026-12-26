<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<!-- A conversation with an agent, or with several (docs/agents.md): the same screen as with a person. An answer grows as it is written, on
     every open browser at once; lines show from where on an agent remembers. -->
<template>
  <div class="ph-chats__thread" data-test="thread">
    <header class="ph-detail-head">
      <HdAvatar :name="chat?.name || ' '" :src="chat && pictureOf(chat)" :size="43" />
      <div class="ph-detail-head__text">
        <b data-test="agent-title">{{ chat?.name }}</b>
        <span data-test="agent-where">{{ under }}</span>
      </div>
      <q-btn v-if="chat" flat round icon="sym_o_more_vert" aria-label="More" data-test="agent-menu">
        <q-menu auto-close>
          <q-list style="min-width: 240px">
            <q-item v-if="group || mine.manage" clickable data-test="agent-edit" @click="editing = true"><q-item-section>{{ group ? 'Name and agents' : 'Edit agent' }}</q-item-section></q-item>
            <q-item clickable :disable="busy" data-test="agent-compact" @click="run('compact')"><q-item-section>Compact<q-item-label caption>Sums up the older messages for {{ group ? 'the agents' : 'the agent' }}</q-item-label></q-item-section></q-item>
            <q-item clickable :disable="busy" data-test="agent-clear" @click="asking = 'clear'"><q-item-section>Clear<q-item-label caption>{{ group ? 'The agents forget' : 'The agent forgets' }}, you keep the messages</q-item-label></q-item-section></q-item>
            <q-item clickable data-test="agent-archive" @click="archive"><q-item-section>{{ chat.archived ? 'Take out of the archive' : 'Archive' }}</q-item-section></q-item>
            <q-item clickable data-test="agent-delete" @click="asking = 'delete'"><q-item-section class="text-negative">Delete conversation</q-item-section></q-item>
          </q-list>
        </q-menu>
      </q-btn>
    </header>

    <ul ref="list" class="ph-msgs ph-scroll" aria-live="polite" aria-relevant="additions" :aria-busy="busy" @scroll.passive="onScroll">
      <li v-if="thread.more" class="ph-agent__line"><q-btn flat no-caps label="Show earlier messages" :loading="reading" data-test="agent-older" @click="showOlder" /></li>
      <template v-for="(m, i) in thread.messages" :key="m.id">
        <li v-if="m.role === 'note'" class="ph-agent__line" data-test="agent-note"><span>{{ m.body }}</span></li>
        <li v-else :class="m.role === 'user' ? 'ph-out' : 'ph-in'" data-test="msg" :data-state="m.state || 'done'" :aria-busy="m.state === 'writing'">
          <span v-if="group && m.role === 'agent' && !(i && thread.messages[i - 1].role === 'agent' && thread.messages[i - 1].sender === m.sender)" class="ph-agent__who">
            <HdAvatar :name="nameOf(m.sender)" :src="agentOf(m.sender)?.picture" :size="24" />{{ nameOf(m.sender) }}
          </span>
          <span v-if="m.body || m.state === 'writing'" class="ph-bubble" :class="{ 'is-said': m.role === 'agent' }">
            <LinkedText v-if="m.role === 'user'" :text="m.body" />
            <AgentText v-else-if="m.body" :text="m.body" />
            <span v-else class="ph-agent__wait" role="status"><HdBusyIndicator :size="18" label="" />{{ doing }}</span>
            <span v-if="m.state !== 'writing'" class="ph-stamp">{{ when(m.ts) }}<template v-if="m.role === 'user' && m.sender"> · from {{ m.sender }}</template></span>
          </span>
          <span v-if="m.state && m.state !== 'writing' || m.error" class="ph-state" :class="{ 'is-failed': m.state === 'failed' || m.state === 'full' }" data-test="msg-status">{{ statusText(m) }}</span>
          <span v-if="canRetry(m, i)" class="ph-agent__acts">
            <template v-if="m.state === 'full'">
              <q-btn flat no-caps label="Compact" data-test="agent-full-compact" @click="run('compact')" />
              <q-btn flat no-caps label="Clear" data-test="agent-full-clear" @click="asking = 'clear'" />
            </template>
            <q-btn flat no-caps color="primary" label="Try again" data-test="agent-retry" @click="run('retry', { message: m.id })" />
          </span>
        </li>
        <li v-for="p in linesAfter(m.id, thread.messages[i + 1]?.id)" :key="'p' + p.kind + p.upto + (p.agent || '')" class="ph-agent__line" :class="'is-' + p.kind" :data-test="'agent-line-' + p.kind"><span>{{ lineText(p) }}</span></li>
      </template>
      <li v-if="thread.loaded && !thread.messages.length" class="ph-agent__line" data-test="agent-empty"><span>{{ hello }}</span></li>
    </ul>

    <div v-if="error || thread.error" class="ph-banner is-error ph-agent__bar" role="alert" data-test="agent-error"><q-icon name="sym_o_error" aria-hidden="true" /><span>{{ error || thread.error }}</span></div>
    <div v-if="chat?.state === 'paused'" class="ph-banner ph-agent__bar" role="status" data-test="agent-paused">
      <q-icon name="sym_o_pause_circle" aria-hidden="true" /><span>The agents wait for you. Still to speak: {{ (chat.next || []).map(nameOf).join(', ') }}.</span>
      <q-btn flat no-caps label="End" data-test="agent-end" @click="run('stop')" /><q-btn flat no-caps color="primary" label="Go on" data-test="agent-goon" @click="run('goon')" />
    </div>
    <div v-if="calls.length" class="ph-agent__names" role="group" aria-label="Agents in this group">
      <q-btn v-for="n in calls" :key="n" flat no-caps :label="'@' + n" data-test="agent-call" @click="call(n)" />
    </div>
    <ChatComposer ref="composer" v-model="text" test="agent" :sending="sending" :disable="!chat || !present.length" :stop="busy && !(group && text.trim())" @send="send" @stop="run('stop')" @back="emit('back')" />

    <AgentDialog v-if="chat && !group && mine.manage" v-model="editing" :agent="agentOf(chat.members[0]?.id)" />
    <GroupDialog v-if="chat && group" v-model="editing" :chat="chat" />
    <q-dialog :model-value="!!asking" @update:model-value="(v: boolean) => { if (!v) asking = '' }">
      <q-card class="ph-agent__dialog" data-test="agent-confirm">
        <q-card-section v-if="asking === 'clear'"><h2>Clear?</h2><p>{{ group ? 'The agents forget' : `${chat?.name} forgets` }} what was said here so far. You can still read the messages, above a line.</p></q-card-section>
        <q-card-section v-else><h2>Delete this conversation?</h2><p>Its messages are deleted, also on your other devices. {{ group ? 'The agents stay.' : `${chat?.name} stays, and starts anew when you write again.` }}</p></q-card-section>
        <q-card-actions align="right">
          <q-btn flat label="Cancel" @click="asking = ''" />
          <q-btn unelevated :color="asking === 'delete' ? 'negative' : 'primary'" :label="asking === 'delete' ? 'Delete' : 'Clear'" data-test="agent-confirm-ok" @click="confirmed" />
        </q-card-actions>
      </q-card>
    </q-dialog>
  </div>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { HdAvatar, HdBusyIndicator } from '@etesian-design/vue'
import AgentText from './AgentText'
import AgentDialog from './AgentDialog.vue'
import ChatComposer from './ChatComposer.vue'
import GroupDialog from './GroupDialog.vue'
import { mine } from '../access'
import { act, agentOf, agents, closeThread, deleteChat, older, openThread, pictureOf } from '../agents'
import { LinkedText } from '../links'
import { toast } from '../toast'
import type { AgentChat, AgentMessage } from '../proto'

const props = defineProps<{ id: number }>() // one instance is one conversation: the page gives it a key
const emit = defineEmits<{ back: []; gone: [] }>()

const thread = openThread(props.id)
const chat = computed(() => agents.chats.find((c) => c.id === props.id))
const group = computed(() => chat.value?.kind === 'group')
const present = computed(() => (chat.value?.members || []).filter((m) => !m.gone))
const nameOf = (id?: string) => chat.value?.members.find((m) => m.id === id)?.name || 'Agent'
const text = ref('')
const error = ref('')
const sending = ref(false)
const reading = ref(false)
const editing = ref(false)
const asking = ref<'' | 'clear' | 'delete'>('')
const composer = ref<InstanceType<typeof ChatComposer> | null>(null)
const busy = computed(() => !!chat.value?.state && chat.value.state !== 'paused')

const under = computed(() => {
  const c = chat.value
  if (!c) return ''
  const where = c.where.length ? c.where.join(', ') : 'Its service is not connected'
  return group.value ? `${present.value.map((m) => m.name).join(', ') || 'No agents'} · ${where}` : where
})
const doing = computed(() => {
  const who = group.value ? nameOf(chat.value?.speaker) : ''
  if (chat.value?.state === 'compacting') return who ? `Summing up for ${who}…` : 'Summing up the older messages…'
  if (chat.value?.state === 'waiting') return 'Waiting for other answers to end…'
  return who ? `${who} is writing…` : 'Writing…'
})
const hello = computed(() => {
  const place = chat.value?.where.length === 1 && chat.value.where[0] === 'On this server' ? 'What you write stays on this server.' : `What you write goes to ${chat.value?.where.join(' and ') || 'its service'}.`
  return group.value ? `Name an agent with @ to ask that one; when you name nobody, each is asked in turn. ${place}` : place
})
const when = (t: number) => new Date(t * 1000).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })
const statusText = (m: AgentMessage) => m.error || (m.state === 'stopped' ? 'Stopped' : 'No answer')
/** an answer can be tried again as long as nothing was written to the agents after it */
const canRetry = (m: AgentMessage, i: number) => !busy.value && m.role === 'agent' && !!m.state && m.state !== 'writing'
  && present.value.some((p) => p.id === m.sender) && !thread.messages.slice(i + 1).some((x) => x.role === 'user')

type Point = NonNullable<AgentChat['points']>[number]
const linesAfter = (id: number, next?: number) => (chat.value?.points || []).filter((p) => p.upto >= id && (next === undefined || p.upto < next))
const lineText = (p: Point) => p.kind === 'clear' ? (group.value ? 'Forgotten up to here' : `${chat.value?.name} has forgotten what is above`)
  : group.value ? `Summed up to here for ${nameOf(p.agent)}` : 'Summed up to here'

// "@" and the beginning of a name offers the names
const calling = computed(() => /(?:^|\s)@([^\n@]{0,40})$/.exec(text.value))
const calls = computed(() => {
  const c = calling.value
  return group.value && c ? present.value.map((m) => m.name).filter((n) => n.toLowerCase().startsWith(c[1].toLowerCase()) && n.length !== c[1].length) : []
})
function call(name: string) {
  const c = calling.value
  if (c) text.value = text.value.slice(0, text.value.length - c[1].length) + name + ' '
  composer.value?.focus()
}

async function run(op: Parameters<typeof act>[1], body: Record<string, unknown> = {}) {
  error.value = ''
  try { await act(props.id, op, body); return true } catch (e) { error.value = (e as Error).message; return false }
}
async function send() {
  const t = text.value
  if (!t.trim() || sending.value || (busy.value && !group.value)) return
  sending.value = true
  atEnd = true
  try { if (await run('send', { text: t }) && text.value === t) text.value = '' } finally { sending.value = false }
}
async function archive() {
  const on = !chat.value?.archived
  if (await run('archive', { on })) { toast(on ? 'Archived' : 'Taken out of the archive', on ? { undo: () => void act(props.id, 'archive', { on: false }) } : {}); if (on) emit('gone') }
}
async function confirmed() {
  const what = asking.value
  asking.value = ''
  if (what === 'clear') { await run('clear'); return }
  try { await deleteChat(props.id) } catch (e) { error.value = (e as Error).message }
}
watch(() => thread.deleted, (d) => { if (d) emit('gone') })

// ---- the newest in view: on opening, and as an answer grows while the reader is at the end ----
const list = ref<HTMLElement | null>(null)
let atEnd = true
function onScroll() { const el = list.value; if (el) atEnd = el.scrollHeight - el.scrollTop - el.clientHeight < 40 }
const toEnd = () => { const el = list.value; if (el && atEnd) el.scrollTop = el.scrollHeight }
watch(() => { const m = thread.messages; return [m.length, m[m.length - 1]?.body.length, m[m.length - 1]?.state, chat.value?.points?.length, chat.value?.state] }, () => nextTick(toEnd))
async function showOlder() {
  const el = list.value
  if (!el || reading.value) return
  reading.value = true
  const from = el.scrollHeight - el.scrollTop
  try { await older(thread); await nextTick(); el.scrollTop = el.scrollHeight - from } catch (e) { error.value = (e as Error).message } finally { reading.value = false }
}

// ---- read once it is seen ----
function seen() { if (!document.hidden && thread.loaded && chat.value?.unread) void act(props.id, 'read').catch(() => { /* the next message tries again */ }) }
watch(() => [thread.loaded, chat.value?.unread], seen)
onMounted(() => { document.addEventListener('visibilitychange', seen); seen() })
onBeforeUnmount(() => { document.removeEventListener('visibilitychange', seen); closeThread(thread) })
</script>

<style scoped src="../css/conversation.css"></style>
<style scoped>
.ph-msgs li.ph-agent__line { align-self: center; align-items: center; max-width: min(92%, 560px); text-align: center; font-size: var(--hd-font-size-small); color: var(--hd-c-fg-secondary); }
.ph-msgs li.is-clear, .ph-msgs li.is-compact { align-self: stretch; max-width: none; flex-direction: row; gap: 11px; padding: 6px 0; }
.ph-agent__line.is-clear::before, .ph-agent__line.is-clear::after, .ph-agent__line.is-compact::before, .ph-agent__line.is-compact::after { content: ''; flex: 1; border-top: 1px solid var(--hd-c-divider); }
.ph-agent__line.is-clear > span, .ph-agent__line.is-compact > span { max-width: 70%; }
.ph-agent__who { display: inline-flex; align-items: center; gap: 6px; margin-top: 4px; font: 700 var(--hd-font-size-small)/1.3 var(--hd-font-family-base); }
.ph-agent__wait { display: inline-flex; align-items: center; gap: 8px; color: var(--hd-c-fg-secondary); }
.ph-agent__acts { display: flex; flex-wrap: wrap; }
.ph-agent__acts .q-btn, .ph-agent__names .q-btn, .ph-agent__bar .q-btn, .ph-agent__line .q-btn { min-height: var(--ph-tap); }
.ph-agent__bar { flex: none; margin: 8px 11px; align-items: center !important; }
.ph-agent__bar > span { flex: 1; min-width: 0; }
.ph-agent__names { flex: none; display: flex; flex-wrap: wrap; gap: 4px; padding: 4px 11px; border-top: 1px solid var(--hd-c-divider); }
.ph-agent__dialog { width: min(94vw, 480px); }
.ph-bubble.is-said { white-space: normal; }
.ph-bubble :deep(.ph-said) { display: flex; flex-direction: column; gap: 8px; min-width: 0; }
.ph-bubble :deep(.ph-said p) { margin: 0; white-space: pre-wrap; }
.ph-bubble :deep(.ph-said__h), .ph-bubble :deep(.ph-said th) { font-weight: 700; }
.ph-bubble :deep(.ph-said__li) { display: flex; gap: 8px; }
.ph-bubble :deep(.ph-said__li + .ph-said__li) { margin-top: -4px; }
.ph-bubble :deep(.ph-said__li > :first-child) { flex: none; min-width: 1em; }
.ph-bubble :deep(.ph-said__li > :last-child) { min-width: 0; }
.ph-bubble :deep(.ph-said pre) { margin: 0; padding: 8px; overflow-x: auto; border-radius: 8px; background: var(--hd-c-pressed); font: 400 var(--hd-font-size-small)/1.4 var(--ph-font-mono); white-space: pre; }
.ph-bubble :deep(.ph-said code) { font-family: var(--ph-font-mono); font-size: .92em; }
.ph-bubble :deep(.ph-said hr) { width: 100%; margin: 0; border: 0; border-top: 1px solid var(--hd-c-divider); }
.ph-bubble :deep(.ph-said__table) { overflow-x: auto; }
.ph-bubble :deep(.ph-said table) { border-collapse: collapse; }
.ph-bubble :deep(.ph-said :is(th, td)) { padding: 4px 8px; border-bottom: 1px solid var(--hd-c-divider); text-align: left; vertical-align: top; }
</style>
