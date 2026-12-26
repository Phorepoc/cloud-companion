// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// What each device may do: a managing browser ("Laptop") pairs another one ("Kitchen") with a list of its own, changes that list on
// the device's page while Kitchen is open, and Kitchen follows without a reload: its menu, its pages, its widgets and windows. What
// Kitchen may not do is asked of the server as well, past the pages.
//   BASE=http://localhost:8080 CODE=<managing code> OUT=/out node --experimental-strip-types access.ts
import { chromium, type Page } from 'playwright'
import assert from 'node:assert/strict'
import { openApp } from './chrome.ts'

const BASE = process.env.BASE || 'http://localhost:8080'
const CODE = process.env.CODE || ''
const OUT = process.env.OUT || '.'
assert(CODE, 'CODE (a pairing code from `phecloud paircode --manage`) is required')

const browser = await chromium.launch()
const errors: string[] = []
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)

async function pairIn(code: string, name: string, viewport: { width: number; height: number }) {
  const ctx = await browser.newContext({ bypassCSP: true, viewport })
  await ctx.addInitScript(() => localStorage.setItem('phecloud-theme', 'system')) // light and dark as the pictures ask
  const page = await ctx.newPage()
  page.on('pageerror', (e) => errors.push(name + ': ' + e.message))
  await page.goto(BASE + '/#/pair')
  await page.fill('[data-test=code]', code)
  await page.fill('[data-test=name]', name)
  await page.click('[data-test=pair]')
  await page.waitForFunction(() => window.__phe?.state.status === 'online' && window.__phe.mine.known)
  return page
}
async function shots(page: Page, name: string) {
  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme, reducedMotion: 'reduce' })
    await page.waitForFunction((s) => (document.documentElement.dataset.hdMode === 'dark') === (s === 'dark'), scheme)
    await page.screenshot({ path: `${OUT}/access-${name}-${scheme}.png`, animations: 'disabled' })
  }
  await page.emulateMedia({ colorScheme: 'light' })
}
/** What the server answers this device: the status and the code of a refusal. */
const ask = (page: Page, method: string, path: string, body?: unknown) => page.evaluate(async ([m, p, b]) => {
  try { await window.__phe.apiCall(m as string, p as string, b); return 'ok' } catch (e) { return (e as Error).message }
}, [method, path, body])
const hub = (page: Page, msg: object) => page.evaluate(async (m) => { try { await window.__phe.hubCall(m as never); return 'ok' } catch (e) { return (e as Error).message } }, msg)

// ---- a new device with a list of its own ----
const laptop = await pairIn(CODE, 'Laptop', { width: 1280, height: 1000 })
assert.deepEqual(await laptop.evaluate(() => window.__phe.mine.manage), true)
await laptop.goto(BASE + '/#/settings/pair')
await laptop.waitForSelector('[data-test=pair-access]')
const level = (p: Page, kind: string) => p.locator(`[data-test=access-${kind}] .q-field__native`).innerText()
/** Chooses a level in the list that is open, with the keyboard or the mouse. */
async function setLevel(p: Page, kind: string, name: 'Off' | 'Read only' | 'Read and change') {
  await p.locator(`[data-test=access-${kind}] .q-field`).click()
  await p.getByRole('option', { name, exact: true }).click()
  await p.getByRole('option').first().waitFor({ state: 'hidden' })
}
const toggle = (p: Page, kind: string) => p.click(`[data-test=access-${kind}-switch] [role=switch]`)
const isOn = (p: Page, kind: string) => p.locator(`[data-test=access-${kind}-switch] [role=switch]`).getAttribute('aria-checked')

assert.equal((await level(laptop, 'sms')).trim(), 'Read only', 'a new device reads text messages')
assert.equal((await level(laptop, 'files')).trim(), 'Read and change')
assert.equal(await isOn(laptop, 'manage'), 'false'); assert.equal(await isOn(laptop, 'devices'), 'false'); assert.equal(await isOn(laptop, 'android'), 'false'); assert.equal(await isOn(laptop, 'photos'), 'true')
await setLevel(laptop, 'files', 'Read only')
await toggle(laptop, 'photos')
await shots(laptop, 'pair-wide')
await laptop.click('[data-test=pair-generate]')
const code = ((await laptop.textContent('[data-test=pair-code]')) ?? '').trim()
// the list belongs to the code: changing it takes the code away
await toggle(laptop, 'music')
await laptop.waitForSelector('[data-test=pair-result]', { state: 'detached' })
await toggle(laptop, 'music')
await laptop.click('[data-test=pair-generate]')
const code2 = ((await laptop.textContent('[data-test=pair-code]')) ?? '').trim()
assert.notEqual(code2, code)
step('the pairing page: the list before the code, and a new code for another list')

const kitchen = await pairIn(code2, 'Kitchen', { width: 1280, height: 900 })
assert.deepEqual(await kitchen.evaluate(() => ({ ...window.__phe.mine.access })), { sms: 'read', chat: 'change', mail: 'change', contacts: 'change', calendar: 'change', files: 'read', feeds: 'change', music: 'on', browser: 'on', ai: 'on' })
const dev = await kitchen.evaluate(() => window.__phe.state.dev)
const menu = async (p: Page) => {
  await p.click('.x-cl__apps')
  await p.locator('.x-cl__grid .x-cl__icon').first().waitFor()
  const l = await p.locator('.x-cl__grid .x-cl__icon').allInnerTexts()
  await p.click('.x-cl__apps')
  await p.locator('.x-cl__grid').waitFor({ state: 'detached' })
  return l.map((s) => s.trim())
}
step('the new device has the list its code carried')

// ---- read only ----
await kitchen.goto(BASE + '/#/files')
await kitchen.waitForSelector('[data-test=files-page]')
await kitchen.waitForSelector('[data-test=files-empty], [data-test=files-list]')
const actions = async (p: Page) => (await p.locator('.x-cl [aria-label]:visible').evaluateAll((l) => l.map((e) => e.getAttribute('aria-label') ?? ''))).filter((l) => /upload|new folder|write|add/i.test(l))
assert.deepEqual(await actions(kitchen), [], 'no upload and no new folder where files are read only')
await shots(kitchen, 'files-read')
assert.match(await hub(kitchen, { op: 'apppw.list' }), /can't manage Cloud Companion/)
assert.match(await ask(kitchen, 'GET', '/phe/connections'), /can't manage Cloud Companion/)
assert.match(await ask(kitchen, 'POST', '/sms/send', { number: '1', body: 'x' }), /can only read text messages.*Settings, Devices/)
assert.match(await ask(kitchen, 'GET', '/phe/photos/folders'), /photos/i)
step('read only: nothing to change with, and the server refuses it')

// ---- the device's page, with Kitchen open ----
await laptop.goto(BASE + '/#/settings/devices')
await laptop.waitForSelector(`[data-test=device-open-${dev}]`)
await shots(laptop, 'devices-wide')
await laptop.focus(`[data-test=device-open-${dev}]`)
await laptop.keyboard.press('Enter')
await laptop.waitForSelector('[data-test=device-page]')
assert.match(await laptop.evaluate(() => document.activeElement?.textContent ?? ''), /Kitchen/, 'the focus goes to the device\'s name')
await laptop.getByRole('switch', { name: 'Music', exact: true }).waitFor()
await laptop.getByRole('switch', { name: 'Can manage Cloud Companion' }).waitFor()
await laptop.getByRole('combobox', { name: 'Mail', exact: true }).waitFor()
await shots(laptop, 'device-wide')

await kitchen.goto(BASE + '/#/feeds')
await kitchen.locator('.x-cl__title', { hasText: 'Feeds' }).waitFor()
assert((await menu(kitchen)).includes('Feeds'))
await setLevel(laptop, 'feeds', 'Off')
await kitchen.waitForFunction(() => !location.hash.startsWith('#/feeds') && !window.__phe.mine.access.feeds)
await kitchen.locator('.x-cl__title', { hasText: 'Browser' }).waitFor()
assert(!(await menu(kitchen)).includes('Feeds'), 'its entry is gone from the menu')
assert.match(await ask(kitchen, 'GET', '/phe/feeds'), /feeds/i)
step('switched off while its page is open: the page closes, the menu follows, the server refuses')
await kitchen.goto(BASE + '/#/feeds')
await kitchen.waitForFunction(() => !location.hash.startsWith('#/feeds'))
await setLevel(laptop, 'feeds', 'Read only')
await kitchen.waitForFunction(() => window.__phe.mine.access.feeds === 'read')
await kitchen.goto(BASE + '/#/feeds')
await kitchen.waitForFunction(() => location.hash === '#/feeds')
assert.equal(await kitchen.locator('[data-test=feeds-add]').count(), 0)
step('switched on again to read only: the page is back, without adding feeds')

// text messages: the field comes and goes while the conversation is open
await laptop.evaluate(() => window.__phe.apiCall('POST', '/sms/sync', { messages: [{ id: 'a-1', number: '+358 40 5550123', dir: 'in', body: 'Dinner at seven?', ts: Math.floor(Date.now() / 1000) - 60 }] }))
await kitchen.goto(BASE + '/#/chats')
await kitchen.locator('[data-test=conv]', { hasText: 'Dinner at seven?' }).click()
await kitchen.waitForSelector('[data-test=sms-read-only]')
assert.equal(await kitchen.locator('[data-test=sms-text]').count(), 0)
await shots(kitchen, 'chats-read')
await setLevel(laptop, 'sms', 'Read and change')
await kitchen.waitForSelector('[data-test=sms-text]')
assert.equal(await kitchen.locator('[data-test=sms-read-only]').count(), 0)
await setLevel(laptop, 'sms', 'Read only')
await kitchen.waitForSelector('[data-test=sms-read-only]')
step('text messages: the field appears with "Read and change" and goes again')

// ---- the desktop: windows, dock and widgets ----
await openApp(kitchen, 'Desktop')
await kitchen.waitForSelector('[data-test=desktop]')
await kitchen.locator('.x-shell-dock button[aria-label^="Mail"]').first().click()
await kitchen.waitForSelector('.x-win[data-win=mail]')
await setLevel(laptop, 'mail', 'Read only')
await kitchen.waitForFunction(() => window.__phe.mine.access.mail === 'read')
await kitchen.waitForFunction(() => !document.querySelector('.x-win[data-win=mail] .x-win__actions [aria-label=Write]'))
await kitchen.click('.x-mbar__menu:has-text("View")')
await kitchen.click('text=Edit desktop')
await kitchen.click('[data-test=widget-add-mail-light]')
await kitchen.click('[data-test=widgets-done]')
await kitchen.waitForSelector('[data-test=widget-mail-light-body]', { state: 'attached' })
await setLevel(laptop, 'mail', 'Off')
await kitchen.waitForSelector('.x-win[data-win=mail]', { state: 'detached' })
await kitchen.waitForSelector('[data-test=widget-mail-light-body]', { state: 'detached' })
assert.equal(await kitchen.locator('.x-shell-dock button[aria-label^="Mail"]').count(), 0, 'and it is not in the dock')
assert.match(await hub(kitchen, { op: 'mail.list', folder: 'x' }), /mail/i)
await kitchen.reload()
await kitchen.waitForSelector('[data-test=desktop]')
await kitchen.waitForSelector('.x-shell-dock button')
assert.equal(await kitchen.locator('.x-win[data-win=mail], [data-test=widget-mail-light-body]').count(), 0, 'also after a reload')
await shots(kitchen, 'desktop-off')
step('the desktop: the window, the widget and the dock item go with the kind, and stay away')

// ---- "Can manage" and the way back ----
await toggle(laptop, 'manage')
await kitchen.waitForFunction(() => window.__phe.mine.manage)
await laptop.click('[data-test=device-back]')
const own = await laptop.evaluate(() => window.__phe.state.dev)
await laptop.click(`[data-test=device-open-${own}]`)
await toggle(laptop, 'manage')
await laptop.click('[data-test=devices-confirm-cancel]')
assert.equal(await isOn(laptop, 'manage'), 'true', 'asked first, and nothing changed')
// Kitchen steps down again: Laptop is the last one, and there is no passkey or password to come back with
await laptop.evaluate((d) => window.__phe.apiCall('PUT', '/phe/devices/' + d + '/access', { manage: false, access: { sms: 'read', files: 'read' } }), dev)
await kitchen.waitForFunction(() => !window.__phe.mine.manage)
await toggle(laptop, 'manage')
await laptop.click('[data-test=devices-confirm-ok]')
await laptop.waitForSelector('[data-test=device-error]')
assert.equal(await isOn(laptop, 'manage'), 'true', 'the last managing device keeps it')
await shots(laptop, 'last-manager')
step('managing: given and taken at once; this browser asks first; the last one keeps it')

// ---- a login of an older phone has the same levels, for what it can reach ----
await laptop.goto(BASE + '/#/settings/connections')
await laptop.fill('[data-test=sip-login-name]', 'n9')
await laptop.click('[data-test=sip-login-add]')
await laptop.waitForSelector('[data-test=sip-login-password]')
assert.equal((await laptop.textContent('[data-test=sip-login-access]'))?.trim(), 'Read and change')
await laptop.click('[data-test=sip-login-access]')
await laptop.waitForSelector('[data-test=login-access] [data-test=access-files]')
assert.equal(await laptop.locator('[data-test=login-access] [data-test$=-level]').count(), 3, 'text messages, chats and files')
assert.equal(await laptop.locator('[data-test=login-access] [data-test=access-manage]').count(), 0, 'a login manages nothing')
await setLevel(laptop, 'sms', 'Read only')
await setLevel(laptop, 'chat', 'Off')
await laptop.waitForFunction(async () => { const l = (await window.__phe.apiCall('GET', '/phe/routing')).logins[0].access; return l.sms === 'read' && !l.chat && l.files === 'change' })
await shots(laptop, 'login')
await laptop.click('[data-test=login-access-close]')
await laptop.getByRole('button', { name: 'Access of n9' }).filter({ hasText: 'Limited' }).waitFor()
step('a phone login: text messages read only, chats off, files as before')

// ---- narrow, right to left, and signed out ----
// a visit on a phone, too narrow for the desktop. The desktop keeps its address when a page is asked for and opens a window
// instead, so it is left first: it would put its address back in the middle of the reload
await kitchen.setViewportSize({ width: 390, height: 844 })
await kitchen.reload()
await kitchen.waitForFunction(() => location.hash !== '' && !location.hash.startsWith('#/desktop'))
await kitchen.waitForSelector('.ph-classic')
await kitchen.goto(BASE + '/#/settings/browser')
await kitchen.waitForSelector('[data-test=my-access]')
assert.equal(await kitchen.textContent('[data-test=my-files]'), 'Read only')
assert.equal(await kitchen.textContent('[data-test=my-mail]'), 'Off')
await shots(kitchen, 'mine-narrow')
await kitchen.goto(BASE + '/#/settings/devices')
await kitchen.waitForSelector('#set-appearance') // the server's pages aren't there for it: the first of its own opens
assert.equal(await kitchen.locator('[data-test^=device-open-]').count(), 0)
await laptop.setViewportSize({ width: 390, height: 844 })
await laptop.goto(BASE + '/#/settings/devices')
await laptop.waitForSelector(`[data-test=device-open-${dev}], [data-test=device-back]`)
if (await laptop.locator('[data-test=device-back]').count()) await laptop.click('[data-test=device-back]')
await laptop.click(`[data-test=device-open-${dev}]`)
const wide = () => laptop.evaluate(() => { const e = document.querySelector('[data-test=device-page]')!; return e.scrollWidth - e.clientWidth })
assert.equal(await wide(), 0, 'nothing wider than the phone')
await shots(laptop, 'device-narrow')
// Quasar's style sheet writes direction: ltr on these two
const dir = (d: string) => laptop.evaluate((v) => { document.documentElement.dir = v; for (const e of [document.documentElement, document.body]) e.style.direction = v }, d)
await dir('rtl')
assert.equal(await wide(), 0)
await shots(laptop, 'device-narrow-rtl')
await dir('')
await laptop.click(`[data-test=revoke-${dev}]`)
await laptop.click('[data-test=devices-confirm-ok]')
await kitchen.waitForFunction(() => location.hash.startsWith('#/pair'))
step('narrow and right to left; signed out from its page')

assert.deepEqual(errors, [], 'no page errors')
await browser.close()
console.log('ACCESS PASS')
