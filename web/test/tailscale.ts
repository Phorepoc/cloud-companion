// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Playwright test (Firefox) of Settings, Tailscale, run by tailscale.sh: the owner installs it, signs in by the link or with an auth
// key, and the page follows by itself what happens on Tailscale's side, which this test plays by writing the daemon's answers in
// FAKE. Every state is screenshotted at phone width (OUT/tailscale-*.png); SHOTS=all: phone and computer, light and dark.
//   BASE=http://127.0.0.1:8080 OUT=/out CODE=... node --experimental-strip-types tailscale.ts

import { firefox } from 'playwright'
import assert from 'node:assert/strict'
import { renameSync, writeFileSync } from 'node:fs'

const BASE = process.env.BASE || 'http://127.0.0.1:8080'
const OUT = process.env.OUT || '.'
const CODE = process.env.CODE || ''
const FAKE = process.env.FAKE || '/fake'
const PHONE = { width: 390, height: 844 }, COMPUTER = { width: 1280, height: 900 }

// what the daemon says (`tailscale status --json`)
const LOGIN = 'https://login.tailscale.com/a/1a2b3c4d5e6f'
const DOMAIN = 'cloud-companion.tail1234.ts.net'
const put = (file: string, v: unknown) => {
  writeFileSync(`${FAKE}/.t`, typeof v === 'string' ? v : JSON.stringify(v))
  renameSync(`${FAKE}/.t`, `${FAKE}/${file}`)
}
const out = { BackendState: 'NeedsLogin', AuthURL: '', Self: { DNSName: '', Online: false }, Health: ['Tailscale is stopped.'] }
const inDays = (n: number) => new Date(Date.now() + n * 864e5).toISOString()
const machine = (more: object = {}, self: object = {}, magic = true) => ({
  BackendState: 'Running', AuthURL: '', Health: [],
  Self: { DNSName: DOMAIN + '.', UserID: 7, TailscaleIPs: ['100.101.102.103', 'fd7a:115c:a1e0::1'], Online: true, KeyExpiry: inDays(180), ...self },
  User: { 7: { LoginName: 'anna@example.com' } }, CurrentTailnet: { Name: 'example.com', MagicDNSEnabled: magic }, ...more,
})
const connected = machine({ CertDomains: [DOMAIN] })
put('status.json', out); put('signed-out.json', out); put('serve.json', {}); put('domain', DOMAIN); put('cert-error', '')
put('waiting.json', { ...out, AuthURL: LOGIN, Health: [] })
put('signed-in.json', connected)

const browser = await firefox.launch()
const ctx = await browser.newContext({ viewport: PHONE, colorScheme: 'light', serviceWorkers: 'block', locale: 'en-GB' })
await ctx.addInitScript(() => localStorage.setItem('phecloud-theme', 'system')) // the page in light and in dark (Settings is dark otherwise)
const page = await ctx.newPage()
const errors: string[] = []
page.on('pageerror', (e) => errors.push(e.message))
process.on('uncaughtException', async (e) => {
  await page.screenshot({ path: `${OUT}/tailscale-failed.png` }).catch(() => {})
  console.error('state:', await page.locator('[data-test=tailscale]').getAttribute('data-state').catch(() => ''), 'page errors:', errors.slice(-3))
  console.error(e); process.exit(1)
})
const visible = (t: string, ms = 30000) => page.waitForSelector(`[data-test=${t}]`, { state: 'visible', timeout: ms })
const is = (state: string, https = '') => page.waitForSelector(`[data-test=tailscale][data-state=${state}]${https && `[data-https=${https}]`}`, { timeout: 30000 })
// page.waitForFunction is refused by the app's content policy in Firefox: evaluate() is not
async function until(what: string, ok: () => boolean) {
  for (let i = 0; i < 120; i++) { if (await page.evaluate(ok).catch(() => false)) return; await page.waitForTimeout(250) }
  throw new Error('never: ' + what)
}
const field = (t: string) => page.locator(`input[data-test=${t}], [data-test=${t}] input`).first()
const text = (t: string) => page.locator(`[data-test=${t}]`).first().innerText()
const looks = process.env.SHOTS === 'all'
  ? ([['phone', 'light'], ['phone', 'dark'], ['computer', 'light'], ['computer', 'dark']] as const) : ([['phone', 'light']] as const)
let n = 0
async function shot(name: string) {
  n++
  for (const [size, scheme] of looks) {
    await page.emulateMedia({ colorScheme: scheme })
    await page.setViewportSize(size === 'phone' ? PHONE : COMPUTER)
    await page.waitForTimeout(400) // the theme's and the dialog's fades, for the picture only
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${name}: wider than the ${size}`)
    await page.screenshot({ path: `${OUT}/tailscale-${String(n).padStart(2, '0')}-${name}-${size}-${scheme}.png` })
  }
  await page.emulateMedia({ colorScheme: 'light' })
  await page.setViewportSize(PHONE)
}

await page.goto(`${BASE}/#/pair?code=${CODE}`)
await page.click('[data-test=pair]')
await until('signed in', () => !!window.__phe?.state.admin)
await page.click('[data-test=account-skip]')
await until('past the account', () => !document.querySelector('[data-test=account-skip]'))

// not installed: what it is, then one button
await page.goto(`${BASE}/#/settings/tailscale`)
await is('off')
await visible('ts-install')
await shot('install')
await page.click('[data-test=ts-install]')
await is('signed-out')

// sign in by the link: the board's own name is suggested; the page has the link and the same as a code
await visible('ts-form')
assert.equal(await field('ts-name').inputValue(), 'cloud-companion')
await shot('connect')
await field('ts-name').fill('not a name')
await page.click('[data-test=ts-connect]')
await visible('ts-error')
assert.match(await text('ts-error'), /lowercase letters/)
await field('ts-name').fill('cloud-companion')
await page.click('[data-test=ts-connect]')
await is('waiting')
assert.equal(await page.locator('[data-test=ts-open-login]').getAttribute('href'), LOGIN)
assert.match(await page.locator('[data-test=ts-qr]').getAttribute('src') || '', /^data:image\/png;base64,/)
assert.ok(await page.locator('[data-test=ts-qr]').evaluate((i: HTMLImageElement) => i.naturalWidth > 50), 'the code is a picture')
await shot('waiting')

// the link stops working: a new one, on one button
put('status.json', { ...out, AuthURL: LOGIN, Health: ['You are logged out. The last login error was: auth path not found'] })
await is('link-expired')
assert.equal(await page.locator('[data-test=ts-qr]').count(), 0)
await shot('link-expired')
await page.click('[data-test=ts-connect]')
await is('waiting')

// signed in there: the page goes on by itself through approval, MagicDNS and HTTPS
put('status.json', machine({ BackendState: 'NeedsMachineAuth' }, { Online: false }))
await is('approval')
await shot('approval')
put('status.json', machine({}, {}, false))
await is('connected', 'magicdns-off')
assert.equal(await page.locator('[data-test=ts-open-dns]').getAttribute('href'), 'https://console.tailscale.com/admin/dns')
assert.match(await text('ts-phone'), /100\.101\.102\.103:7400/)
await shot('magicdns-off')
put('status.json', machine())
await is('connected', 'https-off')
assert.equal(await page.locator('[data-test=ts-https-steps] .is-done').count(), 1)
put('cert-error', '500 Internal Server Error: 429 urn:ietf:params:acme:error:rateLimited: too many certificates already issued')
put('status.json', connected)
await is('connected', 'failed')
assert.match(await text('ts-https-error'), /too many certificates/)
await shot('certificate-failed')

// a new name is a new address, with a certificate of its own
put('cert-error', '')
await page.click('[data-test=ts-rename]')
await visible('ts-dialog')
await field('ts-new-name').fill('home')
await shot('rename')
await page.click('[data-test=ts-confirm]')
await is('connected', 'ready')
assert.equal(await text('ts-url'), 'https://home.tail1234.ts.net')
assert.equal(await page.locator('[data-test=ts-open]').getAttribute('href'), 'https://home.tail1234.ts.net')
assert.match(await text('ts-account'), /anna@example\.com/)
assert.match(await text('ts-tailnet'), /example\.com/)
assert.match(await text('ts-phone'), /home\.tail1234\.ts\.net:7400/)
await page.click('[data-test=ts-copy]')
await until('copied', () => !!document.querySelector('[data-test=ts-copy]')?.textContent?.includes('Copied'))
await until('the toast is gone', () => !document.querySelector('[data-test=toasts] > *'))
await shot('connected')

// the sign-in is about to end, the internet is away, the sign-in has ended
put('domain', DOMAIN)
put('status.json', machine({ CertDomains: [DOMAIN] }, { KeyExpiry: inDays(5) }))
await visible('ts-expiring')
await shot('expiring')
await page.click('[data-test=ts-renew]')
await visible('ts-dialog')
await page.keyboard.press('Escape')
put('status.json', machine({ CertDomains: [DOMAIN] }, { Online: false }))
await is('offline')
assert.match(await text('ts-home'), /HTTPS is turned off in Settings, Features/, 'this board has no HTTPS of its own')
await shot('offline')
put('status.json', machine({ BackendState: 'NeedsLogin' }, { KeyExpiry: inDays(-1) }))
await is('expired')
await shot('expired')
await page.click('[data-test=ts-connect]')
await is('waiting')

// out, and in again with an auth key: a wrong one is said so, neither is shown
await page.click('[data-test=ts-cancel]')
await is('signed-out')
await page.click('[data-test=ts-use-key]')
await field('ts-key').fill('tskey-auth-wrong')
await page.click('[data-test=ts-connect]')
await visible('ts-error')
assert.match(await text('ts-error'), /didn't accept that auth key/)
assert.doesNotMatch(await page.content(), /tskey-auth/)
assert.equal(await field('ts-key').inputValue(), '')
await shot('auth-key')
await field('ts-key').fill('tskey-auth-good')
await page.click('[data-test=ts-connect]')
await is('connected', 'ready')
await page.click('[data-test=ts-disconnect]')
await visible('ts-dialog')
await shot('disconnect')
await page.click('[data-test=ts-confirm]')
await is('signed-out')

// Features says that it isn't connected, and leads here
await page.goto(`${BASE}/#/settings/features`)
await until('Features says so', () => /Not connected yet/.test(document.querySelector('[data-test=feature-tailscale]')?.textContent || ''))
await page.click('[data-test=feature-details-tailscale]')
await page.click('[data-test=feature-open-tailscale]')
await is('signed-out')

assert.deepEqual(errors, [], 'no page errors')
console.log('tailscale page ok')
await browser.close()
