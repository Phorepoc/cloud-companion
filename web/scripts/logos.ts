// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// The features' logos (deploy/features/*.yaml, "logo: <Simple Icons slug>") for the host manager, which hands them to the Features
// page and the board's setup page as data: URIs (the setup page loads nothing from outside). Every logo comes from Simple Icons
// (CC0-1.0, the version pinned in package.json); none is drawn here. See web/public/LOGOS.md.
//   node --experimental-strip-types web/scripts/logos.ts [--check]
import { readFileSync, readdirSync, writeFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import * as si from 'simple-icons'

const root = fileURLToPath(new URL('../..', import.meta.url))
const out = root + 'internal/host/logos.json'
const slugs = new Set<string>()
for (const n of readdirSync(root + 'deploy/features').filter((n) => n.endsWith('.yaml'))) {
  const m = readFileSync(root + 'deploy/features/' + n, 'utf8').match(/^logo:\s*([a-z0-9]+)\s*$/m)
  if (m) slugs.add(m[1])
}
const icons = Object.values(si) as { slug: string; title: string; hex: string; path: string }[]
const logos: Record<string, { title: string; hex: string; svg: string }> = {}
for (const s of [...slugs].sort()) {
  const i = icons.find((x) => x.slug === s)
  if (!i) { console.error(`no Simple Icons logo "${s}"`); process.exit(1) }
  // the glyph in white: the page puts it on a tile of the brand's colour
  logos[s] = { title: i.title, hex: '#' + i.hex, svg: `<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24"><path fill="#fff" d="${i.path}"/></svg>` }
}
const text = JSON.stringify(logos, null, 1) + '\n'
if (process.argv.includes('--check')) {
  if (readFileSync(out, 'utf8') !== text) { console.error('internal/host/logos.json is stale: run web/scripts/logos.ts'); process.exit(1) }
} else writeFileSync(out, text)
