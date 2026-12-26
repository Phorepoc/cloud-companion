// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Screenshots for docs/ (web/test/docs-shots.sh), with demo data only: an owner's browser (1280 x 800, light) and a fake phone.
import { chromium, type Page } from 'playwright'
import assert from 'node:assert/strict'

const BASE = process.env.BASE || 'http://localhost:8080'
const OUT = process.env.OUT || '.'
const [MANAGE, PLAIN] = (process.env.CODES || '').split(',')
assert(MANAGE && PLAIN, 'CODES=<managing>,<plain> is required')
const browser = await chromium.launch()
const errors: string[] = []

async function pairIn(code: string, name: string, viewport: { width: number; height: number }) {
  const ctx = await browser.newContext({ viewport, colorScheme: 'light', bypassCSP: true })
  const page = await ctx.newPage()
  page.on('pageerror', (e) => errors.push(e.message))
  await page.goto(BASE + '/#/pair')
  await page.fill('[data-test=code]', code)
  await page.fill('[data-test=name]', name).catch(() => {})
  await page.click('[data-test=pair]')
  for (let i = 0; !(await page.evaluate(() => window.__phe?.state.status === 'online')); i++) { assert(i < 150, 'online'); await page.waitForTimeout(200) }
  return page
}
// tall enough for the longest section and the whole Add an account dialog (empty space below is trimmed afterwards)
const owner = await pairIn(MANAGE, 'Laptop', { width: 1280, height: 1300 })
await pairIn(PLAIN, 'Nokia N9', { width: 400, height: 700 })

// a fresh load for every shot (no dialog left open from the one before); [part] is what is captured: the page's own pane, a
// section of it, or a dialog
async function shot(name: string, path: string, part: string, ready?: string, extra?: (p: Page) => Promise<void>) {
  await owner.goto(BASE + '/#' + path)
  await owner.reload()
  if (ready) await owner.waitForSelector(ready, { timeout: 20000 })
  await owner.waitForLoadState('networkidle').catch(() => {})
  await owner.waitForTimeout(1500)
  if (extra) await extra(owner)
  await owner.mouse.move(1, 1)   // no hover highlight in the picture
  await owner.waitForTimeout(300)
  if (part === 'window') await owner.screenshot({ path: `${OUT}/${name}.png` })
  else {
    // a section of a page gets the page's own margin around it; a pane or a dialog is captured as it is
    const el = owner.locator(part).first()
    const pad = part.startsWith('[data-test=routing') ? 16 : 0
    const b = (await el.boundingBox())!
    await owner.screenshot({ path: `${OUT}/${name}.png`, clip: { x: b.x - pad, y: b.y - pad, width: b.width + 2 * pad, height: b.height + 2 * pad } })
  }
  console.log('ok -', name)
}
const PANE = '.x-sset__page'

await shot('connections', '/settings/connections', PANE, '[data-test=add-account]')
await shot('connections-add', '/settings/connections', '[data-test=add-dialog]', '[data-test=add-account]', async (p) => {
  await p.click('[data-test=add-account]'); await p.waitForSelector('[data-test=add-dialog]'); await p.waitForTimeout(800)
  // in Hybrid a dialog is on the dark overlay surface, whatever the page under it
  const bg = await p.locator('[data-test=add-dialog]').evaluate((e) => getComputedStyle(e).backgroundColor)
  const [r, g, b] = (bg.match(/\d+/g) || []).map(Number)
  assert(r + g + b < 3 * 80, 'the dialog is dark in Hybrid: ' + bg)
})
await shot('messaging', '/settings/connections', '[data-test=routing]', '[data-test=routing]')
await shot('devices', '/settings/devices', PANE)
await shot('pair', '/settings/pair', PANE)
await shot('security', '/settings/security', PANE)
await shot('catalogue', '/settings/catalogue', PANE)
await owner.setViewportSize({ width: 1280, height: 800 })
await shot('files', '/files', 'window')
assert.deepEqual(errors, [], 'no page errors')
await browser.close()
