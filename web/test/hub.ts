// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Playwright test of the Contacts and Calendar pages against a live hub (Stalwart through the server):
//   BASE=http://phecloud:8080 CODE=ABCD-EFGH OUT=/out node --experimental-strip-types hub.ts
// Creates, finds, edits and deletes a contact and an event (with Undo and with the toast running out), and leaves the hub as it found
// it. Screenshots (light and dark, phone and desktop) go to OUT.
import { chromium } from 'playwright'
import assert from 'node:assert/strict'
import { tool } from './chrome.ts'
import { looks } from './looks.ts'

const BASE = process.env.BASE || 'http://127.0.0.1:8080'
const CODE = process.env.CODE
const OUT = process.env.OUT || '.'
assert(CODE, 'CODE is required')
const stamp = Date.now().toString(36)
const NAME = `Pw ${stamp}`
const browser = await chromium.launch()
const ctx = await browser.newContext({ bypassCSP: true, viewport: { width: 1280, height: 800 }, colorScheme: 'light' })
const page = await ctx.newPage()
const log: string[] = []
page.on('console', (m) => log.push(m.type() + ': ' + m.text()))
page.on('pageerror', (e) => log.push('pageerror: ' + e.message))
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)
const go = async (route: string) => { await page.evaluate((h) => { location.hash = '#/' + h }, route); await page.waitForTimeout(300) }
const toastText = () => page.evaluate(() => document.querySelector('[data-test=toasts]')?.textContent || '')

async function shots(prefix: string) {
  for (const [vp, size] of [['phone', { width: 390, height: 844 }], ['desktop', { width: 1280, height: 800 }]] as const) {
    await page.setViewportSize(size)
    for (const scheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme: scheme })
      await page.waitForTimeout(250)
      await page.screenshot({ path: `${OUT}/${vp}-${scheme}-${prefix}.png` })
    }
  }
  await page.setViewportSize({ width: 1280, height: 800 })
  await page.emulateMedia({ colorScheme: 'light' })
}

try {
  await page.goto(BASE + '/#/pair')
  await page.fill('[data-test=code]', CODE)
  await page.click('[data-test=pair]')
  await page.waitForFunction(() => window.__phe && window.__phe.state.status === 'online')
  step('paired')

  // ---- contacts ----
  await go('contacts')
  await page.waitForSelector('[aria-label="New contact"]')
  await page.waitForTimeout(1200)
  const before = await page.locator('[data-test^=contact-row-]').count()
  step('contacts page loaded, ' + before + ' existing contact(s)')
  await shots('contacts')

  await tool(page, 'New contact')
  await page.fill('[data-test=contact-given]', NAME)
  await page.fill('[data-test=contact-family]', 'Tester')
  await page.fill('[data-test=contact-org]', 'Playwright Ltd')
  await page.click('[data-test=contact-add-phone]')
  await page.fill('[data-test=contact-phone-0]', '+44 20 7946 0000')
  await page.click('[data-test=contact-add-email]')
  await page.fill('[data-test=contact-email-0]', `pw-${stamp}@example.org`)
  await page.fill('[data-test=contact-note]', 'Made by the test.')
  await looks(page, 'contact-form'); await page.screenshot({ path: OUT + '/desktop-light-contact-form.png' })
  await page.click('[data-test=contact-save]')
  await page.waitForSelector('[data-test=toast]')
  assert.match(await toastText(), /Contact added/)
  await looks(page, 'toast')
  await page.waitForSelector(`text=${NAME} Tester`)
  step('contact created; the toast said so')

  await page.fill('[data-test=contacts-search]', 'playwright ltd')
  assert.equal(await page.locator('[data-test^=contact-row-]').count(), 1, 'search finds exactly the new contact')
  await page.fill('[data-test=contacts-search]', 'zzzz-nothing')
  await page.waitForSelector('[data-test=contacts-none]')
  await page.fill('[data-test=contacts-search]', '')
  step('search works')

  await page.locator('[data-test^=contact-row-]', { hasText: NAME }).click()
  assert.match((await page.textContent('[data-test=contact-view]')) ?? '', /\+44 20 7946 0000/)
  await looks(page, 'contact-view'); await page.screenshot({ path: OUT + '/desktop-light-contact-view.png' })
  await page.click('[data-test=contact-edit]')
  await page.fill('[data-test=contact-org]', 'Playwright Group')
  await page.click('[data-test=contact-save]')
  await page.waitForFunction(() => /Contact saved/.test(document.querySelector('[data-test=toasts]')?.textContent || ''))
  await page.waitForSelector('text=Playwright Group')
  await page.locator('[data-test^=contact-row-]', { hasText: NAME }).click()
  assert.match((await page.textContent('[data-test=contact-view]')) ?? '', /\+44 20 7946 0000/)
  assert.match((await page.textContent('[data-test=contact-view]')) ?? '', /Made by the test/)
  step('contact edited; the phone number and the note survived the round trip')
  await page.keyboard.press('Escape')

  // another device saves the contact while this one has it open for editing: this edit is refused in plain words, and the
  // newer version is loaded
  await page.locator('[data-test^=contact-row-]', { hasText: NAME }).click()
  await page.click('[data-test=contact-edit]')
  await page.evaluate(async (n) => {
    const { contacts } = await window.__phe.hubCall({ op: 'contacts.list' })
    const c = contacts.find((x: { name: string }) => x.name.includes(n))
    await window.__phe.hubCall({ op: 'contacts.save', contact: { ...c, org: 'Changed elsewhere' } })
  }, NAME)
  await page.fill('[data-test=contact-org]', 'Changed here')
  await page.click('[data-test=contact-save]')
  await page.waitForFunction(() => /changed on another device/.test(document.querySelector('[data-test=contact-form], .q-dialog')?.textContent || ''))
  await page.keyboard.press('Escape')
  await page.waitForSelector('text=Changed elsewhere')
  step('an edit of a contact changed on another device: refused in plain words, the newer version shown')
  await go('devices'); await go('contacts'); await page.waitForSelector(`text=${NAME} Tester`)

  // initials of a name that starts with an emoji or another character outside the basic plane: whole, not half a character
  await tool(page, 'New contact')
  await page.fill('[data-test=contact-given]', '\u{1F33B}Sun' + stamp)
  await page.click('[data-test=contact-save]')
  const av = page.locator('[data-test^=contact-row-]', { hasText: 'Sun' + stamp }).locator('.ph-avatar')
  await av.waitFor()
  assert.equal(await av.textContent(), '\u{1F33B}', 'the initial is the whole emoji')
  await page.evaluate(async (n) => {
    const { contacts } = await window.__phe.hubCall({ op: 'contacts.list' })
    for (const c of contacts.filter((x: { name: string }) => x.name.includes(n))) await window.__phe.hubCall({ op: 'contacts.delete', href: c.href, etag: c.etag })
  }, 'Sun' + stamp)
  step('initials keep an emoji whole')

  // delete with Undo: the contact comes back; delete again and let the toast run out: it is gone on the server
  await page.locator('[data-test^=contact-row-]', { hasText: NAME }).click()
  await page.click('[data-test=contact-delete]')
  await page.waitForSelector('[data-test=toast-action]')
  await page.click('[data-test=toast-action]')
  await page.waitForSelector(`text=${NAME} Tester`)
  step('delete then Undo: the contact is still there')
  await page.locator('[data-test^=contact-row-]', { hasText: NAME }).click()
  await page.click('[data-test=contact-delete]')
  await page.waitForTimeout(300)
  await page.reload() // mid-toast: the delete still happens, once the app is back
  await page.waitForTimeout(5000)
  await go('devices')
  await go('contacts')
  await page.waitForTimeout(1500)
  assert.equal(await page.locator('[data-test^=contact-row-]', { hasText: NAME }).count(), 0, 'deleted on the server')
  assert.equal(await page.locator('[data-test^=contact-row-]').count(), before)
  step('delete, and reload while the toast is up: still gone on the server')

  // ---- calendar ----
  await go('calendar')
  await page.waitForSelector('[aria-label="New event"]')
  await page.waitForTimeout(1200)
  const today = new Date()
  const iso = `${today.getFullYear()}-${String(today.getMonth() + 1).padStart(2, '0')}-${String(today.getDate()).padStart(2, '0')}`
  await shots('calendar')
  await tool(page, 'New event')
  await page.fill('[data-test=event-title]', `Event ${stamp}`)
  await page.fill('[data-test=event-start-date]', iso)
  await page.fill('[data-test=event-start-time]', '14:00')
  await page.fill('[data-test=event-end-date]', iso)
  await page.fill('[data-test=event-end-time]', '15:30')
  await page.fill('[data-test=event-location]', 'Room 4')
  await looks(page, 'event-form'); await page.screenshot({ path: OUT + '/desktop-light-event-form.png' })
  await page.click('[data-test=event-save]')
  await page.waitForFunction(() => /Event added/.test(document.querySelector('[data-test=toasts]')?.textContent || ''))
  await page.waitForSelector(`text=Event ${stamp}`)
  step('event created and listed under today')
  await shots('calendar-events')

  await page.locator('[data-test=event-row]', { hasText: `Event ${stamp}` }).click()
  assert.match((await page.textContent('[data-test=event-view]')) ?? '', /Room 4/)
  await page.click('[data-test=event-edit]')
  await page.fill('[data-test=event-title]', `Event ${stamp} (moved)`)
  await page.fill('[data-test=event-start-time]', '16:00')
  await page.fill('[data-test=event-end-time]', '17:00')
  await page.click('[data-test=event-save]')
  await page.waitForSelector(`text=Event ${stamp} (moved)`)
  const row = page.locator('[data-test=event-row]', { hasText: `Event ${stamp} (moved)` })
  assert.match((await row.textContent()) ?? '', /4:00|16:00/)
  step('event edited: new title and time')

  await page.click('[data-test=cal-next]')
  await page.waitForTimeout(1000)
  assert.equal(await page.locator('[data-test=event-row]', { hasText: stamp }).count(), 0, 'not in the next month')
  await page.click('[data-test=cal-today]')
  await page.waitForSelector(`text=Event ${stamp} (moved)`)
  step('month navigation')

  await row.click()
  await page.click('[data-test=event-delete]')
  await page.waitForSelector('[data-test=toast-action]')
  await page.waitForTimeout(5500)
  await go('devices')
  await go('calendar')
  await page.waitForTimeout(1500)
  assert.equal(await page.locator('[data-test=event-row]', { hasText: stamp }).count(), 0, 'event deleted on the server')
  step('event deleted')

  // ---- month grid (the default view) and the agenda toggle; times are written with the browser's zone ----
  await go('calendar')
  await page.waitForSelector('[data-test=cal-grid]')
  await tool(page, 'New event')
  await page.fill('[data-test=event-title]', `Zoned ${stamp}`)
  await page.fill('[data-test=event-start-date]', iso)
  await page.fill('[data-test=event-start-time]', '10:15')
  await page.fill('[data-test=event-end-date]', iso)
  await page.fill('[data-test=event-end-time]', '11:15')
  assert.match((await page.textContent('[data-test=event-zone]')) ?? '', /time zone \(.+\)/)
  await page.click('[data-test=event-save]')
  await page.waitForSelector('[data-test=cal-selected] >> text=Zoned ' + stamp)
  await page.waitForSelector(`[data-test=cal-day-${iso}] .ph-chip`)
  assert.match((await page.locator('[data-test=cal-selected]').textContent()) ?? '', /10:15|10:15 AM/)
  step('month grid: the event shows on its day (chip) and in the selected-day list at the time that was entered')
  await shots('calendar-month')
  await page.click('[data-test=cal-view] >> text=Agenda')
  await page.waitForSelector(`text=Zoned ${stamp}`)
  await page.click('[data-test=cal-view] >> text=Month')
  await page.waitForSelector('[data-test=cal-grid]')
  step('agenda toggle')
  await page.locator('[data-test=event-row]', { hasText: `Zoned ${stamp}` }).click()
  await page.click('[data-test=event-delete]')
  await page.waitForTimeout(5500)

  // ---- app passwords as rows in Devices ----
  await go('devices')
  await page.waitForSelector('[data-test=apppw-new]')
  await page.click('[data-test=apppw-new]')
  await page.fill('[data-test=apppw-name]', `pw-test ${stamp}`)
  await page.click('[data-test=apppw-create]')
  await page.waitForSelector('[data-test=apppw-secret-dialog]')
  const secret = ((await page.textContent('[data-test=apppw-secret]')) ?? '').trim()
  assert.match(secret, /^app_/)
  await looks(page, 'apppw-secret'); await page.screenshot({ path: OUT + '/desktop-light-apppw-secret.png' })
  await page.click('[data-test=apppw-done]')
  await page.waitForSelector(`text=pw-test ${stamp}`)
  step('app password created (shown once), listed in Devices')
  await shots('devices-apppw')
  await page.locator('[data-test^=apppw-row-]', { hasText: `pw-test ${stamp}` }).locator('[data-test^=apppw-revoke-]').click()
  assert.match((await page.textContent('[data-test=devices-confirm]')) ?? '', /can no longer read your mail/, 'asked in the app, not the browser')
  await page.click('[data-test=devices-confirm-ok]')
  await page.waitForFunction((n) => !(document.body.textContent ?? '').includes(n), `pw-test ${stamp}`, { timeout: 10000 })
  step('app password switched off: the row is gone')

  // ---- mail, read-only ----
  await go('mail')
  await page.waitForSelector('.x-cl__title.is-menu') // the folders are the views in the title's menu
  await page.waitForTimeout(1500)
  await shots('mail')
  const mailCount = await page.locator('[data-test^=mail-row-]').count()
  if (mailCount > 0) {
    await page.click('[data-test=mail-row-0]')
    await page.waitForSelector('[data-test=mail-view-body]')
    assert(((await page.textContent('[data-test=mail-view-subject]')) ?? '').length > 0)
    assert(((await page.textContent('[data-test=mail-view-body]')) ?? '').length > 0)
    await page.screenshot({ path: OUT + '/desktop-light-mail-view.png' })
    await page.keyboard.press('Escape')
    step('mail: folder list, ' + mailCount + ' message(s) in the inbox, one opened and read')
  } else {
    step('mail: folders load; the inbox is empty (nothing to read)')
  }

  // ---- mail actions: send to the hub's own mailbox, mark, reply, move and delete with Undo; everything is cleaned up afterwards ----
  const OWNER = process.env.OWNER
  assert(OWNER, 'OWNER (the hub owner address) is required')
  const SUBJ = `Mail test ${stamp}`
  const purge = () => page.evaluate(async (s) => {
    const { folders } = await window.__phe.hubCall({ op: 'mail.folders' })
    for (const f of folders) {
      const { mails } = await window.__phe.hubCall({ op: 'mail.list', folder: f.id })
      for (const m of mails || []) {
        if (!m.subject.includes(s)) continue
        await window.__phe.hubCall({ op: 'mail.delete', id2: m.id })
        if (f.role !== 'trash') await window.__phe.hubCall({ op: 'mail.delete', id2: m.id }) // a second delete from Trash destroys it
      }
    }
  }, stamp)
  const selectFolder = async (name: string | RegExp) => {
    await page.click('.x-cl__title.is-menu')
    await page.locator('.x-cl__views .x-cl__item', { hasText: name }).first().click()
    await page.waitForTimeout(900)
  }
  const waitRow = async (text: string, tries = 12) => {
    for (let i = 0; i < tries; i++) {
      if (await page.locator('[data-test^=mail-row-]', { hasText: text }).count()) return
      await page.click('.x-cl__actions [aria-label="Refresh"]')
      await page.waitForTimeout(1000)
    }
    assert.fail('no mail row with ' + text)
  }
  try {
    await go('mail')
    await page.waitForSelector('.x-cl__actions [aria-label="Write"]') // the page's actions sit in the frame's bar
    await page.click('.x-cl__actions [aria-label="Write"]')
    await page.fill('[data-test=mail-subject]', SUBJ)
    await page.click('[data-test=mail-send]')
    await page.waitForFunction(() => /Enter who the message is to/.test(document.querySelector('[data-test=mail-compose-form]')?.textContent || ''))
    await page.fill('[data-test=mail-to]', 'not an address')
    await page.click('[data-test=mail-send]')
    await page.waitForFunction(() => /isn't an email address/.test(document.querySelector('[data-test=mail-compose-form]')?.textContent || ''))
    step('no recipient, or one that is not an address: said before anything is sent')
    await page.fill('[data-test=mail-to]', 'someone@elsewhere.example')
    await page.fill('[data-test=mail-subject]', SUBJ)
    await page.fill('[data-test=mail-body]', 'Hello from the test.')
    await page.click('[data-test=mail-send]')
    await page.waitForFunction(() => /switched off/.test(document.querySelector('[data-test=mail-compose-form]')?.textContent || ''))
    step('sending outside the hub is refused with a clear message')
    await page.fill('[data-test=mail-to]', OWNER)
    await looks(page, 'mail-compose'); await page.screenshot({ path: OUT + '/desktop-light-mail-compose.png' })
    await page.click('[data-test=mail-send]')
    await page.waitForFunction(() => /Message sent/.test(document.querySelector('[data-test=toasts]')?.textContent || ''))
    await waitRow(SUBJ)
    step('composed and sent to the hub owner; it arrived in the inbox')

    const row = () => page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).first()
    assert.equal(await row().locator('[data-test=mail-unread]').count(), 1, 'a new message is unread')
    await row().click()
    await page.waitForSelector('[data-test=mail-view-body]')
    assert.match((await page.textContent('[data-test=mail-view-body]')) ?? '', /Hello from the test/)
    await page.click('[data-test=mail-toggle-read]')
    await page.waitForFunction(() => /Marked as read/.test(document.querySelector('[data-test=toasts]')?.textContent || ''))
    await page.keyboard.press('Escape')
    await page.click('.x-cl__actions [aria-label="Refresh"]')
    await page.waitForTimeout(1200)
    assert.equal(await row().locator('[data-test=mail-unread]').count(), 0, 'marked read on the server')
    await row().click()
    await page.click('[data-test=mail-toggle-read]')
    await page.waitForFunction(() => /Marked as unread/.test(document.querySelector('[data-test=toasts]')?.textContent || ''))
    await page.keyboard.press('Escape')
    await page.click('.x-cl__actions [aria-label="Refresh"]')
    await page.waitForTimeout(1200)
    assert.equal(await row().locator('[data-test=mail-unread]').count(), 1, 'marked unread again')
    step('mark as read and as unread reach the hub')
    await shots('mail-actions')

    // reply
    await row().click()
    await looks(page, 'mail-reader'); await page.screenshot({ path: OUT + '/desktop-light-mail-reader.png' })
    await page.click('[data-test=mail-reply]')
    assert.equal(await page.inputValue('[data-test=mail-to]'), OWNER)
    assert.equal(await page.inputValue('[data-test=mail-subject]'), 'Re: ' + SUBJ)
    assert.match(await page.inputValue('[data-test=mail-body]'), /> Hello from the test/)
    await page.click('[data-test=mail-send]')
    await page.waitForFunction(() => /Message sent/.test(document.querySelector('[data-test=toasts]')?.textContent || ''))
    await waitRow('Re: ' + SUBJ)
    step('reply: recipient, subject and quoted text prefilled; the answer arrived')

    // delete one message, then open another before the Undo toast runs out: the one deleted is the one that goes
    await page.locator('[data-test^=mail-row-]', { hasText: 'Re: ' + SUBJ }).first().click()
    await page.click('[data-test=mail-delete]')
    await page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).filter({ hasNotText: 'Re:' }).first().click()
    await page.waitForSelector('[data-test=mail-view-body]')
    await page.waitForTimeout(5500)
    await page.keyboard.press('Escape')
    await page.click('.x-cl__actions [aria-label="Refresh"]')
    await page.waitForTimeout(1200)
    assert.equal(await page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).filter({ hasNotText: 'Re:' }).count(), 1, 'the message opened after Delete stays')
    assert.equal(await page.locator('[data-test^=mail-row-]', { hasText: 'Re: ' + SUBJ }).count(), 0, 'the message deleted is gone')
    step('delete, then open another message at once: only the deleted one goes')

    // move with Undo, then for real
    await page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).filter({ hasNotText: 'Re:' }).first().click()
    await page.click('[data-test=mail-move]')
    await page.click('[data-test=mail-move-junk]')
    await page.waitForSelector('[data-test=toast-action]')
    await page.click('[data-test=toast-action]')
    await page.waitForTimeout(500)
    assert.ok(await page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).filter({ hasNotText: 'Re:' }).count(), 'Undo brings the message back')
    await page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).filter({ hasNotText: 'Re:' }).first().click()
    await page.click('[data-test=mail-move]')
    await page.click('[data-test=mail-move-junk]')
    await page.waitForTimeout(5500)
    await selectFolder(/Junk|Spam/i)
    await waitRow(SUBJ)
    step('move to Junk: Undo works; letting the toast run out moves it on the hub')

    // delete: to Trash, then for good
    await page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).first().click()
    await page.click('[data-test=mail-delete]')
    await page.waitForTimeout(5500)
    await selectFolder(/Trash|Deleted/i)
    await waitRow(SUBJ)
    await page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).filter({ hasNotText: 'Re:' }).first().click()
    await page.click('[data-test=mail-delete]')
    await page.waitForTimeout(5500)
    await page.click('.x-cl__actions [aria-label="Refresh"]')
    await page.waitForTimeout(1200)
    assert.equal(await page.locator('[data-test^=mail-row-]', { hasText: SUBJ }).filter({ hasNotText: 'Re:' }).count(), 0, 'deleted for good from Trash')
    step('delete: Trash first, then destroyed from Trash')

    // the sanitised HTML view, when a message has one: a sandboxed frame without any network access
    await selectFolder(/Inbox/i)
    const n = await page.locator('[data-test^=mail-row-]').count()
    for (let i = 0; i < Math.min(n, 6); i++) {
      await page.click(`[data-test=mail-row-${i}]`)
      await page.waitForSelector('[data-test=mail-view-body]')
      if (await page.locator('[data-test=mail-format]').count()) {
        await page.locator('[data-test=mail-format]').getByText('Formatted view').click()
        const fr = page.locator('[data-test=mail-frame]')
        assert.equal(await fr.getAttribute('sandbox'), 'allow-popups allow-popups-to-escape-sandbox')
        const doc = await fr.getAttribute('srcdoc')
        assert(doc !== null, 'the mail is shown in a srcdoc frame') // (a missing document must not pass the checks below)
        assert.match(doc, /default-src 'none'/)
        assert.doesNotMatch(doc, /<img|<script/i)
        step('formatted view: sandboxed frame, content policy forbids every load, no images or scripts')
        break
      }
      await page.keyboard.press('Escape')
    }

    // ---- an HTML message, delivered locally: the Formatted view must load nothing ----
    const HSUBJ = `HTML test ${stamp}`
    const canary: string[] = []
    page.on('request', (r) => { if (r.url().includes('canary.test')) canary.push(r.url()) })
    const evilHtml = '<p>Hello <b>formatted</b> world</p><img src="http://canary.test/pixel.gif?img"><script>document.title="pwned";fetch("http://canary.test/script")</script>' +
      '<link rel="stylesheet" href="http://canary.test/x.css"><div style="background:url(http://canary.test/bg)">styled</div>' +
      '<p><a href="https://example.org/x">a link</a> <a href="javascript:fetch(\'http://canary.test/js\')">bad link</a></p><img src="x" onerror="fetch(\'http://canary.test/onerror\')">' +
      '<iframe src="http://canary.test/frame"></iframe><form action="http://canary.test/form"><input name="q"></form>'
    await page.evaluate(([to, s, h]) => window.__phe.hubCall({ op: 'mail.send', rcpt: to, subject: s, body: 'Plain version of the message.', htmlbody: h }), [OWNER, HSUBJ, evilHtml])
    await page.click('.x-cl__actions [aria-label="Refresh"]')
    await waitRow(HSUBJ)
    await page.locator('[data-test^=mail-row-]', { hasText: HSUBJ }).first().click()
    await page.waitForSelector('[data-test=mail-view-body]')
    assert.match((await page.textContent('[data-test=mail-view-body]')) ?? '', /Plain version of the message/)
    await page.locator('[data-test=mail-format]').getByText('Formatted view').click()
    const frame = page.frameLocator('[data-test=mail-frame]')
    await frame.locator('b').waitFor()
    assert.equal(await frame.locator('b').textContent(), 'formatted')
    for (const bad of ['img', 'script', 'link', 'iframe', 'form', 'input', 'style']) {
      assert.equal(await frame.locator(bad).count(), bad === 'style' ? 1 : 0, `<${bad}> in the formatted view`) // the one <style> is our own, in the page template
    }
    const a = frame.locator('a')
    assert.equal(await a.count(), 1, 'the javascript: link is gone, the https link stays')
    assert.equal(await a.getAttribute('href'), 'https://example.org/x')
    assert.equal(await a.getAttribute('target'), '_blank')
    assert.match((await a.getAttribute('rel')) ?? '', /noreferrer/)
    const srcdoc = await page.locator('[data-test=mail-frame]').getAttribute('srcdoc')
    assert(srcdoc !== null, 'the mail is shown in a srcdoc frame') // (a missing document must not pass the checks below)
    assert.doesNotMatch(srcdoc, /canary|<img|<script|onerror|javascript:/i, 'nothing remote or active is left in the document')
    assert.match(srcdoc, /default-src 'none'/)
    const inner = page.frames().find((f) => f.url() === 'about:srcdoc')
    assert(inner, 'the mail frame is loaded')
    assert.notEqual(await inner.evaluate(() => document.title), 'pwned', 'the script did not run')
    await page.waitForTimeout(2000)
    assert.deepEqual(canary, [], 'no request to the canary host: no image, style, script, frame or form was loaded')
    step('formatted view of an HTML message: bold text shown; remote image, script, stylesheet, frame, form and onerror load nothing (0 canary requests)')
    for (const scheme of ['light', 'dark'] as const) {
      await page.emulateMedia({ colorScheme: scheme })
      await page.waitForTimeout(250)
      await page.screenshot({ path: `${OUT}/desktop-${scheme}-mail-formatted.png` })
    }
    await page.emulateMedia({ colorScheme: 'light' })
    await page.keyboard.press('Escape')
  } finally {
    await page.keyboard.press('Escape').catch(() => {})
    await purge().catch((e) => console.error('cleanup:', e.message))
  }
  console.log('HUB PASS')
} catch (e) {
  console.error('HUB FAIL:', (e as Error).message)
  try { console.error('page text:', ((await page.textContent('#main')) ?? '').replace(/\s+/g, ' ').slice(0, 600)) } catch { /* the page is gone */ }
  console.error(log.slice(-12).join('\n'))
  await page.screenshot({ path: OUT + '/hub-fail.png' }).catch(() => {})
  process.exitCode = 1
} finally {
  await browser.close()
}
