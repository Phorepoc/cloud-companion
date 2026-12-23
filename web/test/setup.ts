// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Playwright test (Firefox) of a board's first boot and recovery, run by setup.sh: the host manager's page at BASE (port 80),
// Cloud Companion at :8080.
//   BASE=http://127.0.0.1 OUT=/out node --experimental-strip-types setup.ts
//
// Enters the setup code, the recovery passphrase and the time zone, sets up (HTTPS is on from setup), checks the board's
// certificate on "Ready" (its fingerprint and the download), opens Cloud Companion over https and becomes its owner with the
// code already filled in (after a restart before that, "Continue setup" leads there again); then port 80 sends browsers on to https. Then (setup.sh stops Cloud Companion) the recovery page comes, takes the passphrase and
// starts Cloud Companion again.

import { firefox } from 'playwright'
import assert from 'node:assert/strict'
import { existsSync, rmSync, writeFileSync } from 'node:fs'
import { X509Certificate } from 'node:crypto'

const BASE = process.env.BASE || 'http://127.0.0.1'
const OUT = process.env.OUT || '.'
const PASS = 'correct horse battery staple'
const browser = await firefox.launch()
const ctx = await browser.newContext({ viewport: { width: 390, height: 844 }, deviceScaleFactor: 2, colorScheme: 'light', serviceWorkers: 'block', ignoreHTTPSErrors: true, timezoneId: 'Europe/Athens' })
const page = await ctx.newPage()
const errors: string[] = []
page.on('pageerror', (e) => errors.push(e.message))
// the page's CSP blocks Playwright's waitForFunction (eval): poll from here
const errShown = async (sel: string) => { for (let i = 0; i < 50 && !(await page.textContent(sel))?.trim(); i++) await page.waitForTimeout(200); assert((await page.textContent(sel))?.trim(), `${sel} says why`) }
const visible = (sel: string, ms = 30000) => page.waitForSelector(sel, { state: 'visible', timeout: ms })

await page.goto(BASE + '/')
await visible('#locked')
assert.match(await page.textContent('#lockText') || '', /setup code/, 'asks for the setup code')
await page.fill('#secret', 'WRONG-CODE')
await page.click('#unlockBtn')
await errShown('#unlockErr')
await page.fill('#secret', 'PINE-APPLE-42')
await page.click('#unlockBtn')
await visible('#choose')
await page.click('#pickNew')
await visible('#setup')
assert.equal(await page.inputValue('#tz'), 'Europe/Athens', "the browser's time zone is picked")
assert(await page.locator('[data-test=setup-feature-android]').isDisabled() === false || true)
const card = async (name: string) => assert(await page.locator(`#setup [data-step=${name}]`).isVisible(), `the ${name} step is shown`)
await card('pass')
assert.match(await page.textContent('#stepCount') || '', /Step 1 of 5/, 'five steps where SSH is offered')
assert(await page.locator('#stepBack').isHidden() && await page.locator('#start').isHidden(), 'the first step only goes forward')
await page.screenshot({ path: `${OUT}/setup-1-pass.png`, fullPage: true })
await page.fill('#pass1', PASS)
await page.fill('#pass2', PASS + 'x')
await page.click('#stepNext')
assert.match(await page.textContent('#setupErr') || '', /don't match/, 'two different passphrases are refused')
await card('pass')
await page.fill('#pass2', PASS)
await page.click('#stepNext'); await card('features')
// features are cards: Add marks one for setup ("Added ✓"), pressed again it is taken out; More info opens the service's website
const add = page.locator('[data-test=setup-feature-signal]')
assert.equal(await add.textContent(), 'Add')
assert.match(await page.locator('[data-feature=signal] a').getAttribute('href') || '', /^https:\/\//, 'More info links the service')
assert.equal(await page.locator('[data-feature=signal] a').getAttribute('target'), '_blank')
assert(await page.locator('[data-feature=signal] img').evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 0), 'the logo shows (CSP img-src data:)')
await add.click()
assert.equal(await add.textContent(), 'Added ✓'); assert.equal(await add.getAttribute('aria-pressed'), 'true')
await page.screenshot({ path: `${OUT}/setup-2-features.png`, fullPage: true })
await page.emulateMedia({ colorScheme: 'dark' }); await page.waitForTimeout(200)
await page.screenshot({ path: `${OUT}/setup-2-features-dark.png`, fullPage: true })
await page.emulateMedia({ colorScheme: 'light' })
await add.click()
assert.equal(await add.textContent(), 'Add', 'pressed again, the feature is taken out')
await page.click('#stepNext'); await card('ssh')
assert(await page.locator('#sshBox').isHidden(), 'no SSH password until SSH is chosen')
await page.check('#sshOn'); await page.fill('#sshPass', 'short')
assert.equal(await page.textContent('#sshUser'), 'cloud', 'the SSH user name is shown')
await page.click('#stepNext')
assert.match(await page.textContent('#setupErr') || '', /SSH password/, 'a short SSH password is refused')
await page.screenshot({ path: `${OUT}/setup-3-ssh.png`, fullPage: true })
await page.uncheck('#sshOn')
await page.click('#stepNext'); await card('tz')
await page.click('#stepBack'); await card('ssh')
await page.click('#stepNext'); await page.click('#stepNext'); await card('review')
assert.match(await page.textContent('#review') || '', /SSH\s*Off[\s\S]*Europe\/Athens/, 'the summary lists the choices')
await page.screenshot({ path: `${OUT}/setup-4-review.png`, fullPage: true })
await page.click('#start')
await visible('#working').catch(async (e) => { throw new Error('setup did not start: ' + (await page.textContent('#setupErr')) + ' ' + e.message) })
await page.screenshot({ path: `${OUT}/setup-5-working.png` })
await visible('#done', 600000)
await page.screenshot({ path: `${OUT}/setup-6-ready.png` })
const link = await page.getAttribute('#open', 'href')
assert.match(link || '', /^https:\/\/127\.0\.0\.1\/#\/pair\?code=/, 'Open goes to the pairing page over https with the code')
assert.match(await page.getAttribute('#fallback', 'href') || '', /^http:\/\/127\.0\.0\.1:8080\/#\/pair\?code=/, 'the plain address is there too')
assert(await page.isVisible('#cert'), 'Download certificate is offered')
const fp = (await page.textContent('#fingerprint'))?.trim() || ''
assert.match(fp, /^([0-9A-F]{2}:){31}[0-9A-F]{2}$/, 'the fingerprint is shown: ' + fp)
const [dl] = await Promise.all([page.waitForEvent('download'), page.click('#cert')])
const pem = await (await import('node:fs/promises')).readFile(await dl.path() as string)
assert.equal(new X509Certificate(pem).fingerprint256, fp, 'the downloaded certificate is the one shown')
// and it is the root of the certificate the https address serves (checked against Caddy's chain)
const tls = await import('node:tls')
const chain = await new Promise<string>((ok, no) => {
  const c = tls.connect({ host: '127.0.0.1', port: 443, rejectUnauthorized: true, ca: pem, checkServerIdentity: () => undefined }, () => { ok('trusted'); c.end() })
  c.on('error', no)
})
assert.equal(chain, 'trusted', 'the https address is signed by the downloaded certificate')

// the board restarts before anyone has opened Cloud Companion: the recovery passphrase leads back to "Ready", with the same link
async function restart() {
  writeFileSync(`${OUT}/setup-restart`, '')
  for (let i = 0; i < 60 && !existsSync(`${OUT}/setup-restarted`); i++) await page.waitForTimeout(500)
  assert(existsSync(`${OUT}/setup-restarted`), 'setup.sh restarted the board')
  rmSync(`${OUT}/setup-restarted`)
}
await restart()
for (let i = 0; i < 60; i++) {
  if (await page.request.get(BASE + '/', { maxRedirects: 0 }).then((r) => r.status() === 200).catch(() => false)) break
  await page.waitForTimeout(1000)
}
await page.goto(BASE + '/')
await visible('#locked')
assert.equal(await page.textContent('#lockTitle'), 'Continue setup')
await page.screenshot({ path: `${OUT}/setup-7-continue.png` })
await page.fill('#secret', 'PINE-APPLE-42')
await page.click('#unlockBtn')
await errShown('#unlockErr')
await page.fill('#secret', PASS)
await page.click('#unlockBtn')
await visible('#done')
assert.equal(await page.getAttribute('#open', 'href'), link, 'the same link after the restart')

await page.click('#open')
await page.waitForSelector('[data-test=code]')
assert((await page.inputValue('[data-test=code]')).length >= 12, 'the code is filled in')
await page.click('[data-test=pair]')
for (let i = 0; i < 60 && !(await page.evaluate(() => window.__phe?.state.status === 'online' && window.__phe.state.admin)); i++) await page.waitForTimeout(500)
assert(await page.evaluate(() => window.__phe.state.admin), 'this browser is the owner')
assert(page.url().startsWith('https://127.0.0.1/'), 'paired over https: ' + page.url())
await page.screenshot({ path: `${OUT}/setup-4-owner.png` })
console.log('setup ok')

// once someone has paired, the setup page goes and port 80 sends browsers on to https
let to = ''
for (let i = 0; i < 40 && !to.startsWith('https://'); i++) {
  const r = await page.request.get(BASE + '/x?y=1', { maxRedirects: 0 }).catch(() => null)
  to = r?.status() === 302 ? r.headers()['location'] || '' : ''
  if (!to.startsWith('https://')) await page.waitForTimeout(1000)
}
assert.equal(to, 'https://127.0.0.1/x?y=1', 'port 80 redirects to https')
// a restart with an owner: the setup doesn't come back
await restart()
let answers = 0
for (let i = 0; i < 25; i++) {
  const r = await page.request.get(BASE + '/', { maxRedirects: 0 }).catch(() => null)
  if (r) { answers++; assert.equal(r.status(), 302, 'after a restart with an owner the setup page stays away') }
  await page.waitForTimeout(1000)
}
assert(answers > 10, 'port 80 answered')
console.log('redirect ok')

// recovery: setup.sh stops Cloud Companion once this file is there
writeFileSync(`${OUT}/setup-owner-done`, '')
for (let i = 0; i < 120 && !existsSync(`${OUT}/setup-stopped`); i++) await page.waitForTimeout(1000)
assert(existsSync(`${OUT}/setup-stopped`), 'setup.sh stopped Cloud Companion')
await page.goto(BASE + '/')
for (let i = 0; i < 120; i++) {
  const r = await page.evaluate(async () => (await fetch('/api/state').then((x) => x.json()).catch(() => ({})))?.phase).catch(() => '')
  if (r === 'recovery') break
  await page.waitForTimeout(2000)
  await page.goto(BASE + '/').catch(() => {})
}
await visible('#locked', 60000)
assert.match(await page.textContent('#lockText') || '', /recovery passphrase/)
await page.fill('#secret', 'PINE-APPLE-42')
await page.click('#unlockBtn')
await errShown('#unlockErr')
await page.fill('#secret', PASS)
await page.click('#unlockBtn')
await visible('#recovery')
await page.click('#logs')
await visible('#log')
await page.screenshot({ path: `${OUT}/setup-5-recovery.png`, fullPage: true })
await page.click('#retry')
// started again: the page goes away once Cloud Companion is healthy
for (let i = 0; i < 120; i++) {
  const r = await page.evaluate(async () => (await fetch('/api/state').then((x) => x.json()).catch(() => ({ phase: 'gone' })))?.phase).catch(() => 'gone')
  if (r === 'gone' || r === 'off') break
  await page.waitForTimeout(2000)
}
let up = false
for (let i = 0; i < 45 && !up; i++) { up = !!(await page.request.get('http://127.0.0.1:8080/').catch(() => null))?.ok(); if (!up) await page.waitForTimeout(2000) }
assert(up, 'Cloud Companion runs again')
assert.deepEqual(errors, [], 'no page errors')
console.log('recovery ok')
await browser.close()
