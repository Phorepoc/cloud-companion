// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// The board's own certificate, with certrenew.sh (which starts and restarts Caddy between the phases):
//   PHASE=before|after|kept   what Caddy serves on the stack's network, read with Node's TLS
//   PHASE=renewal BROWSER=firefox|chromium CODE=ABCD-EFGH   a browser through a renewal
//
// The renewal, through the screen: the browser is told to accept the one certificate there is (Firefox: its warning page,
// "Advanced", "Accept the Risk and Continue"; Chromium, which shows no page to go past without a window: by that certificate's
// key). It pairs, the certificate is renewed, and Caddy starts again, so nothing of the old connection is left. The open page
// then says why it is not connected, and "Try again" ends at the browser's own certificate error, not at the app's saved
// copy and not at a blank failure. In Firefox the new certificate is accepted there and the app connects again.

import { firefox, chromium, type Page } from 'playwright'
import assert from 'node:assert/strict'
import tls from 'node:tls'
import { X509Certificate, createHash } from 'node:crypto'
import { existsSync, readFileSync, writeFileSync } from 'node:fs'

const OUT = process.env.OUT || '.'
const PHASE = process.env.PHASE || ''
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)
const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

/** The certificate a server gives a new connection that asks for a name. */
const leaf = (host: string, name: string) => new Promise<X509Certificate>((res, rej) => {
  const s = tls.connect({ host, port: 443, servername: name, rejectUnauthorized: false }, () => { const c = s.getPeerX509Certificate(); s.end(); c ? res(c) : rej(new Error('no certificate')) })
  s.on('error', rej)
})
const days = (c: X509Certificate) => (Date.parse(c.validTo) - Date.parse(c.validFrom)) / 86400000
const KEPT = `${OUT}/certrenew-kept.json`
const kept = (): Record<string, string> => (existsSync(KEPT) ? JSON.parse(readFileSync(KEPT, 'utf8')) : {})

if (PHASE === 'before') {
  // a board set up before: a certificate of 12 hours
  const c = await leaf('caddy', 'caddy')
  assert(days(c) < 1, `the old configuration's certificate lasts ${days(c)} days`)
  writeFileSync(KEPT, JSON.stringify({ caddy: c.fingerprint256 }))
  step(`before: a certificate of ${(days(c) * 24).toFixed(0)} hours`)
} else if (PHASE === 'after') {
  const root = new X509Certificate(readFileSync(`${OUT}/certrenew-root.crt`))
  // the update itself brings no warning: the certificate the browser accepted is still the one served
  const old = await leaf('caddy', 'caddy')
  assert.equal(old.fingerprint256, kept().caddy, 'the update replaced the certificate that was being served')
  // a certificate made from now on (the old one's turn comes when it is renewed)
  const c = await leaf('caddy', 'cloud-companion.local')
  assert(days(c) >= 800 && days(c) <= 825, `a new certificate lasts ${days(c)} days: over two years and at most 825 (Apple's limit) was expected`)
  assert(c.checkIssued(root) && c.verify(root.publicKey), 'the new certificate is not signed by the root people have installed')
  assert(/DNS:cloud-companion\.local/.test(c.subjectAltName || ''), `the certificate is for ${c.subjectAltName}`)
  assert(!c.ca, 'a server certificate that can sign others')
  writeFileSync(KEPT, JSON.stringify({ ...kept(), board: c.fingerprint256 }))
  step(`after: a certificate of ${days(c).toFixed(0)} days, signed by the same root`)
} else if (PHASE === 'kept') {
  const c = await leaf('caddy', 'cloud-companion.local')
  assert.equal(c.fingerprint256, kept().board, 'Caddy started again and serves another certificate: the browser would warn again')
  step('kept: the same certificate after Caddy started again')
} else if (PHASE === 'renewal') {
  const BASE = 'https://renew'
  const CODE = process.env.CODE
  const which = process.env.BROWSER || 'firefox'
  assert(CODE, 'CODE (a pairing code from `phecloud paircode --manage`) is required')
  const now = async () => (await leaf('renew', 'renew')).fingerprint256
  const first = await leaf('renew', 'renew')
  // Chromium: only the certificate there is now counts, by its key (a renewed one has a new key)
  const args = which === 'firefox' ? [] : ['--ignore-certificate-errors-spki-list=' + createHash('sha256').update(first.publicKey.export({ type: 'spki', format: 'der' })).digest('base64')]
  const ctx = await (which === 'firefox' ? firefox : chromium).launchPersistentContext(`/tmp/profile-${which}`, { args, ignoreHTTPSErrors: false, viewport: { width: 1280, height: 900 } })
  const page: Page = ctx.pages()[0] || await ctx.newPage()
  const errors: string[] = []
  page.on('pageerror', (e) => errors.push(e.message))
  const until = async (f: () => boolean | Promise<boolean>, what: string, tries = 100) => { for (let i = 0; !(await f()); i++) { assert(i < tries, what); await page.waitForTimeout(200) } }
  const status = () => page.evaluate(() => (window as unknown as { __phe?: { state: { status: string } } }).__phe?.state.status || '').catch(() => '')
  // Firefox's own warning page, gone past by hand as a person does
  const warned = async () => /Warning|Risk/.test(await page.title().catch(() => ''))
  const accept = async () => { await page.click('#advancedButton'); await page.click('#exceptionDialogButton') }

  const opened = await page.goto(BASE).then(() => '', (e) => String(e.message))
  if (which === 'firefox') {
    assert(/SEC_ERROR_UNKNOWN_ISSUER/.test(opened), `a certificate nobody accepted yet: ${opened || 'the page opened'}`)
    await accept()
  } else assert.equal(opened, '')
  await page.fill('[data-test=code]', CODE)
  await page.click('[data-test=pair]')
  await page.waitForSelector('[data-test=classic]')
  await until(async () => (await status()) === 'online', 'the paired browser is connected')
  assert.equal(await page.locator('[data-test=away]').count(), 0, 'connected, and the page says the server is away')
  step(`${which}: accepted the certificate, paired and connected`)

  // the renewal: a new connection gets another certificate (each look is a connection, which is what makes Caddy renew it)
  for (let i = 0; (await now()) === first.fingerprint256; i++) { assert(i < 40, 'the certificate was not renewed in 200 s'); await sleep(5000) }
  assert.equal(await status(), 'online', 'the open page lost its connection at the renewal itself')
  step(`${which}: the certificate was renewed; the open page is still connected`)
  // Caddy starts again (certrenew.sh): the connection is cut, and a new one meets the new certificate
  writeFileSync(`${OUT}/certrenew-flag-need`, '1')
  await until(() => existsSync(`${OUT}/certrenew-flag-done`), 'Caddy was started again', 300)
  await page.waitForSelector('[data-test=away]', { timeout: 60000 })
  const title = (await page.textContent('[data-test=away-title]')) || ''
  const text = (await page.textContent('[data-test=away-text]')) || ''
  assert.match(title, /Can.t reach your server/, title)
  assert.match(text, /certificate/, text)
  assert.match(text, /Try again/, text)
  assert.notEqual(await status(), 'online')
  await page.screenshot({ path: `${OUT}/certrenew-${which}-1-away.png` })
  step(`${which}: the page says why it is not connected: "${title}"`)

  // "Try again": the browser is asked for the server itself and shows its own word on the certificate
  const failed: string[] = []
  page.on('requestfailed', (r) => { if (r.isNavigationRequest()) failed.push(r.failure()?.errorText || '') })
  await page.click('[data-test=away-retry]')
  if (which === 'firefox') {
    await until(warned, 'Firefox shows its certificate warning')
    assert.match(page.url(), /[?&]direct=/, page.url())
    await page.screenshot({ path: `${OUT}/certrenew-firefox-2-warning.png` })
    step('firefox: "Try again" ends at the browser\'s certificate warning')
    await accept()
    await page.waitForSelector('[data-test=classic]')
    await until(async () => (await status()) === 'online', 'connected again once the new certificate is accepted')
    assert(!/direct=/.test(page.url()), `the address keeps its mark: ${page.url()}`)
    assert.equal(await page.locator('[data-test=away]').count(), 0)
    await page.screenshot({ path: `${OUT}/certrenew-firefox-3-back.png` })
    step('firefox: the new certificate accepted there, the app is connected again')
  } else {
    // Chromium registered the service worker (the certificate counted as good): the saved copy must not answer this, and
    // the failure must be the certificate's, which is where Chrome shows its warning
    await until(() => failed.length > 0, 'the navigation fails at the browser')
    assert.match(failed[0], /ERR_CERT_AUTHORITY_INVALID/, `"Try again" failed with ${failed[0]}: the browser's certificate error was expected`)
    step(`chromium: "Try again" ends at the browser's certificate error (${failed[0]})`)
  }
  assert.deepEqual(errors, [], 'page errors')
  await ctx.close()
} else assert.fail('PHASE is before, after, kept or renewal')
