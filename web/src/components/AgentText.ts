// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// An agent's words as it meant them: paragraphs, lists, tables, headings, bold, italic and code of the Markdown that models write. It
// makes text nodes and a few plain elements, never HTML from the text: no picture is loaded, and a link is its address (links.ts), beside
// the words that it was given.
import { defineComponent, h, type VNode } from 'vue'
import { link as press, linked } from '../links'
import '../css/said.css'

type Block =
  | { kind: 'p' | 'h'; text: string }
  | { kind: 'code'; text: string }
  | { kind: 'li'; text: string; mark: string; deep: number }
  | { kind: 'table'; rows: string[][] }
  | { kind: 'hr' }

const ITEM = /^(\s*)([-*•+]|\d{1,3}[.)])\s+(.*)$/
const cells = (l: string) => l.trim().replace(/^\||\|$/g, '').split('|').map((c) => c.trim())

export function blocks(text: string): Block[] {
  const out: Block[] = []
  const lines = text.split('\n')
  let p: string[] = []
  const flush = () => { if (p.length) out.push({ kind: 'p', text: p.join('\n') }); p = [] }
  for (let i = 0; i < lines.length; i++) {
    const l = lines[i]
    const fence = /^\s*(```+|~~~+)/.exec(l)
    const item = ITEM.exec(l)
    if (fence) {
      flush()
      const code: string[] = []
      while (++i < lines.length && !lines[i].trimStart().startsWith(fence[1])) code.push(lines[i])
      out.push({ kind: 'code', text: code.join('\n') })
    } else if (!l.trim()) flush()
    else if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(l)) { flush(); out.push({ kind: 'hr' }) }
    else if (/^#{1,6}\s/.test(l)) { flush(); out.push({ kind: 'h', text: l.replace(/^#+\s+|\s+#+\s*$/g, '') }) }
    else if (item) { flush(); out.push({ kind: 'li', text: item[3], mark: /\d/.test(item[2]) ? item[2] : '•', deep: Math.min(3, Math.floor(item[1].replace(/\t/g, '  ').length / 2)) }) }
    else if (/^\s*\|.*\|\s*$/.test(l) && /^\s*\|[\s:|-]+\|\s*$/.test(lines[i + 1] ?? '')) {
      flush()
      const rows = [cells(l)]
      for (i += 2; i < lines.length && /^\s*\|/.test(lines[i]); i++) rows.push(cells(lines[i]))
      i--
      out.push({ kind: 'table', rows })
    } else {
      const last = out[out.length - 1]
      if (!p.length && last?.kind === 'li' && /^\s{2,}/.test(l) && lines[i - 1].trim()) last.text += '\n' + l.trim() // a list item that goes on
      else p.push(l)
    }
  }
  flush()
  return out
}

const word = (c: string | undefined) => !!c && /[\p{L}\p{N}_]/u.test(c)
const space = (c: string | undefined) => !c || /\s/.test(c)
const FAR = 2000 // how far a mark is looked for: a text full of marks that never end must not hold the page up

/** Where the mark `m` that opens at `i` ends; -1: it is only a character. */
function closing(s: string, i: number, m: string): number {
  if (space(s[i + m.length]) || word(s[i - 1]) && (m.length === 1 || m === '__')) return -1
  const part = s.slice(i, i + FAR)
  for (let j = part.indexOf(m, m.length + 1); j > 0; j = part.indexOf(m, j + 1)) {
    while (m.length === 2 && part[j + 2] === m[0]) j++ // "***": the longer mark ends last
    if (space(part[j - 1]) || (m.length === 1 && (part[j + 1] === m || part[j - 1] === m)) || word(part[j + m.length]) && m !== '**') continue
    return m.length === 1 && part.slice(0, j).includes('\n') ? -1 : i + j
  }
  return -1
}

/** Bold, italic, code and links of a stretch of text, in one pass over it. */
export function inline(s: string, deep = 0): (string | VNode)[] {
  const out: (string | VNode)[] = []
  let plain = ''
  const put = (...n: (string | VNode)[]) => { if (plain) out.push(...linked(plain)); plain = ''; out.push(...n) }
  for (let i = 0; i < s.length;) {
    const c = s[i]
    if (c === '`') {
      let n = 1
      while (s[i + n] === '`') n++
      const j = s.slice(i + n, i + n + FAR).indexOf('`'.repeat(n))
      if (j > 0) { put(h('code', s.slice(i + n, i + n + j))); i += 2 * n + j } else { plain += s.slice(i, i + n); i += n }
      continue
    }
    if ((c === '*' || c === '_') && deep < 4) {
      const m = s[i + 1] === c ? c + c : c
      const j = closing(s, i, m)
      if (j > 0) { put(h(m.length === 2 ? 'strong' : 'em', inline(s.slice(i + m.length, j), deep + 1))); i = j + m.length } else { plain += m; i += m.length }
      continue
    }
    const link = (c === '[' || c === '!') && /^!?\[([^[\]\n]{0,300})\]\(([^()\s]{1,1000})(?:\s[^()\n]{0,300})?\)/.exec(s.slice(i, i + FAR))
    if (link) { put(...(link[1] && link[1] !== link[2] ? [link[1] + ' (', press(link[2]), ')'] : [press(link[2])])); i += link[0].length; continue }
    plain += c; i++
  }
  put()
  return out
}

export default defineComponent({
  name: 'AgentText',
  props: { text: { type: String, required: true } },
  setup: (props) => () => h('div', { class: 'ph-said' }, blocks(props.text).map((b) => {
    switch (b.kind) {
      case 'code': return h('pre', { tabindex: 0 }, b.text)
      case 'hr': return h('hr')
      case 'h': return h('p', { class: 'ph-said__h' }, inline(b.text))
      case 'li': return h('p', { class: 'ph-said__li', style: { marginLeft: b.deep * 16 + 'px' } }, [h('span', b.mark), h('span', inline(b.text))])
      case 'table': return h('div', { class: 'ph-said__table', tabindex: 0 }, h('table', b.rows.map((r, i) => h('tr', r.map((c) => h(i ? 'td' : 'th', inline(c)))))))
      default: return h('p', inline(b.text))
    }
  })),
})
