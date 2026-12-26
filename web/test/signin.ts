// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Owner sign-in by user name and password, with an authenticator app as the second step (web/test/signin.sh):
//   BASE=http://localhost:8080 CODE=<first-owner code> MANAGE=<managing code> OUT=/out node --experimental-strip-types signin.ts
// 1. the first owner pairs with the first-owner code (the board's setup page hands over /#/pair?code=...) and is offered a user
//    name and password; "Not now" leaves Settings, Security asking to set one
// 2. another hand-over (a managing code in the address): the offer again; the password is set, then an authenticator app (QR code from the server)
// 3. a browser that is not paired: the sign-in view; a wrong password is refused; the right one asks for the app's code
import { chromium } from 'playwright'
import assert from 'node:assert/strict'
import { createHmac } from 'node:crypto'

const BASE = process.env.BASE || 'http://localhost:8080'
const CODE = process.env.CODE || ''
const MANAGE = process.env.MANAGE || ''
const OUT = process.env.OUT || '.'
assert(CODE && MANAGE, 'CODE and MANAGE are required')

// an authenticator app: RFC 6238 (SHA-1, 30 s, 6 digits), d steps from now
function totp(secret: string, d = 0) {
  const alpha = 'ABCDEFGHIJKLMNOPQRSTUVWXYZ234567'
  let bits = ''
  for (const ch of secret.replace(/\s/g, '')) bits += alpha.indexOf(ch).toString(2).padStart(5, '0')
  const key = Buffer.from((bits.match(/.{8}/g) ?? []).map((b) => parseInt(b, 2)))
  const msg = Buffer.alloc(8)
  msg.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000) + d))
  const h = createHmac('sha1', key).update(msg).digest()
  const o = h[h.length - 1] & 15
  return String((h.readUInt32BE(o) & 0x7fffffff) % 1000000).padStart(6, '0')
}

const browser = await chromium.launch()
const ctx = await browser.newContext({ viewport: { width: 900, height: 1000 } })
const page = await ctx.newPage()
const errors: string[] = []
page.on('pageerror', (e) => errors.push(e.message))
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)
const shot = (name: string) => page.screenshot({ path: `${OUT}/signin-${name}.png` })
const online = () => page.waitForFunction(() => window.__phe && window.__phe.state.status === 'online' && window.__phe.mine.manage, null, { timeout: 20000 })
async function forget() {
  await page.evaluate(() => window.__phe.forget())
  await page.goto(BASE + '/#/pair')
  await page.waitForSelector('[data-test=code]')
}

// 1. the hand-over: the first-owner code in the address
await page.goto(`${BASE}/#/pair?code=${CODE}`)
await page.waitForSelector('[data-test=code]')
assert.equal(await page.locator('[data-test=password-signin]').count(), 0, 'no password sign-in before the owner has a password')
await page.click('[data-test=pair]')
await page.waitForSelector('[data-test=account-step]')
await online()
await shot('1-choose-password')
step('first owner paired: asked to choose a user name and password')
await page.click('[data-test=account-skip]')
await page.waitForURL(/#\/browse/)
await page.goto(BASE + '/#/settings/security')
await page.waitForSelector('[data-test=password-prompt]')
assert.match(await page.textContent('[data-test=twostep-settings]') ?? '', /Set a password first/)
await shot('2-settings-no-password')
step('"Not now": Settings, Security asks to set a password')

// 2. another browser that can manage: the offer again, and this time the password and the app
await page.evaluate(() => window.__phe.forget())
await page.waitForURL(/#\/pair$/) // the app goes there by itself: before the address below, not after it
await page.goto(`${BASE}/#/pair?code=${MANAGE}`)
await page.reload() // a hand-over opens the page afresh (the pairing page was already showing after the sign-out)
await page.waitForSelector('[data-test=code]')
await page.fill('[data-test=name]', 'Laptop')
await page.click('[data-test=pair]')
await page.waitForSelector('[data-test=account-step]')
await page.fill('[data-test=pw-username]', 'Kim')
await page.fill('[data-test=pw-new]', 'short')
await page.fill('[data-test=pw-again]', 'short')
await page.click('[data-test=pw-save]')
await page.waitForSelector('[data-test=pw-error]')
await page.fill('[data-test=pw-new]', 'a long password')
await page.fill('[data-test=pw-again]', 'a long password')
await page.click('[data-test=pw-save]')
await page.waitForSelector('[data-test=twostep-step]')
await page.click('[data-test=totp-begin]')
await page.waitForSelector('[data-test=totp-qr]')
const secret = ((await page.textContent('[data-test=totp-secret]')) ?? '').replace(/\s/g, '')
assert.match(secret, /^[A-Z2-7]{32}$/)
assert.ok(await page.locator('[data-test=totp-qr]').evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth > 100), 'the QR code is drawn')
await shot('3-authenticator')
await page.fill('[data-test=totp-code]', '000000')
await page.click('[data-test=totp-confirm]')
await page.waitForSelector('[data-test=twostep-error]')
await page.fill('[data-test=totp-code]', totp(secret))
await page.click('[data-test=totp-confirm]')
await page.locator('[data-test=twostep-totp]').getByText(/^On\./).waitFor()
await page.click('[data-test=twostep-done]')
await page.waitForURL(/#\/browse/)
await page.goto(BASE + '/#/settings/security')
await page.waitForSelector('[data-test=password-current]')
assert.match(await page.textContent('[data-test=password-current]') ?? '', /kim/)
await shot('4-settings')
step('password and authenticator app set')

// 3. sign in on a browser that is not paired
await forget()
await page.waitForSelector('[data-test=password-signin]')
await page.fill('[data-test=login-username]', 'kim')
await page.fill('[data-test=login-password]', 'the wrong one')
await page.click('[data-test=login-go]')
await page.waitForSelector('[data-test=login-error]')
assert.match(await page.textContent('[data-test=login-error]') ?? '', /did not match/)
await shot('5-signin-wrong')
await page.fill('[data-test=login-password]', 'a long password')
await page.click('[data-test=login-go]')
await page.waitForSelector('[data-test=second-step]')
await page.fill('[data-test=otp]', '123456' === totp(secret, 1) ? '654321' : '123456')
await page.click('[data-test=otp-go]')
await page.waitForSelector('[data-test=second-step] [data-test=pair-error]')
await shot('6-second-step')
await page.fill('[data-test=otp]', totp(secret, 1)) // the confirmation used this step's code: each code is good once
await page.click('[data-test=otp-go]')
await page.waitForURL(/#\/browse/)
await online()
step('signed in with the password and the app\'s code, as a device that can manage')

assert.deepEqual(errors, [], 'no page errors')
await browser.close()
console.log('signin ok')
