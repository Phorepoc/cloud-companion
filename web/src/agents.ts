// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// The owner's agents and the conversations with them (docs/agents.md). All thinking happens on the server: this keeps what is shown in
// step with it, in every open browser at once. The server's events (topic "agents") come in order; what was read by request is brought
// up to date with those that came meanwhile.
import { reactive, watch } from 'vue'
import { may, mine } from './access'
import { apiCall, follow } from './cloud'
import type { Agent, AgentChat, AgentMessage, AgentModel, Workspace } from './proto'

const noWorkspace = (): Workspace => ({ on: false, can_be_on: false, items: [], apps: [], offered: [] })

export const agents = reactive({
  loaded: false,
  error: '',
  list: [] as Agent[],
  logins: [] as string[], // the phone logins there are; a device that can manage is told
  chats: [] as AgentChat[],
  workspace: noWorkspace(),
})

/** One open conversation. */
export interface Thread {
  id: number
  messages: AgentMessage[]
  more: boolean    // there are older messages
  missing: string  // why some of the older messages are not shown on this device
  loaded: boolean
  deleted: boolean
  error: string
}
type Event = { kind: string; data: Record<string, unknown> }
// missed: the events since a request was sent; by: how many places show it (Chats, and the AI workspace)
const open = new Map<number, { t: Thread; missed: Event[] | null; again: boolean; by: number }>()

let following = false
/** Reads the agents and conversations, and keeps them up to date from then on. */
export function followAgents() {
  if (following) return
  following = true
  void load()
  // the owner changed what this device may do: what it no longer reads is gone from it
  watch(() => JSON.stringify([mine.access, mine.manage]), () => { void load(); for (const id of open.keys()) void loadThread(id) })
  follow('agents', { on, again: () => { void load(); for (const id of open.keys()) void loadThread(id) } })
}

let ticket = 0
let since: (() => void)[] = [] // the changes to the conversations since the newest request was sent
async function load() {
  const t = ++ticket
  since = []
  try {
    const ai = may('ai') // a device that only manages sees the agents, not what is said to them
    const [a, c, w] = await Promise.all([ai || mine.manage ? apiCall('GET', '/phe/agents') : { agents: [] }, ai ? apiCall('GET', '/phe/agents/chats') : { chats: [] }, ai || mine.manage ? apiCall('GET', '/phe/agents/workspace') : noWorkspace()])
    if (t !== ticket) return // a newer one is on its way
    agents.list = a.agents; agents.logins = a.logins || []; agents.chats = c.chats; agents.workspace = w
    for (const f of since) f()
    agents.error = ''
  } catch (e) { if (t === ticket) agents.error = (e as Error).message } finally { if (t === ticket) agents.loaded = true }
}
export const reloadAgents = load

/** It is not for this device now, or for another reason than before: the server says why. */
function hideWorkspace() {
  agents.workspace = { ...noWorkspace(), on: agents.workspace.on, can_be_on: agents.workspace.can_be_on }
  void load()
}

function change(f: () => void) { f(); since.push(f) }

function on(kind: string, data: Record<string, unknown>) {
  if (kind === 'changed') { void load(); return }
  if (kind === 'workspace' && !data?.workspace) { hideWorkspace(); return }
  if (kind === 'workspace') { change(() => { agents.workspace = data.workspace as Workspace }); return }
  if (kind === 'chat') {
    const c = data.chat as AgentChat
    change(() => {
      const i = agents.chats.findIndex((x) => x.id === c.id)
      if (i < 0) agents.chats.push(c)
      else agents.chats[i] = c
    })
    return
  }
  const id = data.chat as number
  if (kind === 'deleted') {
    change(() => { agents.chats = agents.chats.filter((c) => c.id !== id) })
    const o = open.get(id)
    if (o) o.t.deleted = true
    return
  }
  const o = open.get(id)
  if (!o) return
  if (o.missed) o.missed.push({ kind, data })
  if (!apply(o.t, { kind, data })) void loadThread(id)
}

/** Whether the event fitted what is there. */
function apply(t: Thread, { kind, data }: Event): boolean {
  if (kind === 'message') {
    const m = data.message as AgentMessage
    const i = t.messages.findIndex((x) => x.id >= m.id)
    if (i < 0) t.messages.push(m)
    else if (t.messages[i].id === m.id) t.messages[i] = m
    else if (i > 0 || !t.more) t.messages.splice(i, 0, m) // else it is older than what is shown
  } else if (kind === 'gone') {
    t.messages = t.messages.filter((m) => m.id !== data.id)
  } else if (kind === 'text') {
    const m = t.messages.find((x) => x.id === data.id)
    const at = data.at as number, text = data.text as string
    if (!m || m.body.length < at) return !t.loaded
    if (at + text.length > m.body.length) m.body = m.body.slice(0, at) + text // else it was in what was read
  }
  return true
}

async function loadThread(id: number) {
  const o = open.get(id)
  if (!o) return
  if (!may('ai')) { o.t.messages = []; o.t.more = false; o.t.deleted = true; return }
  if (o.missed) { o.again = true; return } // one is on its way: once more after it
  o.missed = []
  try {
    const r = await apiCall('GET', '/phe/agents/chats/' + id) as { chat: AgentChat; messages: AgentMessage[]; more: boolean; missing?: string }
    // what was read further back stays, when this page reaches it
    const first = r.messages[0]?.id ?? Infinity
    const back = r.more && o.t.messages.some((m) => m.id >= first) ? o.t.messages.filter((m) => m.id < first) : []
    o.t.messages = [...back, ...r.messages]
    if (!back.length) { o.t.more = r.more; o.t.missing = r.missing || '' }
    for (const e of o.missed) apply(o.t, e)
    o.t.loaded = true; o.t.error = ''
  } catch (e) {
    if ((e as { code?: string }).code === 'access') { o.t.messages = []; o.t.more = false; o.t.deleted = true; if (agents.workspace.chat?.id === id) hideWorkspace() } // not for this device any more
    o.t.error = (e as Error).message
  } finally {
    o.missed = null
    if (o.again) { o.again = false; void loadThread(id) }
  }
}

/** The conversation, read and kept up to date until closeThread. */
export function openThread(id: number): Thread {
  const there = open.get(id)
  if (there && !there.t.deleted) { there.by++; return there.t }
  const t: Thread = reactive({ id, messages: [], more: false, missing: '', loaded: false, deleted: false, error: '' })
  open.set(id, { t, missed: null, again: false, by: 1 })
  void loadThread(id)
  return t
}
export function closeThread(t: Thread) {
  const o = open.get(t.id)
  if (o?.t === t && !--o.by) open.delete(t.id)
}

/** Reads the messages before those that are shown. */
export async function older(t: Thread) {
  if (!t.more || !t.messages.length) return
  const r = await apiCall('GET', `/phe/agents/chats/${t.id}?before=${t.messages[0].id}`) as { messages: AgentMessage[]; more: boolean; missing?: string }
  const first = t.messages[0]?.id ?? 0
  t.messages.unshift(...r.messages.filter((m) => m.id < first))
  t.more = r.more; t.missing = r.missing || ''
}

export const agentOf = (id?: string) => agents.list.find((a) => a.id === id)
/** The picture beside a conversation: an agent's own; a group has the initials of its name. */
export const pictureOf = (c: AgentChat) => (c.kind === 'agent' ? agentOf(c.members[0]?.id)?.picture : undefined)

/** What a person can do in a conversation; each throws a sentence that says why it did not work. */
export const act = (chat: number, op: 'send' | 'stop' | 'retry' | 'goon' | 'compact' | 'clear' | 'read' | 'archive', body: Record<string, unknown> = {}) =>
  apiCall('POST', `/phe/agents/chats/${chat}/${op}`, body)
export const deleteChat = (chat: number) => apiCall('DELETE', '/phe/agents/chats/' + chat)
export const openChat = async (agent: string): Promise<number> => (await apiCall('POST', '/phe/agents/chats', { agent })).id
export const newGroup = async (title: string, members: string[]): Promise<number> => (await apiCall('POST', '/phe/agents/chats', { title, members })).id
export const setGroup = (chat: number, title: string, members: string[]) => apiCall('PUT', '/phe/agents/chats/' + chat, { title, members })
// a device without access to the AI models isn't told of changes: it reads its own
const told = async <T>(r: Promise<T>) => { const v = await r; if (!may('ai')) await load(); return v }
export const saveAgent = (a: Partial<Agent>): Promise<Agent> => told(apiCall('POST', '/phe/agents', a))
export const deleteAgent = (id: string) => told(apiCall('DELETE', '/phe/agents/' + id))
export const loadModels = (): Promise<{ models: AgentModel[]; problems: { service: string; error: string }[] }> => apiCall('GET', '/phe/agents/models')
/** The conversations that have words in any of their messages, with the place where. */
export const searchChats = async (q: string): Promise<Record<string, string>> => (await apiCall('GET', '/phe/agents/chats?q=' + encodeURIComponent(q))).found

/** A picture file as an agent's: the middle square of it, small. */
export async function shrink(file: File, size = 192): Promise<string> {
  const img = await createImageBitmap(file)
  const side = Math.min(img.width, img.height)
  const c = document.createElement('canvas')
  c.width = c.height = size
  const g = c.getContext('2d')!
  g.fillStyle = '#fff'; g.fillRect(0, 0, size, size) // a JPEG has no see-through parts
  g.imageSmoothingQuality = 'high'
  g.drawImage(img, (img.width - side) / 2, (img.height - side) / 2, side, side, 0, 0, size, size)
  img.close()
  return c.toDataURL('image/jpeg', 0.86)
}
