// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// What makes the address of a link look like a trap, from the address alone: nothing is asked of any service. The question before a link
// (components/LinkHost.vue) says it, whoever sent the link. An address without a reason is not a safe one. The table of addresses in
// scripts/suspect.txt checks it (npm run check).

/** pretends: it begins with the name of another site; letters: letters of another alphabet that look like Latin ones; number: a number
 *  and no name; home: a number of the user's own network */
export type Reason = { why: 'pretends'; name: string } | { why: 'letters' | 'number' | 'home' }

// letters of other alphabets that nobody tells from Latin ones
const ALIKE = /^[асԁеһіјӏорԛѕԝхуѵαικνορυω\d-]+$/u
const ALPHABETS = [/\p{Script=Latin}/u, /\p{Script=Cyrillic}/u, /\p{Script=Greek}/u, /\p{Script=Armenian}/u, /\p{Script=Cherokee}/u]
// where words of these alphabets are at home, a word that happens to have only such letters is a word
const AT_HOME = /^(xn--.*|gr|cy|bg|ua)$/

/** `label` of a name without its "xn--" (RFC 3492); '' when it is none. */
function decoded(label: string): string {
  const s = label.slice(4), cut = s.lastIndexOf('-')
  const out = [...(cut > 0 ? s.slice(0, cut) : '')].map((c) => c.codePointAt(0)!)
  let n = 128, bias = 72, i = 0, first = true
  for (let p = cut > 0 ? cut + 1 : 0; p < s.length;) {
    const was = i
    for (let w = 1, k = 36; ; k += 36) {
      const c = s.charCodeAt(p++)
      const digit = c >= 97 && c <= 122 ? c - 97 : c >= 48 && c <= 57 ? c - 22 : 99
      if (digit > 35) return ''
      i += digit * w
      const t = Math.min(26, Math.max(1, k - bias))
      if (digit < t) break
      w *= 36 - t
      if (i > 0x7fffffff || w > 0x7fffffff) return ''
    }
    const len = out.length + 1
    let d = first ? Math.floor((i - was) / 700) : (i - was) >> 1
    first = false
    d += Math.floor(d / len)
    for (bias = 0; d > 455; bias += 36) d = Math.floor(d / 35)
    bias += Math.floor(36 * d / (d + 38))
    n += Math.floor(i / len); i %= len
    if (n > 0x10ffff || n >= 0xd800 && n < 0xe000) return ''
    out.splice(i++, 0, n)
  }
  return String.fromCodePoint(...out)
}

/** The four parts of a number that stands for an address, in any of the ways that browsers read one; null when `host` is a name. */
function number(host: string): number[] | null {
  const parts = host.split('.')
  if (!/^(\d+|0x[\da-f]*)$/.test(parts.at(-1)!) || parts.length > 4) return null
  const v = parts.map((p) => (/^0x[\da-f]*$/.test(p) ? parseInt(p.slice(2) || '0', 16) : /^0[0-7]+$/.test(p) ? parseInt(p, 8) : /^\d+$/.test(p) ? Number(p) : NaN))
  const last = v.pop()!
  if (v.some((x) => !(x <= 255)) || !(last < 256 ** (4 - v.length))) return null
  for (let i = 3 - v.length; i >= 0; i--) v.push(Math.floor(last / 256 ** i) % 256)
  return v
}
const own = ([a, b]: number[]) => a === 10 || a === 127 || a === 192 && b === 168 || a === 172 && b >= 16 && b < 32 || a === 169 && b === 254 || a === 100 && b >= 64 && b < 128

/** What looks wrong with `address`, which is whole() (links.ts). */
export function suspect(address: string): Reason[] {
  const out: Reason[] = []
  const authority = /^https?:\/\/([^/?#]*)/.exec(address)?.[1] ?? ''
  const at = authority.lastIndexOf('@')
  const host = authority.slice(at + 1).replace(/:\d*$/, '').replace(/\.$/, '').toLowerCase()
  const labels = host.split('.')
  const user = authority.slice(0, Math.max(at, 0))
  if (user) out.push({ why: 'pretends', name: (user.split(/[:@]|%2f|%5c|%40/i)[0] || user).slice(0, 80) })
  if (host.startsWith('[')) {
    out.push({ why: /^\[(::1\]|f[cd][\da-f]{2}:|fe[89ab][\da-f]:)/.test(host) ? 'home' : 'number' })
    return out
  }
  const n = number(host)
  if (n) { out.push({ why: own(n) ? 'home' : 'number' }); return out }
  if (!user) {
    // "www.bank.com.login.example": the end of a name in the middle of another
    const i = labels.findIndex((l, j) => j > 0 && (/^(com|org|net|gov|edu)$/.test(l) ? j < labels.length - 2 : l === 'co' && labels[j + 1]?.length === 2 && j < labels.length - 3))
    if (i > 0) out.push({ why: 'pretends', name: labels.slice(0, labels[i] === 'co' ? i + 2 : i + 1).join('.').slice(0, 80) })
  }
  const odd = labels.filter((l) => l.startsWith('xn--')).map(decoded)
  if (odd.some((l) => ALPHABETS.filter((a) => a.test(l)).length > 1 || !AT_HOME.test(labels.at(-1)!) && !/\p{Script=Latin}/u.test(l) && /\p{L}/u.test(l) && ALIKE.test(l))) out.push({ why: 'letters' })
  return out
}
