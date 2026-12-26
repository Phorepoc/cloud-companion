// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Playwright test (Chromium) of a board's first boot with Tailscale added, run by setuptailscale.sh: the whole connection in the
// setup page, with everything that can interrupt it, up to the owner at the Tailscale address. This test plays Tailscale's side by
// writing the daemon's answers in FAKE. Then the address at home, with a passkey of its own, while Tailscale fails in every way.
// The first boot without Tailscale is setup.ts. SHOTS=all: every state for phone and computer, light and dark (OUT/setupts-*.png).
//   OUT=/out FAKE=/fake node --experimental-strip-types setuptailscale.ts

import { chromium } from 'playwright'
import assert from 'node:assert/strict'
import { createHash, X509Certificate } from 'node:crypto'
import { existsSync, renameSync, rmSync, writeFileSync } from 'node:fs'
import { connect } from 'node:tls'

const OUT = process.env.OUT || '.'
const FAKE = process.env.FAKE || '/fake'
const PASS = 'correct horse battery staple'
const SETUP = 'http://cloud-companion.local', HOME = 'https://cloud-companion.local', TAILNET = 'https://cloud-companion.tail1234.ts.net'
const DOMAIN = 'cloud-companion.tail1234.ts.net', LOGIN = 'https://login.tailscale.com/a/1a2b3c4d5e6f'
const PHONE = { width: 390, height: 844 }, COMPUTER = { width: 1280, height: 900 }

// what the daemon says (`tailscale status --json`)
const put = (file: string, v: unknown) => {
  writeFileSync(`${FAKE}/.t`, typeof v === 'string' ? v : JSON.stringify(v))
  renameSync(`${FAKE}/.t`, `${FAKE}/${file}`)
}
const inDays = (n: number) => new Date(Date.now() + n * 864e5).toISOString()
const out = { BackendState: 'NeedsLogin', AuthURL: '', Self: { DNSName: '', Online: false }, Health: [] as string[] }
const machine = (more: object = {}, self: object = {}, magic = true) => ({
  BackendState: 'Running', AuthURL: '', Health: [],
  Self: { DNSName: DOMAIN + '.', UserID: 7, TailscaleIPs: ['100.101.102.103'], Online: true, KeyExpiry: inDays(180), ...self },
  User: { 7: { LoginName: 'anna@example.com' } }, CurrentTailnet: { Name: 'example.com', MagicDNSEnabled: magic }, ...more,
})
const connected = machine({ CertDomains: [DOMAIN] })
const waiting = { ...out, AuthURL: LOGIN }
put('status.json', out); put('signed-out.json', out); put('serve.json', {}); put('domain', DOMAIN); put('cert-error', '')
put('waiting.json', waiting); put('signed-in.json', connected)

// the certificates that Caddy serves under the two names, told to the browser as trusted: the board's own on the owner's devices,
// and Tailscale's from a public authority
const key = (name: string, port: number) => new Promise<string>((ok, no) => {
  const c = connect({ host: '127.0.0.1', port, servername: name, rejectUnauthorized: false }, () => {
    ok(createHash('sha256').update(new X509Certificate(c.getPeerCertificate().raw).publicKey.export({ type: 'spki', format: 'der' })).digest('base64'))
    c.end()
  })
  c.on('error', no)
})
const keys = [await key('cloud-companion.local', 443), await key(DOMAIN, 8444)]
const browser = await chromium.launch({ args: [`--host-resolver-rules=MAP ${DOMAIN}:443 127.0.0.1:8444`, '--ignore-certificate-errors-spki-list=' + keys.join(',')] })
const ctx = await browser.newContext({ viewport: PHONE, colorScheme: 'light', serviceWorkers: 'block', locale: 'en-GB', bypassCSP: false })
await ctx.addInitScript(() => { if (location.protocol === 'https:') localStorage.setItem('phecloud-theme', 'system') })
const page = await ctx.newPage()
const errors: string[] = []
page.on('pageerror', (e) => errors.push(e.message))
process.on('uncaughtException', async (e) => {
  await page.screenshot({ path: `${OUT}/setupts-failed.png`, fullPage: true }).catch(() => {})
  console.error('at', page.url().split('#')[0], 'page errors:', errors.slice(-3)); console.error(e); process.exit(1)
})
const visible = (sel: string, ms = 30000) => page.waitForSelector(sel, { state: 'visible', timeout: ms })
async function is(state: string, https = '') {
  await visible(`#connect[data-state="${state}"][data-https="${https}"]`)
  assert.equal(await page.isVisible('#tsQr'), state === 'waiting', 'the code is there while there is a link: ' + state)
}
const text = (sel: string) => page.locator(sel).innerText()
async function until(what: string, ok: () => Promise<boolean> | boolean) {
  for (let i = 0; i < 240; i++) { if (await Promise.resolve(ok()).catch(() => false)) return; await page.waitForTimeout(250) }
  throw new Error('never: ' + what)
}
const looks = process.env.SHOTS === 'all'
  ? ([['phone', 'light'], ['phone', 'dark'], ['computer', 'light'], ['computer', 'dark']] as const) : ([['phone', 'light']] as const)
let n = 0
async function shot(name: string) {
  n++
  for (const [size, scheme] of looks) {
    await page.emulateMedia({ colorScheme: scheme })
    await page.setViewportSize(size === 'phone' ? PHONE : COMPUTER)
    await page.waitForTimeout(300) // the theme's fade, for the picture only
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), `${name}: wider than the ${size}`)
    await page.screenshot({ path: `${OUT}/setupts-${String(n).padStart(2, '0')}-${name}-${size}-${scheme}.png`, fullPage: true })
  }
  await page.emulateMedia({ colorScheme: 'light' })
  await page.setViewportSize(PHONE)
}
// the owner's code goes to the two places Cloud Companion is at, behind the #, and in no request
let code = ''
ctx.on('request', (r) => { if (code && r.url().includes(code)) assert.ok(r.url().indexOf('#') > 0 && r.url().indexOf('#') < r.url().indexOf(code), 'the code is in a request: ' + r.url()) })
// this browser has no Tailscale yet
const noTailscale = (r: { abort(): Promise<void> }) => r.abort()
let asked = 0
await page.route(TAILNET + '/**', (r) => { asked++; return noTailscale(r) })

// the wizard: Tailscale is off, and one tick
await page.goto(SETUP + '/')
await visible('#locked')
await page.fill('#secret', 'PINE-APPLE-42')
await page.click('#unlockBtn')
await visible('#choose')
await page.click('#pickRestore') // a backup can be restored with it too
assert.equal(await page.locator('#rAlsoTailscale').isChecked(), false)
await page.click('#rBack')
await page.click('#pickNew')
await page.fill('#pass1', PASS)
await page.fill('#pass2', PASS)
await page.click('#stepNext')
await visible('#alsoTailscale')
assert.equal(await page.locator('#alsoTailscale').isChecked(), false)
assert.equal(await page.locator('[data-feature=tailscale]').count(), 0, 'it is not in the list of features too')
await page.check('#alsoTailscale')
await shot('choice')
await page.click('#stepNext'); await page.click('#stepNext')
assert.match(await text('#review'), /Tailscale/)
await shot('review')
await page.click('#start')

// connecting, in the same page
await visible('#connect', 90000)
await is('signed-out')
assert.equal(await page.inputValue('#tsName'), 'cloud-companion')
await shot('connect')
await page.fill('#tsName', 'not a name')
await page.waitForTimeout(2500) // what was typed stays through the page's own refresh
assert.equal(await page.inputValue('#tsName'), 'not a name')
await page.click('#tsConnect')
await until('a bad name is refused', async () => /lowercase letters/.test(await text('#tsErr')))
await page.fill('#tsName', 'cloud-companion')
await page.click('#tsConnect')
await is('waiting')
assert.equal(await page.getAttribute('#tsLink', 'href'), LOGIN)
assert.ok(await page.locator('#tsQr').evaluate((i: HTMLImageElement) => i.naturalWidth > 50), 'the code is a picture')
await shot('waiting')

// skipped: the board is ready at home; and back
await page.click('#tsLater')
await visible('#done')
assert.match(await page.getAttribute('#open', 'href') || '', /^https:\/\/cloud-companion\.local\/#\/pair\?code=/)
code = (await page.getAttribute('#open', 'href') || '').split('code=')[1]
assert.ok(await page.isVisible('#tsNot') && await page.isHidden('#tsReady'))
await shot('skipped')
await page.click('#tsNow')
await is('waiting')

// the link ends; a new one; the power goes while waiting
put('status.json', { ...waiting, Health: ['You are logged out. The last login error was: auth path not found'] })
await is('link-expired')
await shot('link-expired')
await page.click('#tsConnect')
await is('waiting')
put('power-cut', '')
await visible('#locked')
assert.match(await text('#lockText'), /recovery passphrase/)
await shot('after-restart')
await page.fill('#secret', 'PINE-APPLE-42')
await page.click('#unlockBtn')
await until('the setup code is refused', async () => !!(await text('#unlockErr')).trim())
await page.fill('#secret', PASS)
await page.click('#unlockBtn')
await is('waiting')

// the tab is closed and opened again, while Tailscale waits for the approval
put('status.json', machine({ BackendState: 'NeedsMachineAuth' }, { Online: false }))
await is('approval')
await shot('approval')
await page.goto('about:blank')
await page.goto(SETUP + '/')
await is('approval')
put('status.json', machine({}, {}, false))
await is('connected', 'magicdns-off')
await shot('magicdns-off')
put('status.json', machine())
await is('connected', 'https-off')
assert.equal(await page.locator('#tsSteps .done').count(), 1)
put('cert-error', '500 Internal Server Error: 429 urn:ietf:params:acme:error:rateLimited: too many certificates already issued')
put('status.json', connected)
await is('connected', 'failed')
assert.match(await text('#tsAfter'), /too many certificates/)
await shot('certificate-failed')

// another account, by an auth key: a wrong one is said so; neither stays on the page
await page.click('#tsCancel')
await is('signed-out')
put('cert-error', '')
await page.click('#tsUseKey')
await page.fill('#tsKey', 'tskey-auth-wrong')
await page.click('#tsConnect')
await until('a wrong key is refused', async () => /didn't accept that auth key/.test(await text('#tsErr')))
assert.equal(await page.inputValue('#tsKey'), '')
assert.doesNotMatch(await page.content(), /tskey-auth/)
await shot('auth-key')
await page.fill('#tsKey', 'tskey-auth-good')
assert.equal(asked, 0, 'the Tailscale address is not asked before it is there')
await page.click('#tsConnect')

// ready: both addresses. This browser can't open the Tailscale one yet, so the code is not put behind it
await visible('#tsReady')
assert.equal(await text('#tsUrl'), TAILNET)
assert.equal(await text('#homeUrl'), HOME)
await until('it looks more than once', () => asked > 1)
assert.ok(await page.isHidden('#tsOpen') && !(await page.getAttribute('#tsOpen', 'href')))
assert.match(await text('#tsReach'), /anna@example\.com/)
assert.ok(await page.isVisible('#open') && await page.isVisible('#cert'))
await shot('ready-no-tailscale-here')
await page.unroute(TAILNET + '/**') // the app is installed and signed in
await visible('#tsOpen')
await shot('ready')

// the owner, at the Tailscale address
await page.click('#tsOpen')
await visible('[data-test=code]')
assert.ok(page.url().startsWith(TAILNET + '/#/pair'), page.url())
assert.equal(await page.inputValue('[data-test=code]'), code)
await page.click('[data-test=pair]')
const owner = () => page.evaluate(() => window.__phe?.state.status === 'online' && window.__phe.mine.manage)
await until('the owner', owner)
console.log('setup ok')

// the setup page goes, and the address at home does as ever
let to = ''
await until('port 80 leads to https', async () => {
  const r = await page.request.get(SETUP + '/x?y=1', { maxRedirects: 0 })
  to = r.status() === 302 ? r.headers()['location'] || '' : ''
  return to === HOME + '/x?y=1'
})
assert.ok(!existsSync(`${FAKE}/power-cut`))

// at home: signing in and a passkey of its own, then again with Tailscale in every kind of trouble
const { code: second } = await page.evaluate(() => window.__phe.apiCall('POST', '/phe/pair/code', { manage: true })) as { code: string }
const cdp = await ctx.newCDPSession(page)
await cdp.send('WebAuthn.enable')
await cdp.send('WebAuthn.addVirtualAuthenticator', { options: { protocol: 'ctap2', transport: 'internal', hasResidentKey: true, hasUserVerification: true, isUserVerified: true, automaticPresenceSimulation: true } })
await page.goto(HOME + '/')
await visible('[data-test=code]')
await page.fill('[data-test=code]', second)
await page.click('[data-test=passkey-register]')
await visible('[data-test=recovery-dialog]')
await page.click('[data-test=recovery-saved]')
await until('signed in at home', owner)
const troubles: [string, () => void, string][] = [
  ['offline', () => put('status.json', machine({ CertDomains: [DOMAIN] }, { Online: false })), 'offline'],
  ['expired', () => put('status.json', machine({ BackendState: 'NeedsLogin' }, { KeyExpiry: inDays(-1) })), 'expired'],
  ['https-off', () => put('status.json', machine()), 'connected'],
  ['stopped', () => put('status.json', machine({ BackendState: 'Stopped' })), 'stopped'],
  ['signed-out', () => put('status.json', out), 'signed-out'],
  ['down', () => put('down', ''), 'starting'],
]
for (const [name, make, state] of troubles) {
  make()
  await page.evaluate(() => window.__phe.forget())
  await page.goto('about:blank')
  await page.goto(HOME + '/')
  await page.click('[data-test=passkey-login]')
  await until(`${name}: the passkey signs in at home`, owner)
  await page.goto(HOME + '/#/settings/tailscale')
  await visible(`[data-test=tailscale][data-state=${state}]`)
  if (['offline', 'expired', 'stopped'].includes(name)) assert.match(await text('[data-test=ts-home]'), /doesn't need Tailscale/, name)
}
rmSync(`${FAKE}/down`)

// turning the board's own certificate off is the owner's choice: Features says what is left
await page.goto(HOME + '/#/settings/features')
await page.click('[data-test=feature-details-tls]')
await visible('[data-test=feature-tls-only]')
assert.deepEqual(errors, [], 'no page errors')
console.log('home ok')
await browser.close()
