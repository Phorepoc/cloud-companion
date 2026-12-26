// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Checks src/suspect.ts with the addresses of suspect.txt (npm run check).
import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import { suspect } from '../src/suspect.ts'

const rows = readFileSync(new URL('suspect.txt', import.meta.url), 'utf8').split('\n').filter((l) => l && !l.startsWith('#')).map((l) => l.split('\t'))
assert(rows.length > 40)
for (const [address, reasons] of rows) {
  const say = (a: string) => suspect(a).map((r) => (r.why === 'pretends' ? 'pretends:' + r.name : r.why)).join(' ') || '-'
  assert.equal(say(address), reasons, address)
  assert.equal(say(new URL(address).href), reasons, address + ' as the browser writes it')
}
for (const a of ['', 'https://', 'https://xn--99999999.example/', 'https://xn--/', 'https://xn---/', 'https://xn--a-/', 'https://.../', 'https://' + 'xn--zzzzzzzz9'.repeat(20)]) suspect(a)
console.log(`suspect: ${rows.length} addresses`)
