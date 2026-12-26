// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// The AI workspace (docs/agents.md) for the desktop, Files and the calendar. What is in it is in agents.workspace (agents.ts), kept up
// to date by the server's events. Agents read and prepare there; whatever is kept or sent, a person does it.
import { computed, ref } from 'vue'
import { agents } from './agents'
import { apiCall } from './cloud'
import { browserZone } from './dates'
import type { Agent, NetworkChat, NewThings, PreparedEvent, Workspace } from './proto'

export const AI = 'ai' // its id among the desktop's workspaces

/** It is there: turned on, with an agent on this server that could work in it. */
export const offered = computed(() => agents.workspace.on && agents.list.length > 0)
/** Its conversation as it stands now. */
export const spaceChat = computed(() => { const c = agents.workspace.chat; return c && (agents.chats.find((x) => x.id === c.id) ?? c) })
/** The agents in it. */
export const within = computed<Agent[]>(() => (agents.workspace.chat?.members ?? []).filter((m) => !m.gone).flatMap((m) => agents.list.filter((a) => a.id === m.id)))

/** Each throws a sentence that says why it did not work. */
const post = async (op: string, body: object) => { agents.workspace = await apiCall('POST', '/phe/agents/workspace/' + op, body) as Workspace }
export const putIn = (t: NewThings) => post('add', t)
export const takeOut = (t: { agents?: string[]; items?: number[]; apps?: string[]; windows?: string[] }) => post('remove', t)
export const ask = (text: string, windows: SentWindow[]) => post('ask', { text, zone: browserZone(), windows })
export const turnOn = async (on: boolean) => { agents.workspace = await apiCall('PUT', '/phe/agents/workspace', { on }) as Workspace }
export const networkChats = async (): Promise<NetworkChat[]> => (await apiCall('GET', '/phe/agents/workspace/chats')).chats

/** Why a window or an app can't go there: what only admin devices see would be told to every paired device. */
export const refusedWindow = (id: string, title: string) => id === 'settings' || id === 'android'
  ? `${title} can't be in the AI workspace: only admin devices see it, and every paired device sees what is said here.` : undefined
export const REFUSED_SMS = "Text messages can't be in the AI workspace: only admin devices see them, and every paired device sees what is said here."

/** What a row of the Events pane brings with it when it is dragged: what to put in, or why it can't be. */
export type Dropped = NewThings & { no?: string }

// ---- a window as text: what its page shows, for the question that is asked now ----
export interface SentWindow { id: string; name: string; text?: string; picture?: boolean }
/** windows that show a picture of a page somewhere else */
export const isPicture = (id: string) => id === 'browse'
const MOST = 20000 // characters; the server takes no more

const SKIP = 'script, style, svg, canvas, video, audio, .q-icon, [aria-hidden="true"], [data-private], input[type="password"], input[type="hidden"], input[autocomplete*="password"], input[autocomplete="one-time-code"]'
const INLINE = /^(inline|contents)/
/** The words an element shows, a line for each block. What the page marks `data-private` stays out, and so do fields for passwords. */
export function textOf(root: Element, most = MOST): string {
  let out = ''
  const line = () => { if (out && !out.endsWith('\n')) out += '\n' }
  const walk = (n: Node, pre: boolean) => {
    if (out.length > most) return
    if (n.nodeType === Node.TEXT_NODE) { out += pre ? n.nodeValue : (n.nodeValue ?? '').replace(/[ \t\r\n]+/g, ' '); return }
    if (!(n instanceof HTMLElement) || n.matches(SKIP)) return
    const s = getComputedStyle(n)
    if (s.display === 'none' || s.visibility === 'hidden') return
    const block = !INLINE.test(s.display)
    if (block) line()
    if (n.dataset.text !== undefined) out += n.dataset.text // a frame, whose words the page gives here
    else if (n instanceof HTMLInputElement) { if (!/^(checkbox|radio|file|button|submit)$/.test(n.type)) out += n.value + ' ' }
    else if (n instanceof HTMLTextAreaElement) out += n.value + ' '
    else if (n instanceof HTMLSelectElement) out += (n.selectedOptions[0]?.text ?? '') + ' '
    else n.childNodes.forEach((c) => walk(c, s.whiteSpace.startsWith('pre')))
    if (block) line(); else if (!/\s$/.test(out)) out += ' '
  }
  walk(root, false)
  return out.replace(/[ \t]+\n/g, '\n').replace(/\n{3,}/g, '\n\n').trim().slice(0, most)
}
/** The windows with these ids as they stand on the desktop now. */
export const readWindows = (list: { id: string; name: string }[]): SentWindow[] => list.map(({ id, name }) => {
  if (isPicture(id)) return { id, name, picture: true }
  const el = document.querySelector(`[data-win="${CSS.escape(id)}"] .x-win__body`)
  return { id, name, text: el ? textOf(el) : '' }
})

// ---- what an agent prepared: the calendar takes it and opens its form with it, and the person saves it or not ----
export const prepared = ref<PreparedEvent | null>(null)
/** The conversation Chats should show next. */
export const wantedChat = ref(0)
