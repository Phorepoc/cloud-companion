// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Playwright test (Firefox) of Settings → Features on a board: Cloud Companion started by the host manager (phehost), run by features.sh
//   BASE=http://127.0.0.1:8080 CODE=ABCD-EFGH OUT=/out node --experimental-strip-types features.ts
//
// Pairs as the owner, opens Features, sees the board and the features (Cloud Companion always on), switches Signal on and waits
// until the switch stays on; then waits for features.sh to check the containers ($OUT/features-checked) and switches it off.

import { firefox } from 'playwright'
import assert from 'node:assert/strict'
import { existsSync, writeFileSync } from 'node:fs'

const BASE = process.env.BASE || 'http://127.0.0.1:8080'
const CODE = process.env.CODE
const OUT = process.env.OUT || '.'
assert(CODE, 'CODE (a pairing code from `phecloud paircode --manage`) is required')

const browser = await firefox.launch()
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, deviceScaleFactor: 2, colorScheme: 'light', serviceWorkers: 'block' })
const page = await ctx.newPage()
const errors: string[] = []
page.on('pageerror', (e) => errors.push(e.message))
const isOn = (id: string) => page.locator(`[data-test=feature-${id}]`).getAttribute('data-on')
const disabled = (sel: string) => page.locator(sel).evaluate((e) => e.hasAttribute('disabled') || e.getAttribute('aria-disabled') === 'true')

await page.goto(BASE + '/#/pair')
await page.fill('[data-test=code]', CODE)
await page.click('[data-test=pair]')
for (let i = 0; i < 60 && !(await page.evaluate(() => window.__phe?.state.status === 'online' && window.__phe.mine.manage)); i++) await page.waitForTimeout(500)
await page.goto(BASE + '/#/settings/features')
await page.waitForSelector('[data-test=features-available]', { timeout: 30000 })
assert.match(await page.textContent('[data-test=features-board]') || '', /GB memory/, 'the board is named')
assert.equal(await isOn('core'), 'true', 'Cloud Companion is on')
assert.equal(await page.locator('[data-test=feature-remove-core]').count(), 0, 'Cloud Companion cannot be removed')
assert(await page.locator('[data-test=features-installed] [data-test=feature-core]').isVisible(), 'Cloud Companion is under Installed')
assert.match(await page.textContent('[data-test=feature-core]') || '', /Always on/)
assert(await page.locator('[data-test=features-available] [data-test=feature-signal]').isVisible(), 'Signal is under Available')
// each feature is a Store row: its logo (Simple Icons) or initial; the chevron opens its own sheet with More info (the service's website, new tab)
assert(await page.locator('[data-test=feature-signal] img').evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0), 'the Signal logo shows')
await page.click('[data-test=feature-details-signal]')
assert.match(await page.locator('[data-test=feature-info-signal]').getAttribute('href') || '', /^https:\/\//)
assert.equal(await page.locator('[data-test=feature-info-signal]').getAttribute('target'), '_blank')
await page.screenshot({ path: `${OUT}/features-sheet.png` })
await page.getByRole('button', { name: 'Close' }).click()
await page.screenshot({ path: `${OUT}/features-cards.png`, fullPage: true })
for (const mode of ['light', 'dark', 'hybrid']) { // the theme choices (Settings → Appearance), hybrid (the default) last
  await page.evaluate((m) => localStorage.setItem('phecloud-theme', m), mode)
  await page.reload(); await page.waitForSelector('[data-test=feature-signal] img', { timeout: 30000 }); await page.waitForTimeout(300)
  if (mode !== 'hybrid') await page.screenshot({ path: `${OUT}/features-cards-${mode}.png`, fullPage: true })
}
await page.setViewportSize({ width: 400, height: 900 })
await page.screenshot({ path: `${OUT}/features-cards-narrow.png`, fullPage: true })
await page.setViewportSize({ width: 1280, height: 900 })

async function flip(phase: 'on' | 'off') {
  const want = phase === 'on' ? 'true' : 'false'
  assert.notEqual(await isOn('signal'), want, `Signal is not ${phase} yet`)
  if (phase === 'on') await page.click('[data-test=feature-install-signal]')
  else { await page.click('[data-test=feature-details-signal]'); await page.getByRole('button', { name: 'Remove', exact: true }).click() }
  await page.waitForSelector('[data-test=feature-job-signal]', { state: 'attached', timeout: 10000 }) // empty again when it ends fast
  await page.screenshot({ path: `${OUT}/features-${phase}-working.png` })
  for (let i = 0; i < 1200 && (await isOn('signal')) !== want; i++) await page.waitForTimeout(500)
  assert.equal(await isOn('signal'), want, `Signal switched ${phase}`)
  assert.equal((await page.textContent('[data-test=feature-job-signal]').catch(() => ''))?.trim() || '', '', 'no error under Signal')
  if (phase === 'on') assert(await page.locator('[data-test=features-installed] [data-test=feature-signal]').isVisible(), 'Signal moved under Installed')
  await page.screenshot({ path: `${OUT}/features-${phase}.png` })
  console.log('features', phase, 'ok')
}
await flip('on')
writeFileSync(`${OUT}/features-on-done`, '')
for (let i = 0; i < 120 && !existsSync(`${OUT}/features-checked`); i++) await page.waitForTimeout(500)
assert(existsSync(`${OUT}/features-checked`), 'features.sh checked the containers')
// how each feature is doing: Signal's container was stopped by features.sh, so its row and sheet say what went wrong
await page.reload()
await page.waitForSelector('[data-test=feature-signal][data-state=failing]', { timeout: 30000 })
assert.equal(await page.locator('[data-test=feature-core]').getAttribute('data-state'), 'ok', 'Cloud Companion itself is fine')
assert.match(await page.textContent('[data-test=feature-signal]') || '', /Not working: phe-signal-cli (is stopped|stopped: )/)
await page.screenshot({ path: `${OUT}/features-failing.png`, fullPage: true })
await page.click('[data-test=feature-details-signal]')
assert.match(await page.textContent('[data-test=feature-health-signal]') || '', /Not working[\s\S]*phe-signal-cli[\s\S]*last started/)
assert.equal(await page.locator('[data-test=feature-logs-signal]').count(), 1, 'the end of its logs shows')
await page.locator('[data-test=feature-logs-signal]').scrollIntoViewIfNeeded()
await page.screenshot({ path: `${OUT}/features-failing-sheet.png` })
await page.getByRole('button', { name: 'Close' }).click()
console.log('features status ok')
await flip('off')
// opened during a backup (started at night, or in another browser): the switches wait for it, and say why
const backup = { id: 'bb11cc22dd33', kind: 'backup', state: 'running', log: [] }
await page.route(/\/phe\/host\/jobs$/, (r) => r.fulfill({ json: { jobs: [backup] } }))
await page.route(/\/phe\/host\/jobs\/bb11cc22dd33/, (r) => r.fulfill({ json: backup }))
await page.reload()
await page.waitForSelector('[data-test=features-waiting]', { timeout: 30000 })
assert.match(await page.textContent('[data-test=features-waiting]') || '', /A backup is running\. Features can be installed or removed when it's done\./)
assert(await disabled('[data-test=feature-install-signal]'), 'Install waits for the backup')
await page.screenshot({ path: `${OUT}/features-waiting.png` })
await page.unroute(/\/phe\/host\/jobs\/bb11cc22dd33/)
await page.route(/\/phe\/host\/jobs\/bb11cc22dd33/, (r) => r.fulfill({ json: { ...backup, state: 'done' } }))
await page.waitForSelector('[data-test=features-waiting]', { state: 'detached', timeout: 15000 })
await page.unroute(/\/phe\/host\/jobs$/); await page.unroute(/\/phe\/host\/jobs\/bb11cc22dd33/)
console.log('features waiting ok')

// an installed feature's settings can be changed: its sheet has Settings, the dialog saves, and a secret left empty is sent empty
// (the manager keeps the saved one). Portainer is shown installed by a stand-in feature list.
await page.route(/\/phe\/host\/features$/, async (r) => {
  const res = await r.fetch(); const j = await res.json()
  for (const f of j.features) if (f.id === 'portainer') f.on = true
  await r.fulfill({ json: j })
})
let sent: any = null
await page.route(/\/phe\/host\/features\/portainer$/, async (r) => { sent = r.request().postDataJSON(); await r.fulfill({ status: 202, json: { id: 'aa11bb22cc33', kind: 'enable', feature: 'portainer', state: 'done', log: [] } }) })
await page.route(/\/phe\/host\/jobs\/aa11bb22cc33/, (r) => r.fulfill({ json: { id: 'aa11bb22cc33', kind: 'enable', feature: 'portainer', state: 'done', log: [] } }))
await page.reload()
await page.waitForSelector('[data-test=feature-details-portainer]', { timeout: 30000 })
await page.click('[data-test=feature-details-portainer]')
await page.click('[data-test=feature-edit-portainer]')
await page.waitForSelector('[data-test=feature-settings]')
await page.waitForSelector('[data-test=feature-sheet]', { state: 'hidden' })
await page.waitForTimeout(400) // the dialog's opening
assert.match(await page.textContent('[data-test=feature-settings-ok]') || '', /Save/, 'an installed feature saves, not installs')
assert.match(await page.textContent('[data-test=feature-settings]') || '', /Leave empty to keep the current one/)
await page.screenshot({ path: `${OUT}/features-edit.png` })
await page.click('[data-test=feature-settings-ok]')
for (let i = 0; i < 20 && !sent; i++) await page.waitForTimeout(250)
assert.deepEqual(sent, { settings: {} }, 'the empty password is not sent as a new one')
await page.unroute(/\/phe\/host\/features$/); await page.unroute(/\/phe\/host\/features\/portainer$/); await page.unroute(/\/phe\/host\/jobs\/aa11bb22cc33/)
console.log('features settings ok')

// Android parked by its bridge (nobody watching): "Parked", not a failure. Shown by stand-in answers: a board here has no binder.
await page.route(/\/phe\/host\/features$/, async (r) => {
  const res = await r.fetch(); const j = await res.json()
  for (const f of j.features) if (f.id === 'android') { f.on = true; f.fits = true }
  await r.fulfill({ json: j })
})
await page.route(/\/phe\/host\/features\/status$/, async (r) => {
  const res = await r.fetch(); const j = await res.json()
  j.features.push({ id: 'android', state: 'parked', message: "Parked while nobody uses it: it starts again when it's opened", containers: [
    { name: 'phe-redroid', service: 'redroid', state: 'parked', exitCode: 137, startedAt: new Date(Date.now() - 3 * 3600e3).toISOString() },
    { name: 'phe-dockerproxy', service: 'dockerproxy', state: 'running', startedAt: new Date(Date.now() - 3 * 3600e3).toISOString() },
    { name: 'phe-android', service: 'android', state: 'running', startedAt: new Date(Date.now() - 3 * 3600e3).toISOString() }] })
  await r.fulfill({ json: j })
})
await page.reload()
await page.waitForSelector('[data-test=feature-android][data-state=parked]', { timeout: 30000 })
assert.match(await page.textContent('[data-test=feature-android]') || '', /Parked: starts when it is opened/)
await page.click('[data-test=feature-details-android]')
assert.match(await page.textContent('[data-test=feature-health-android]') || '', /Parked[\s\S]*phe-redroid · parked/)
assert.equal(await page.locator('[data-test=feature-logs-android]').count(), 0, 'no logs for a parked feature')
await page.screenshot({ path: `${OUT}/features-parked-sheet.png` })
await page.emulateMedia({ colorScheme: 'dark' })
await page.screenshot({ path: `${OUT}/features-parked-sheet-dark.png` })
await page.emulateMedia({ colorScheme: 'light' })
await page.getByRole('button', { name: 'Close' }).click()
await page.unroute(/\/phe\/host\/features$/); await page.unroute(/\/phe\/host\/features\/status$/)
console.log('features parked ok')

// Activity: the board's processor, memory and processes, from the host manager, refreshed while open
await page.goto(BASE + '/#/settings/activity')
await page.waitForSelector('[data-test=activity-processes] tbody tr', { timeout: 30000 })
assert.match(await page.textContent('[data-test=activity-cpu]') || '', /\d%/, 'the processor use shows')
assert.match(await page.textContent('[data-test=activity-memory]') || '', /GB|MB/, 'the memory use shows')
assert(await page.locator('[data-test=activity-processes] tbody tr').count() > 3, 'the processes are listed')
await page.waitForTimeout(4500) // two refreshes: the graphs have points
assert((await page.locator('.ph-act__graph polyline').first().getAttribute('points') || '').split(' ').length >= 2, 'the graph grows')
await page.fill('input[data-test=activity-search], [data-test=activity-search] input', 'phecloud')
assert(await page.locator('[data-test=activity-processes] tbody tr').count() >= 1, 'search finds Cloud Companion')
assert.match(await page.textContent('[data-test=activity-processes] tbody') || '', /phe-cloud/, 'its container is named')
await page.fill('input[data-test=activity-search], [data-test=activity-search] input', '')
await page.screenshot({ path: `${OUT}/activity.png`, fullPage: true })
await page.emulateMedia({ colorScheme: 'dark' })
await page.screenshot({ path: `${OUT}/activity-dark.png`, fullPage: true })
await page.setViewportSize({ width: 400, height: 900 })
await page.screenshot({ path: `${OUT}/activity-narrow.png`, fullPage: true })
console.log('activity ok')
assert.deepEqual(errors, [], 'no page errors')
await browser.close()
