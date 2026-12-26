<!-- Copyright The Phorepoc Authors
     SPDX-License-Identifier: AGPL-3.0-only -->
<template>
  <q-page class="ph-chats" :style-fn="fillPage">
    <SplitView :detail="!!current || !!agentChat" list-label="Conversations" detail-label="Messages">
      <template #list>
        <div class="ph-chats__head">
          <HdPageHeader :level="2" title="Chats" :subtitle="subtitle" colored accent="#09A7CC" />
          <q-btn v-if="canStart" flat round text-color="white" icon="sym_o_edit_square" aria-label="New message" data-test="new-chat" @click="startNew" />
        </div>
        <div v-if="rows.length > 4 || showSearch || q" class="ph-list-search"><HdSearchField v-model="q" placeholder="Search chats" label="Search chats" /></div>
        <div class="ph-scroll ph-chats__list">
          <div v-if="error" class="ph-banner is-error ph-chats__note" role="alert" data-test="chat-error"><q-icon name="sym_o_error" aria-hidden="true" /><span>{{ error }}</span></div>
          <p v-if="loaded && !devices.length && !agents.chats.length" class="ph-banner ph-chats__note" role="note" data-test="no-sms-devices">
            <q-icon name="sym_o_info" aria-hidden="true" /><span v-if="texts">Text messages (SMS) from your own phones show here: each phone syncs its own{{ canSend ? ', and a message you send goes out through the phone you pick' : '' }}.
              No phone is sharing its text messages yet. Pair a phone that has the Cloud Companion app, and its messages will appear here.</span><span v-else>Your agents show here. They are added in Settings, AI, on a device that can manage Cloud Companion.</span>
          </p>
          <HdEmptyState v-if="loaded && devices.length && !convs.length && !agents.chats.length" :text="'No messages yet. Text messages from your phones show here' + (canSend ? '; a message you send goes out through the phone you pick.' : '.')" data-test="no-convs" />
          <ul class="ph-rows">
            <li v-if="archived" class="ph-chats__shelf"><q-btn flat no-caps icon="sym_o_arrow_back" label="All chats" data-test="archive-close" @click="archived = false" /><b>Archived</b></li>
            <li v-for="{ c, a } in shown" :key="c ? c.key : 'agent-' + a!.id">
              <button v-if="a" type="button" class="ph-row2" :class="{ 'is-selected': agentChat === a.id, 'is-unread': a.unread }" :aria-current="agentChat === a.id || undefined" data-test="agent-conv" @click="openAgent(a.id)">
                <HdAvatar :name="a.name" :src="pictureOf(a)" :size="43" />
                <span class="ph-row2__text">
                  <span class="ph-row2__top"><span class="ph-row2__title">{{ a.name }}</span><span v-if="a.unread" class="ph-chats__new">New</span><span class="ph-row2__time">{{ shortWhen(a.last_ts) }}</span></span>
                  <span class="ph-row2__sub">{{ agentLine(a) }}</span>
                </span>
              </button>
              <button v-else-if="c" type="button" class="ph-row2" data-private :class="{ 'is-selected': current && current.key === c.key }" data-test="conv" @click="open(c)">
                <HdAvatar v-if="c.name || !/\d/.test(c.number)" :name="c.name || c.number" :size="43" /><HdThumbnail v-else icon="person" :size="43" :color="tint(c.number)" />
                <span class="ph-row2__text">
                  <span class="ph-row2__top"><span class="ph-row2__title">{{ c.name || c.number }}</span><span class="ph-row2__time">{{ shortWhen(c.last_ts) }}</span></span>
                  <span class="ph-row2__sub">{{ c.last_dir === 'out' ? 'You: ' : '' }}{{ c.last }}</span>
                  <span v-if="c.last_failed" class="ph-chats__failed">Not sent</span>
                </span>
              </button>
            </li>
            <li v-if="shelved && !archived && !q.trim()" class="ph-chats__shelf"><q-btn flat no-caps icon="sym_o_archive" :label="`Archived (${shelved})`" data-test="archive-open" @click="archived = true" /></li>
            <li v-if="q.trim() && !shown.length" class="ph-chats__shelf ph-muted" data-test="no-found">Nothing found.</li>
          </ul>
        </div>
      </template>

      <template #detail>
        <AgentThread v-if="agentChat" :id="agentChat" :key="agentChat" @back="agentChat = 0" @gone="agentChat = 0" />
        <div v-else-if="current" class="ph-chats__thread" data-private data-test="thread">
          <header class="ph-detail-head">
            <template v-if="current.key"><HdAvatar v-if="current.name || !/\d/.test(current.number)" :name="current.name || current.number" :size="43" /><HdThumbnail v-else icon="person" :size="43" :color="tint(current.number)" /></template>
            <div class="ph-detail-head__text">
              <b>{{ current.name || current.number || 'New message' }}</b>
              <span>{{ current.name ? current.number + ' · ' : '' }}<template v-if="!canSend">{{ current.key ? 'text messages' : 'to an agent' }}</template><template v-else-if="deviceOptions.length === 1">sent through <span data-test="send-via">{{ deviceOptions[0].label }}</span></template>
                <!-- several phones: which one sends is a menu here, not a field in the composer -->
                <button v-else-if="deviceOptions.length > 1" type="button" class="ph-chats__via hd-focusable" aria-haspopup="menu" data-test="send-via">sent through {{ deviceName(sendVia) }} <q-icon name="sym_o_expand_more" size="16px" aria-hidden="true" />
                  <q-menu auto-close><q-list style="min-width: 180px"><q-item v-for="d in deviceOptions" :key="d.value" clickable :active="d.value === sendVia" @click="sendVia = d.value"><q-item-section>{{ d.label }}</q-item-section></q-item></q-list></q-menu>
                </button><template v-else>text messages</template></span>
            </div>
          </header>
          <div v-if="!current.key && canSend" class="ph-chats__to"><q-input v-model="newNumber" outlined dense label="To (phone number)" type="tel" data-test="new-number" /></div>
          <div v-if="!current.key && agents.list.length" class="ph-chats__pick ph-scroll">
            <h3 v-if="canSend" class="ph-chats__or">Or write to an agent</h3>
            <button v-for="a in agents.list" :key="a.id" type="button" class="ph-row2" data-test="pick-agent" @click="toAgent(a.id)">
              <HdAvatar :name="a.name" :src="a.picture" :size="43" />
              <span class="ph-row2__text"><span class="ph-row2__title">{{ a.name }}</span><span class="ph-row2__sub">{{ a.where || 'Its service is not connected' }}</span></span>
            </button>
            <button v-if="agents.list.length > 1" type="button" class="ph-row2" data-test="new-group" @click="grouping = true">
              <HdThumbnail icon="add" :size="43" /><span class="ph-row2__text"><span class="ph-row2__title">New group of agents</span></span>
            </button>
            <p v-if="!mine.manage" class="ph-chats__where ph-small ph-muted" data-test="agents-where">Agents are added and changed in Settings, AI, on a device that can manage Cloud Companion.</p>
          </div>
          <ul v-if="current.key || !agents.list.length" ref="list" class="ph-msgs ph-scroll" aria-live="polite">
            <li v-for="m in messages" :key="m.id" :class="m.dir === 'out' ? 'ph-out' : 'ph-in'" data-test="msg">
              <span class="ph-bubble"><LinkedText :text="m.body" /><span class="ph-stamp">{{ when(m.ts) }}<template v-if="devices.length > 1"> · {{ deviceName(m.device) }}</template></span></span>
              <span v-if="m.dir === 'out'" class="ph-state" :class="{ 'is-failed': m.status === 'failed' }" data-test="msg-status">{{ statusText(m) }}</span>
            </li>
          </ul>
          <ChatComposer v-model="text" test="sms" :note="canSend ? undefined : current.key ? READ_ONLY : ''" :disable="!sendVia" :sending="sending" @send="send" @back="current = null" />
        </div>
        <div v-else class="ph-split__empty">
          <div><q-icon name="sym_o_chat" size="48px" aria-hidden="true" /><p>Pick a conversation, or start a new one.</p></div>
        </div>
      </template>
    </SplitView>
    <GroupDialog v-model="grouping" @made="openAgent" />
  </q-page>
</template>

<script setup lang="ts">
import { ref, computed, nextTick, onMounted, onBeforeUnmount, watch } from 'vue'
import { useChrome } from '@etesian-design/shell'
import { HdAvatar, HdEmptyState, HdPageHeader, HdSearchField, HdThumbnail } from '@etesian-design/vue'
import AgentThread from '../components/AgentThread.vue'
import ChatComposer from '../components/ChatComposer.vue'
import GroupDialog from '../components/GroupDialog.vue'
import SplitView from '../components/SplitView.vue'
import { fillPage } from '../fillPage'
import { may, mine, READ_ONLY } from '../access'
import { agents, followAgents, openChat, pictureOf, searchChats } from '../agents'
import { apiCall } from '../cloud'
import { latest } from '../latest'
import { LinkedText } from '../links'
import { wantedChat } from '../workspace'
import type { AgentChat, SmsConversation, SmsDevice, SmsMessage } from '../proto'

// the title is in the host's header (the classic bar, a desktop window)
// the window's (or the classic bar's) actions, as the Mail window in Desktop/Window actions
const chrome = useChrome(() => ({ title: 'Chats', tools: [{ icon: 'search', label: 'Search' }, { icon: 'refresh', label: 'Refresh' }] }))
chrome.on('tool', (l) => {
  if (l === 'Refresh') { convSeen = ''; threadSeen = ''; load() }
  else if (l === 'Search') { current.value = null; agentChat.value = 0; showSearch.value = true; nextTick(() => (document.querySelector('.ph-chats .hd-search input') as HTMLInputElement | null)?.focus()) }
})
const showSearch = ref(false)
// Text messages and agents are two kinds of this device's list. Read only: the texts show, and none can be written. What was open is
// closed when the list no longer has it.
const texts = computed(() => may('sms'))
const canSend = computed(() => may('sms', 'change'))
const canStart = computed(() => canSend.value || (may('ai') && !!agents.list.length))
watch([texts, canStart, () => may('ai')], ([t, start, ai]) => {
  if (current.value && !(current.value.key ? t : start)) current.value = null
  if (!ai) agentChat.value = 0
  if (convs.value.length ? !t : t) void load()
})

/** The open conversation: a stored one, or a new message (empty key) still to be addressed. */
type Current = Pick<SmsConversation, 'key' | 'number'> & Partial<SmsConversation>

const convs = ref<SmsConversation[]>([])
const devices = ref<SmsDevice[]>([])
const current = ref<Current | null>(null)
const messages = ref<SmsMessage[]>([])
const loaded = ref(false)
const error = ref('')
const text = ref('')
const sendVia = ref('')
const sending = ref(false)
const newNumber = ref('')
let timer: ReturnType<typeof setTimeout> | undefined
let alive = true
const list = ref<HTMLElement | null>(null)
const threadLoad = latest()
// what the page has, by fingerprint: the server sends only {same: true} when nothing changed since
let convSeen = '', threadSeen = '', threadKey = ''

const deviceName = (id: string) => devices.value.find((d) => d.device === id)?.name || 'phone'
const deviceOptions = computed(() => devices.value.map((d) => ({ label: d.name || d.device, value: d.device })))
const statusText = (m: SmsMessage) => {
  const text: Partial<Record<SmsMessage['status'], string>> = { queued: 'waiting for the phone', sent: 'sent', delivered: 'delivered', failed: 'not sent' + (m.error ? ' (' + m.error + ')' : '') }
  return text[m.status] || m.status
}
const q = ref('')

// ---- agents (docs/agents.md): their conversations stand among the others ----
const agentChat = ref(0) // the open one
const archived = ref(false)
const grouping = ref(false)
const found = ref<Record<string, string>>({}) // by conversation: where the words searched for are in its messages
followAgents()
const shelved = computed(() => agents.chats.filter((a) => a.archived).length)
watch(shelved, (n) => { if (!n) archived.value = false })
/** Every conversation, the newest first; what is archived only on its shelf, and when it is searched for. */
interface Row { c?: SmsConversation; a?: AgentChat; ts: number }
const rows = computed<Row[]>(() => [
  ...(archived.value ? [] : convs.value.map((c) => ({ c, ts: c.last_ts }))),
  ...agents.chats.filter((a) => !!a.archived === archived.value || !!q.value.trim()).map((a) => ({ a, ts: a.last_ts })),
].sort((x, y) => y.ts - x.ts))
const shown = computed(() => {
  const w = q.value.trim().toLowerCase()
  const has = (...l: (string | undefined)[]) => l.some((x) => x && x.toLowerCase().includes(w))
  return w ? rows.value.filter(({ c, a }) => c ? has(c.name, c.number, c.last) : has(a!.name, a!.last) || found.value[a!.id]) : rows.value
})
const agentLine = (a: AgentChat) => {
  const f = q.value.trim() && found.value[a.id]
  if (f) return f
  if (a.state === 'writing' || a.state === 'waiting') return 'Writing…'
  const who = a.last_role === 'user' ? 'You: ' : a.kind === 'group' && a.last_sender ? (a.members.find((m) => m.id === a.last_sender)?.name || 'Agent') + ': ' : ''
  return a.last ? who + a.last : a.where.join(', ')
}
const wordsLoad = latest()
watch(q, async (w) => {
  const t = wordsLoad.take()
  if (!w.trim() || !agents.chats.length) { found.value = {}; return }
  await new Promise((r) => setTimeout(r, 250)) // while someone types, only the last words are looked for
  if (!wordsLoad.is(t)) return
  const r = await searchChats(w).catch(() => ({}))
  if (wordsLoad.is(t)) found.value = r
})
function openAgent(id: number) { threadLoad.drop(); threadKey = ''; current.value = null; agentChat.value = id }
watch(wantedChat, (id) => { if (id) { openAgent(id); wantedChat.value = 0 } }, { immediate: true })
async function toAgent(id: string) { try { openAgent(await openChat(id)) } catch (e) { error.value = (e as Error).message } }

const subtitle = computed(() => {
  const n = convs.value.length + agents.chats.length
  const from = devices.value.map((d) => d.name || 'phone').join(', ')
  return !n && !from ? (texts.value ? 'Text messages from your phones' : 'Your agents') : `${n} conversation${n === 1 ? '' : 's'}${from ? ' · ' + from : ''}`
})
/** a number without a name gets the person glyph on a squircle, in one of the avatar colours (HdAvatar's palette) picked by the number */
const TINTS = ['#007DC9', '#09A7CC', '#62B700', '#821DDE', '#CC09BA', '#EF5500', '#ED9507', '#0067BC']
const tint = (n: string) => TINTS[[...n.replace(/\D/g, '')].reduce((a, c) => a + c.charCodeAt(0), 0) % TINTS.length]
const shortWhen = (t: number) => {
  const d = new Date(t * 1000), now = new Date()
  if (d.toDateString() === now.toDateString()) return d.toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
  if (now.getTime() - d.getTime() < 6 * 86400000) return d.toLocaleDateString(undefined, { weekday: 'short' })
  return d.toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
}
const when = (t: number) => new Date(t * 1000).toLocaleString(undefined, { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' })

async function load() {
  if (!texts.value) { convs.value = []; devices.value = []; messages.value = []; convSeen = threadSeen = threadKey = ''; error.value = ''; loaded.value = true; return }
  try {
    const j = await apiCall('GET', '/sms/conversations' + (convSeen ? '?seen=' + convSeen : ''))
    convSeen = j.seen || ''
    if (!j.same) { convs.value = j.conversations; devices.value = j.devices }
    if (!sendVia.value && devices.value.length) sendVia.value = devices.value[0].device
    if (current.value && current.value.key) await loadThread()
    error.value = ''
  } catch (e) { error.value = (e as Error).message } finally { loaded.value = true }
}
async function loadThread() {
  const key = current.value!.key
  const t = threadLoad.take()
  const seen = key === threadKey ? threadSeen : ''
  const j = await apiCall('GET', '/sms/thread?key=' + encodeURIComponent(key) + (seen ? '&seen=' + seen : ''))
  if (!threadLoad.is(t) || current.value?.key !== key) return // another conversation opened meanwhile keeps its own
  threadKey = key; threadSeen = j.seen || ''
  if (!j.same) messages.value = j.messages
}

// the newest message in view: on opening a conversation, and when one arrives while the reader is at the bottom
let shownKey = ''
watch(messages, async () => {
  const el = list.value
  const opened = current.value?.key !== shownKey
  const atEnd = !el || el.scrollHeight - el.scrollTop - el.clientHeight < 40
  shownKey = current.value?.key ?? ''
  if (!opened && !atEnd) return
  await nextTick()
  if (list.value) list.value.scrollTop = list.value.scrollHeight
})
async function open(c: SmsConversation) {
  agentChat.value = 0
  current.value = c
  const own = (c.devices || []).find((d) => devices.value.some((x) => x.device === d))
  if (own) sendVia.value = own // answer through a phone that carries this conversation
  await loadThread()
}
function startNew() { agentChat.value = 0; threadLoad.drop(); threadKey = ''; current.value = { key: '', number: '', name: '' }; messages.value = []; newNumber.value = '' }
async function send() {
  if (!current.value || sending.value) return // Ctrl+Enter twice, or with the button busy, sends once
  const number = current.value.key ? current.value.number : newNumber.value.trim()
  if (!number) { error.value = 'Enter the phone number to send to.'; return }
  sending.value = true; error.value = ''
  try {
    const r = await apiCall('POST', '/sms/send', { device: sendVia.value, number, body: text.value })
    text.value = ''
    await load()
    if (!current.value.key) {
      // the conversation the server filed it under: a number typed another way (+44 or 0, with spaces) is still that person's
      const c = convs.value.find((x) => x.key === r.key)
      if (c) await open(c)
    } else await loadThread()
  } catch (e) { error.value = (e as Error).message } finally { sending.value = false }
}

// every 5 s while the page is in view: each check waits for the one before (on a slow link they piled up), and a hidden tab
// does not ask at all; coming back to it checks at once
async function poll() {
  if (!document.hidden) await load()
  if (alive) timer = setTimeout(poll, 5000)
}
const onVisible = () => { if (!document.hidden) { clearTimeout(timer); poll() } }
onMounted(() => { poll(); document.addEventListener('visibilitychange', onVisible) })
onBeforeUnmount(() => { alive = false; clearTimeout(timer); document.removeEventListener('visibilitychange', onVisible) })
</script>

<style scoped src="../css/conversation.css"></style>
<style scoped>
.ph-chats { display: flex; flex-direction: column; }
.ph-chats__list { flex: 1; min-height: 0; }
.ph-chats__head { position: relative; flex: none; }
.ph-chats__head .hd-page-header { padding-right: 60px; }
.ph-chats__head > .q-btn { position: absolute; top: 50%; right: 8px; transform: translateY(-50%); color: #fff; }
.ph-chats__note { margin: 10px 11px; }
.ph-chats__failed { font-size: var(--hd-font-size-xsmall); color: var(--ph-negative); }
.ph-chats__pick { flex: 1; min-height: 0; }
.ph-chats__or { margin: 16px 12px 4px; font: 700 var(--hd-font-size-small)/1.3 var(--hd-font-family-base); color: var(--hd-c-fg-secondary); }
.ph-chats__where { margin: 12px; }
.ph-chats__shelf { display: flex; align-items: center; gap: 8px; min-height: var(--ph-tap); padding: 4px 12px; }
.ph-chats__shelf .q-btn { min-height: var(--ph-tap); }
.ph-chats__new { flex: none; font: 700 var(--hd-font-size-xsmall)/1 var(--hd-font-family-base); color: var(--hd-c-accent-text, var(--hd-accent)); }
.ph-chats__to { flex: none; padding: 10px 16px; border-bottom: 1px solid var(--hd-c-divider); }
.ph-chats__via { all: unset; display: inline-flex; align-items: center; gap: 2px; color: var(--hd-c-accent-text, var(--hd-accent)); cursor: pointer; }
</style>
