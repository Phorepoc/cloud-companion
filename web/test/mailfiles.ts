// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Playwright test (Firefox) of the Mail page's files and pictures, against a server whose hub is the fake hub (mailfiles.sh):
//   BASE=http://localhost:8080 CODE=ABCD-EFGH OUT=/out node --experimental-strip-types mailfiles.ts
//
// Through the screen: a message's files are listed under safe names and saved, never shown (one is a page its sender called
// a picture); a forward carries them, one is taken off and another attached; an empty file is refused. A message's pictures
// are not there until asked for; asked, its own picture is, and the remote ones (a reserved address, one inside the network)
// and a page called a picture are left out; this browser itself loads nothing from anywhere; the next time the message is
// opened the pictures are not there again.

import { firefox } from 'playwright'
import assert from 'node:assert/strict'
import { readFile } from 'node:fs/promises'

const BASE = process.env.BASE || 'http://127.0.0.1:8080'
const CODE = process.env.CODE
const OUT = process.env.OUT || '.'
assert(CODE, 'CODE (a pairing code from `phecloud paircode --manage`) is required')

const browser = await firefox.launch()
const ctx = await browser.newContext({ viewport: { width: 1280, height: 900 }, serviceWorkers: 'block', acceptDownloads: true })
const page = await ctx.newPage()
const errors: string[] = []
page.on('pageerror', (e) => errors.push(e.message))
// everything this browser asks for: nothing may go anywhere but this server
const outside: string[] = []
page.on('request', (r) => { const u = r.url(); if (!u.startsWith(BASE) && !/^(data|blob|about):/.test(u)) outside.push(u) })
const popups: string[] = []
ctx.on('page', (p) => popups.push(p.url() || 'about:blank'))
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)
const until = async (f: () => boolean | Promise<boolean>, what: string) => { for (let i = 0; !(await f()); i++) { assert(i < 100, what); await page.waitForTimeout(200) } }
const selectFolder = async (name: string | RegExp) => {
  await page.click('.x-cl__title.is-menu')
  await page.locator('.x-cl__views .x-cl__item', { hasText: name }).first().click()
  await page.waitForTimeout(900)
}
const openRow = async (text: string) => {
  await until(async () => (await page.locator('[data-test^=mail-row-]', { hasText: text }).count()) > 0, 'a row with ' + text)
  await page.locator('[data-test^=mail-row-]', { hasText: text }).first().click()
  await page.waitForSelector('[data-test=mail-view-body], [data-test=mail-frame]')
}
const files = () => page.locator('[data-test=mail-files] .ph-mail__fname').allTextContents()
const save = async (name: string) => {
  const [d] = await Promise.all([page.waitForEvent('download'), page.click(`[data-test="mail-file-save-${name}"]`)])
  return { name: d.suggestedFilename(), body: await readFile((await d.path())!, 'utf8') }
}
const frame = () => page.frameLocator('[data-test=mail-frame]')

step('pair and open Mail')
await page.goto(BASE + '/#/pair')
await page.fill('[data-test=code]', CODE)
await page.click('[data-test=pair]')
await until(() => page.evaluate(() => window.__phe?.state.status === 'online'), 'online')
await page.goto(BASE + '/#/mail')
await page.waitForSelector('.x-cl__title.is-menu')

step('a message lists its files under safe names; a file is saved, never shown')
await openRow('The report, as promised')
assert.deepEqual(await files(), ['report.pdf', 'holidaygpj.html'])
const pdf = await save('report.pdf')
assert.equal(pdf.name, 'report.pdf')
assert.match(pdf.body, /^%PDF-1\.4/)
const trap = await save('holidaygpj.html') // a page whose sender called it a picture, named ../../etc/holiday<direction change>gpj.html
assert.equal(trap.name, 'holidaygpj.html')
assert.match(trap.body, /<script>/)
assert.match(page.url(), /#\/mail/)
assert.notEqual(await page.title(), 'ran', 'the saved page ran here')
assert.deepEqual(popups, [], 'saving a file opened a window')
await page.screenshot({ path: `${OUT}/mailfiles-1-files.png` })

step('a forward carries the files; one is taken off, another attached; an empty file is refused')
await page.click('[data-test=mail-forward]')
await page.waitForSelector('[data-test=mail-compose-form]')
assert.equal(await page.inputValue('[data-test=mail-subject]'), 'Fwd: The report, as promised')
assert.match(await page.inputValue('[data-test=mail-body]'), /-{10} Forwarded message -{10}\nFrom: Grace Hopper <grace@hub\.lan>\n[^]*The report is attached\./)
const attached = () => page.locator('[data-test=mail-attached] .ph-mail__fname').allTextContents()
assert.deepEqual(await attached(), ['report.pdf', 'holidaygpj.html'])
await page.click('[data-test="mail-attached-remove-holidaygpj.html"]')
await page.setInputFiles('[data-test=mail-attach-input]', { name: '../notes\u202e.txt', mimeType: 'text/html', buffer: Buffer.from('line one\n') })
await until(async () => (await attached()).length === 2, 'the attached file is listed')
assert.deepEqual(await attached(), ['report.pdf', 'notes.txt'])
await page.setInputFiles('[data-test=mail-attach-input]', { name: 'empty.txt', mimeType: 'text/plain', buffer: Buffer.alloc(0) })
await until(() => page.evaluate(() => /The file "empty.txt" is empty/.test(document.querySelector('[data-test=mail-compose-form]')?.textContent || '')), 'the empty file is refused in words')
assert.deepEqual(await attached(), ['report.pdf', 'notes.txt'])
await page.fill('[data-test=mail-to]', 'owner@hub.lan')
await page.screenshot({ path: `${OUT}/mailfiles-2-forward.png` })
await page.click('[data-test=mail-send]')
await page.waitForSelector('[data-test=mail-compose-form]', { state: 'detached' })
await openRow('Fwd: The report, as promised')
assert.deepEqual(await files(), ['notes.txt', 'report.pdf'])
assert.equal((await save('notes.txt')).body, 'line one\n')
assert.match((await save('report.pdf')).body, /^%PDF-1\.4/)

step('pictures are not there until asked for')
await selectFolder(/Junk/)
await openRow('Harbour festival programme')
assert.deepEqual(await files(), ['programme.txt'], 'the message\'s own pictures are not listed as files')
await page.locator('[data-test=mail-format] button', { hasText: 'Formatted view' }).click()
await page.waitForSelector('[data-test=mail-frame]')
assert.match(await page.textContent('[data-test=mail-pics]') ?? '', /4 pictures in this message are not shown\./)
assert.equal(await frame().locator('img').count(), 0)
assert.match(await frame().locator('body').textContent() ?? '', /The programme is out\./)

step('asked: its own picture is there; the remote ones and the page called a picture are left out')
await page.click('[data-test=mail-pics-show]')
await page.waitForSelector('[data-test=mail-pics-left]')
assert.match(await page.textContent('[data-test=mail-pics-left]') ?? '', /3 pictures could not be shown\./)
assert.equal(await frame().locator('img').count(), 1)
assert.match(await frame().locator('img').getAttribute('src') ?? '', /^data:image\/png;base64,/)
assert.equal(await frame().locator('img').getAttribute('alt'), 'Festival banner')
assert.equal(await frame().locator('img').getAttribute('onerror'), null)
assert.equal(await frame().locator('img').evaluate((i: HTMLImageElement) => i.complete && i.naturalWidth), 240, 'the picture is drawn')
assert.equal(await frame().locator('script').count(), 0)
assert.notEqual(await page.title(), 'ran')
await page.screenshot({ path: `${OUT}/mailfiles-3-pictures.png` })

step('the choice is not kept: opened again, the pictures are not there')
await openRow('Harbour festival programme')
await page.locator('[data-test=mail-format] button', { hasText: 'Formatted view' }).click()
await page.waitForSelector('[data-test=mail-pics-show]')
assert.equal(await frame().locator('img').count(), 0)

assert.deepEqual(outside, [], 'this browser asked for something outside the server')
assert.deepEqual(errors, [], 'page errors')
await browser.close()
console.log('MAILFILES PASS')
