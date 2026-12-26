// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Chats page with a FAKE PHONE: a second paired browser context plays the phone's SMS service (it signs /sms/sync calls with its device
// key). The owner's browser lists the conversation, sends a message through that phone, and watches the status follow the phone's acks.
//   BASE=http://localhost:8080 CODES=<managing>,<plain> OUT=/out node --experimental-strip-types chats.ts
import { chromium } from 'playwright'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'

const BASE = process.env.BASE || 'http://localhost:8080'
const OUT = process.env.OUT || '.'
const [MANAGE, PLAIN] = (process.env.CODES || '').split(',')
assert(MANAGE && PLAIN, 'CODES=<managing>,<plain> is required')
const browser = await chromium.launch()
const log: string[] = []
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)

async function pairIn(code: string, name: string, viewport: { width: number; height: number }) {
  const ctx = await browser.newContext({ bypassCSP: true, viewport })
  const page = await ctx.newPage()
  page.on('pageerror', (e) => log.push('pageerror: ' + e.message))
  await page.goto(BASE)
  await page.fill('[data-test=code]', code)
  await page.fill('[data-test=name]', name)
  await page.click('[data-test=pair]')
  await page.waitForFunction(() => window.__phe && window.__phe.state.status === 'online')
  return page
}
const owner = await pairIn(MANAGE, 'Owner browser', { width: 1000, height: 900 })
const phone = await pairIn(PLAIN, 'Test phone', { width: 400, height: 700 })
const sync = (body: Record<string, unknown>) => phone.evaluate((b) => window.__phe.apiCall('POST', '/sms/sync', b), body)
async function shots(name: string) {
  for (const scheme of ['light', 'dark'] as const) {
    await owner.emulateMedia({ colorScheme: scheme })
    await owner.waitForTimeout(250)
    await owner.screenshot({ path: `${OUT}/chats-${scheme}-${name}.png` })
  }
  await owner.emulateMedia({ colorScheme: 'light' })
}

await owner.goto(BASE + '/#/chats')
await owner.waitForSelector('[data-test=no-sms-devices]')
step('no phone syncs yet: the page says so')

const now = Math.floor(Date.now() / 1000)
const up = await sync({ messages: [
  { id: 'p-1', number: '+49 171 5550100', dir: 'in', body: 'Are you coming tonight?', ts: now - 300 },
  { id: 'p-2', number: '0171 5550100', dir: 'out', body: 'Yes, around eight', ts: now - 240, status: 'sent' },
  { id: 'p-3', number: '+49 171 5550100', dir: 'in', body: 'Great, see you', ts: now - 200 },
  { id: 'p-4', number: 'BANK', dir: 'in', body: 'Your code is 123456', ts: now - 100 },
] })
assert.equal(up.accepted, 4)
assert.equal((await sync({ messages: [{ id: 'p-1', number: '0171 5550100', dir: 'in', body: 'Are you coming tonight?', ts: now - 300 }] })).accepted, 0, 'a retry stores nothing')
step('the phone uploaded 4 messages; a retry added none')

await owner.waitForSelector('[data-test=conv]', { timeout: 15000 })
assert.equal(await owner.locator('[data-test=conv]').count(), 2, 'two conversations: the person (both spellings of the number) and the sender id')
assert.equal(await owner.locator('[data-test=no-sms-devices]').count(), 0)
await owner.locator('[data-test=conv]', { hasText: 'see you' }).click()
await owner.waitForFunction(() => document.querySelectorAll('[data-test=msg]').length === 3)
assert(await owner.locator('[data-test=send-via]').count() >= 1)
await shots('1-thread')
step('conversation by number: 3 messages in one thread (+49 and 0171 spellings merged)')

// a link opens only after the question, and leads where the question says
await sync({ messages: [{ id: 'link-1', number: '+49 171 5550100', dir: 'in', body: 'Look (https://bank.example.org@evil.example.com/a_b?c=1), or www.b\u00fccher.example.org.\nfile:///etc/passwd', ts: now - 190 }] })
await owner.waitForFunction(() => document.querySelectorAll('[data-test=msg] .ph-link').length === 2)
// the lists of harmful sites, which the server fetches when it is asked for the first time
const lists = createServer((q, res) => res.end(q.url === '/hagezi.txt' ? '# a list\nexample.com\n' : q.url === '/phishing.txt' ? 'evil.example.com\n' : '')).listen(8099)
let opened = 0
await owner.context().route(/example\.(com|org)/, (r) => { opened++; return r.fulfill({ contentType: 'text/html', body: 'there' }) })
const links = owner.locator('[data-test=msg] .ph-link')
assert.deepEqual(await links.allTextContents(), ['https://bank.example.org@evil.example.com/a_b?c=1', 'www.b\u00fccher.example.org'])
assert.equal(await links.first().evaluate((e) => getComputedStyle(e).textDecorationLine), 'underline')
await links.first().click({ button: 'middle' })
await links.nth(1).focus()
await owner.keyboard.press('Enter')
await owner.locator('[data-test=link-site]', { hasText: /^www\.xn--bcher-kva\.example\.org$/ }).waitFor()
assert.equal(await owner.locator('[data-test=link-why]').count(), 0, 'letters of a language are nothing bad')
await owner.locator('[data-test=link-look]').waitFor({ state: 'detached' }) // there was no list to look in yet, and nothing is said of it
await shots('link')
await owner.locator('.q-dialog:focus-within').waitFor({ state: 'attached' })
await owner.keyboard.press('Enter') // Cancel has the keyboard
await owner.locator('[data-test=link-dialog]').waitFor({ state: 'detached' })
assert.equal(opened, 0, 'nothing opened without a yes')
await links.first().click()
await owner.locator('[data-test=link-site]', { hasText: /^evil\.example\.com$/ }).waitFor()
for (let i = 0; !await owner.locator('[data-test=link-listed]').count(); i++) { // until the lists are there
  assert(i < 20, 'the lists never came')
  await owner.waitForTimeout(500)
  await owner.locator('[data-test=link-cancel]').click()
  await links.first().click()
  await owner.locator('[data-test=link-look]').waitFor({ state: 'detached' })
}
assert.equal(await owner.locator('[data-test=link-listed]').textContent(), 'This site is on a list of harmful sites: HaGeZi Threat Intelligence Feeds and Phishing.Database.')
await owner.locator('[data-test=link-dialog]', { hasText: 'This link may be harmful' }).waitFor()
assert.match((await owner.locator('[data-test=link-open]').textContent())!, /Open anyway/)
assert.deepEqual(await owner.locator('[data-test=link-why]').allTextContents(), ['It begins with “bank.example.org”, but it does not lead there.'])
await shots('link-careful')
const [tab] = await Promise.all([owner.context().waitForEvent('page'), owner.locator('[data-test=link-open]').click()])
await tab.waitForURL('https://bank.example.org@evil.example.com/a_b?c=1')
assert.equal(await tab.evaluate(() => window.opener), null)
await tab.close()
await owner.locator('[data-test=link-dialog]').waitFor({ state: 'detached' })
await links.nth(1).click()
await owner.locator('[data-test=link-look]', { hasText: 'is not on the lists of harmful sites' }).waitFor()
await owner.locator('[data-test=link-dialog]', { hasText: 'Open this link?' }).waitFor()
await shots('link-clear')
await owner.keyboard.press('Escape')
await owner.locator('[data-test=link-dialog]').waitFor({ state: 'detached' })
step('a link asks first, says the site it really leads to, and what looks wrong with it')

await owner.fill('[data-test=sms-text]', 'Running late, 10 minutes')
await owner.click('[data-test=sms-send]')
await owner.waitForFunction(() => document.querySelectorAll('[data-test=msg]').length === 5)
assert.match((await owner.locator('[data-test=msg]').last().textContent()) ?? '', /waiting for the phone/)
step('sent from the web: queued for the phone')

// the phone's next sync picks it up, sends, reports
const r = await sync({})
assert.equal(r.pending.length, 1)
assert.equal(r.pending[0].body, 'Running late, 10 minutes')
assert.match(r.pending[0].number, /5550100/)
await sync({ acks: [{ out_id: r.pending[0].out_id, id: 'p-5', status: 'sent' }] })
await owner.waitForFunction(() => /^sent$/.test(document.querySelectorAll('[data-test=msg-status]')[document.querySelectorAll('[data-test=msg-status]').length - 1]?.textContent?.trim() ?? ''), null, { timeout: 15000 })
await sync({ acks: [{ out_id: r.pending[0].out_id, id: 'p-5', status: 'delivered' }] })
await owner.waitForFunction(() => /^delivered$/.test(document.querySelectorAll('[data-test=msg-status]')[document.querySelectorAll('[data-test=msg-status]').length - 1]?.textContent?.trim() ?? ''), null, { timeout: 15000 })
await shots('2-delivered')
step('the status follows the phone: waiting, sent, delivered')

// a failure is shown plainly
await owner.fill('[data-test=sms-text]', 'This one fails')
await owner.click('[data-test=sms-send]')
const r2 = await (async () => { for (let i = 0; i < 20; i++) { const x = await sync({}); if (x.pending.length) return x; await owner.waitForTimeout(300) } })()
await sync({ acks: [{ out_id: r2.pending[0].out_id, id: 'p-6', status: 'failed', error: 'no signal' }] })
await owner.waitForFunction(() => /not sent \(no signal\)/.test(document.body.textContent ?? ''), null, { timeout: 15000 })
await shots('3-failed')
step('a failed send is shown with the reason')

// a device that may read the messages and nothing more shows them without a field, and the server refuses a send. It is one of its
// own: a browser that shows Chats tells the server which commands it takes, and the one that stands in for the phone would then take none
const { code } = await owner.evaluate(() => window.__phe.apiCall('POST', '/phe/pair/code', { manage: false, access: { sms: 'read', ai: 'on' } })) as { code: string }
const reader = await pairIn(code, 'Reader', { width: 400, height: 700 })
await reader.goto(BASE + '/#/chats')
await reader.locator('[data-test=conv]', { hasText: /5550100/ }).click()
await reader.waitForSelector('[data-test=sms-read-only]')
assert.equal(await reader.locator('[data-test=sms-text]').count(), 0, 'no field to write in')
assert.equal(await reader.locator('[data-test=new-chat]').count(), 0, 'and no new message')
await assert.rejects(reader.evaluate(() => window.__phe.apiCall('POST', '/sms/send', { number: '0171 5550100', body: 'no' })), /can only read text messages/)
step('a device that may only read: the messages, no field, and a send is refused')
// a new message to a new number works
await owner.click('[data-test=new-chat]')
await owner.fill('[data-test=new-number]', '0176 5550199')
await owner.fill('[data-test=sms-text]', 'Hello, new number')
await owner.click('[data-test=sms-send]')
await owner.waitForFunction(() => document.querySelectorAll('[data-test=conv]').length === 3)
step('a new conversation can be started from the web')

// drain what the phone has to send, so the next checks count only their own
for (let i = 0; i < 20; i++) { const x = await sync({}); if (!x.pending.length) break; await sync({ acks: x.pending.map((p: { out_id: number }, k: number) => ({ out_id: p.out_id, id: 'd-' + k, status: 'sent' })) }) }

// Ctrl+Enter pressed twice quickly sends once
await owner.locator('[data-test=conv]', { hasText: /5550100/ }).click()
await owner.fill('[data-test=sms-text]', 'Only once please')
await owner.press('[data-test=sms-text]', 'Control+Enter')
await owner.press('[data-test=sms-text]', 'Control+Enter')
await owner.waitForTimeout(1500)
const twice = await sync({})
assert.equal(twice.pending.filter((p: { body: string }) => p.body === 'Only once please').length, 1, 'Ctrl+Enter twice queued one message')
await sync({ acks: twice.pending.map((p: { out_id: number }, k: number) => ({ out_id: p.out_id, id: 't-' + k, status: 'sent' })) })
step('Ctrl+Enter twice: one message')

// a "new" message to someone already in the list, typed another way, opens that person's conversation (not the newest one)
await owner.click('[data-test=new-chat]')
await owner.fill('[data-test=new-number]', '0176 5550199')
await owner.fill('[data-test=sms-text]', 'Newest conversation')
await owner.click('[data-test=sms-send]')
await owner.waitForTimeout(800)
await owner.click('[data-test=new-chat]')
await owner.fill('[data-test=new-number]', '+49 171 5550100')
await owner.fill('[data-test=sms-text]', 'Same person, other spelling')
await owner.click('[data-test=sms-send]')
await owner.waitForFunction(() => { const t = document.querySelector('[data-test=thread]')?.textContent ?? ''; return /see you/.test(t) && /Same person, other spelling/.test(t) }, null, { timeout: 10000 })
assert.equal(await owner.locator('[data-test=conv]').count(), 3, 'no extra conversation for the other spelling')
await shots('4-same-person')
step('a new message to a known number, typed another way, opens that person')
// a slow thread answers after another conversation was opened: the one open keeps its own messages
await owner.route(/\/sms\/thread\?key=.*5550199/, async (r) => { await new Promise((ok) => setTimeout(ok, 2500)); await r.continue() })
await owner.locator('[data-test=conv]', { hasText: /5550199/ }).click()
await owner.locator('[data-test=conv]', { hasText: /5550100/ }).click()
await owner.waitForTimeout(3500)
const shown = (await owner.textContent('[data-test=thread]')) ?? ''
assert.match(shown, /Same person, other spelling/, 'the open conversation shows its messages')
assert.doesNotMatch(shown, /Newest conversation/, "the slow conversation's messages did not land here")
await owner.unroute(/\/sms\/thread\?key=.*5550199/)
// the newest message is in view when a conversation opens
assert.ok(await owner.evaluate(() => { const l = document.querySelector('.ph-msgs')!; return l.scrollHeight - l.scrollTop - l.clientHeight < 40 }), 'scrolled to the newest message')
step('a slow conversation does not replace the one opened after it; the newest message is in view')

// the lists can be turned off, for all devices
await owner.goto(BASE + '/#/settings/security')
await owner.locator('[data-test=link-list]', { hasText: /Phishing\.Database\s*1 sites?, checked/ }).waitFor()
assert.equal(await owner.locator('[data-test=link-list]').count(), 2)
await owner.locator('[data-test=link-lists]').scrollIntoViewIfNeeded()
await shots('link-lists')
await owner.locator('[data-test=link-lists-on]').click()
await owner.locator('[data-test=link-list]').first().waitFor({ state: 'detached' })
assert.equal((await owner.evaluate(() => fetch('/phe/linkcheck').then((r) => r.status))), 403, 'only paired devices ask')
step('the lists of harmful sites are shown in Settings, and can be turned off')
lists.close()
assert.deepEqual(log, [], 'page errors: ' + log.join('; '))
await browser.close()
console.log('CHATS PASS')
