// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// The web addresses in a message. Who wrote it makes no difference: each is shown as it is, and opens only after a question that says
// where it leads (components/LinkHost.vue). They have no href, so that no other way of clicking goes past the question.
import { defineComponent, h, ref, type VNode } from 'vue'
import './css/links.css'

/** the address that is asked about, or '' */
export const asked = ref('')

// no invisible sign is part of one: they can turn around how a text reads
const ADDRESS = /(^|[^\p{L}\p{N}_@/.-])((?:https?:\/\/|www\.)[^\s\p{C}<>"“”«»`]{1,2000})/giu
const PAIRS: Record<string, string> = { ')': '(', ']': '[', '}': '{' }
const count = (s: string, c: string) => s.split(c).length - 1

/** What ends the sentence and not the address stays outside; a bracket belongs to it when it was opened in it. */
function trimmed(a: string): string {
  for (let c = a.slice(-1); c && (PAIRS[c] ? count(a, c) > count(a, PAIRS[c]) : '.,;:!?\'’*_~…|'.includes(c)); c = a.slice(-1)) a = a.slice(0, -1)
  return a
}

/** `a` as the browser opens it, in plain ASCII, so that no letter can pass for another; '' when it is no address of the web. */
export function whole(a: string): string {
  try {
    const u = new URL(/^www\./i.test(a) ? 'https://' + a : a)
    return /^https?:$/.test(u.protocol) && u.host ? u.href : ''
  } catch { return '' }
}
/** The site that it leads to, whatever is written before it. */
export function site(a: string): string { try { return new URL(a).host } catch { return '' } }

/** `a` as something to press; as plain words when it is no address of the web. */
export function link(a: string): string | VNode {
  const to = whole(a)
  const ask = () => { asked.value = to }
  return to ? h('a', { class: 'ph-link', role: 'link', tabindex: 0, onClick: ask, onKeydown: (e: KeyboardEvent) => { if (e.key === 'Enter') { e.preventDefault(); ask() } } }, a) : a
}

/** `s` with its addresses as links. */
export function linked(s: string): (string | VNode)[] {
  const out: (string | VNode)[] = []
  let from = 0
  for (const m of s.matchAll(ADDRESS)) {
    const at = m.index + m[1].length
    const a = trimmed(m[2])
    if (at > from) out.push(s.slice(from, at))
    out.push(link(a))
    from = at + a.length
  }
  if (from < s.length) out.push(s.slice(from))
  return out
}

/** A message that a person wrote: plain text with links. */
export const LinkedText = defineComponent({
  name: 'LinkedText',
  props: { text: { type: String, required: true } },
  setup: (props) => () => h('span', linked(props.text)), // one element: a bubble puts its children below each other
})
