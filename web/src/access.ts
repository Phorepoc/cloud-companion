// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// What a device or a service may do with the owner's data: the kinds, their levels and their words (docs/access.md; the server's
// own table is internal/access). Every page asks may() and manages() here, and the server checks each request whatever the page
// shows. No imports from cloud.ts: it uses this.
import { computed, reactive } from 'vue'

export type Kind = 'sms' | 'chat' | 'mail' | 'contacts' | 'calendar' | 'files' | 'feeds' | 'photos' | 'music' | 'browser' | 'android' | 'ai' | 'devices'
/** Without a level the kind is off. */
export type Level = 'read' | 'change' | 'on'
export type Access = Partial<Record<Kind, Level>>

export interface KindInfo {
  id: Kind
  label: string
  /** What each level it has allows, in the order they are offered. */
  levels: Partial<Record<Level, string>>
}

export const KINDS: KindInfo[] = [
  { id: 'sms', label: 'Text messages', levels: { read: 'Shows all your text messages.', change: 'Shows them, sends through your phones and marks as read.' } },
  { id: 'chat', label: 'Chats', levels: { read: 'Shows your chats on the connected networks.', change: 'Shows them, sends and marks as read.' } },
  { id: 'mail', label: 'Mail', levels: { read: 'Shows your mail.', change: 'Shows it, sends, marks, moves and deletes.' } },
  { id: 'contacts', label: 'Contacts', levels: { read: 'Shows your contacts.', change: 'Shows, adds, changes and deletes them.' } },
  { id: 'calendar', label: 'Calendar', levels: { read: 'Shows your calendar.', change: 'Shows, adds, changes and deletes events.' } },
  { id: 'files', label: 'Files', levels: { read: 'Opens and downloads your files.', change: 'Opens, uploads, renames, deletes and shares them.' } },
  { id: 'feeds', label: 'Feeds', levels: { read: 'Shows your feeds.', change: 'Shows, adds, removes and marks them as read.' } },
  { id: 'photos', label: 'Photos', levels: { on: 'Shows your photos.' } },
  { id: 'music', label: 'Music', levels: { on: 'Plays your music.' } },
  { id: 'browser', label: 'Browser', levels: { on: 'Opens web pages through the server.' } },
  { id: 'android', label: 'Android', levels: { on: 'Uses Android on the server.' } },
  { id: 'ai', label: 'AI models', levels: { on: 'Uses your connected AI models.' } },
  { id: 'devices', label: 'Other devices', levels: { on: 'Shows your other devices, sends them pages and music, and runs what they allow.' } },
]
export const OFF = 'No access.'
export const LEVEL_NAMES: Record<Level | 'off', string> = { off: 'Off', read: 'Read only', change: 'Read and change', on: 'On' }
export const MANAGE = { label: 'Can manage Cloud Companion', text: 'Pairs and signs out devices, and changes access and settings.' }
/** Why nothing can be written where a kind is read only. */
export const READ_ONLY = 'This device can only read text messages.'
export const CALENDAR_READ_ONLY = 'This device can only read the calendar. You can change that in Settings, Devices.'

/** What a new device gets unless something else is chosen, as on the server (access.Ordinary). */
export const ordinary = (): Access => ({
  sms: 'read', chat: 'change', mail: 'change', contacts: 'change', calendar: 'change', files: 'change', feeds: 'change', photos: 'on', music: 'on', browser: 'on', ai: 'on',
})

/** Everything the kinds given have. */
export const allOf = (ks: Kind[]): Access => Object.fromEntries(ks.map((k) => [k, KINDS.find((i) => i.id === k)!.levels.on ? 'on' : 'change'])) as Access
/** A short name for what a service may do: "Read and change", "Read only", "Off", or "Limited" when the kinds differ. */
export function summary(a: Record<string, string> | undefined, ks: Kind[]): string {
  const ls = new Set(ks.map((k) => a?.[k] || 'off'))
  return ls.size === 1 ? LEVEL_NAMES[[...ls][0] as Level | 'off'] : 'Limited'
}
/** The same with every kind named, where there is no list to open. */
export function detail(a: Record<string, string> | undefined, ks: Kind[]): string {
  return KINDS.filter((k) => ks.includes(k.id)).map((k) => k.label + ': ' + LEVEL_NAMES[(a?.[k.id] || 'off') as Level | 'off']).join(', ')
}
/** Where a device that can't manage Cloud Companion learns how it could. */
export const HOW = 'You can change that on another device, in Settings, Devices.'

/** This device's list; `known` once the server has said it. Kept on this device, so that a page opened offline shows the right menus. */
const KEY = 'phecloud-access'
export const mine = reactive<{ known: boolean; manage: boolean; access: Access }>({ known: false, manage: false, access: {} })
try {
  const s = JSON.parse(localStorage.getItem(KEY) || 'null')
  if (s && typeof s.access === 'object') Object.assign(mine, { known: true, manage: !!s.manage, access: s.access })
} catch { /* private window */ }

export function setMine(manage: boolean, access: Access) {
  Object.assign(mine, { known: true, manage, access })
  try { localStorage.setItem(KEY, JSON.stringify({ manage, access })) } catch { /* private window */ }
}
export function clearMine() {
  Object.assign(mine, { known: false, manage: false, access: {} })
  try { localStorage.removeItem(KEY) } catch { /* private window */ }
}

export const allows = (a: Access, k: Kind, need: Level = 'read') => { const l = a[k]; return !!l && (need === 'read' || l !== 'read') }
/** Whether this device's list opens a kind: to see it, or with 'change' to change something in it. */
export const may = (k: Kind, need: Level = 'read') => allows(mine.access, k, need)
export const manages = computed(() => mine.manage)
