// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Agents as contacts in Chats, through the real UI. The AI service is a fake whose answers this suite writes (internal/fakes/talk): an
// answer can be held in its middle for as long as something is looked at, so nothing here depends on being quick. There are
// three browsers: two devices that can manage and a phone with the list of a new device, which is revoked in the end.
//   BASE=http://localhost:8080 CODES=<manage>,<manage>,<plain> AI=http://talk:3100 OUT=/out node --experimental-strip-types agents.ts
import { chromium, type Locator, type Page } from 'playwright'
import assert from 'node:assert/strict'
import { createHash, createHmac, randomBytes } from 'node:crypto'
import { openApp, tool } from './chrome.ts'

const BASE = process.env.BASE || 'http://localhost:8080'
const OUT = process.env.OUT || '.'
const AI = process.env.AI || 'http://talk:3100'
const [MANAGES, MANAGES2, PLAIN] = (process.env.CODES || '').split(',')
assert(MANAGES && MANAGES2 && PLAIN, 'CODES=<manage>,<manage>,<plain> is required')
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)

// ---- the fake service's other side
const suite = async (path: string, body: unknown) => { const r = await fetch(AI + '/suite/' + path, { method: 'POST', body: JSON.stringify(body) }); assert(r.ok, path) }
const next = (text: string, o: { status?: number; hold?: number } = {}) => suite('next', { text, ...o })
const goOn = () => suite('go', {})
interface Asked { model: string; messages: { role: string; content: string }[]; tools?: unknown; functions?: unknown }
const asked = async () => (await (await fetch(AI + '/suite/asked')).json()) as { asked: Asked[]; open: number }

/** Waits until something holds; what it was at the end is in the message. No code in the page: its policy forbids that. */
async function until<T>(what: string, get: () => Promise<T>, ok: (v: T) => boolean): Promise<T> {
  let v: T | undefined
  for (const end = Date.now() + 15000; Date.now() < end; await new Promise((r) => setTimeout(r, 50))) if (ok(v = await get())) return v
  throw new Error(`${what}: ${JSON.stringify(v)}`)
}
await until('the AI service', () => fetch(AI + '/suite/asked').then((r) => r.ok, () => false), (x) => x)
await until('the server', () => fetch(BASE).then((r) => r.ok, () => false), (x) => x)

const browser = await chromium.launch()
const errors: string[] = []
async function pairIn(code: string, name: string, viewport: { width: number; height: number }) {
  const page = await (await browser.newContext({ viewport, serviceWorkers: 'block', colorScheme: 'light' })).newPage()
  await page.addInitScript(() => localStorage.setItem('phecloud-theme', 'system')) // light and dark as the browser says
  page.on('pageerror', (e) => errors.push(`${name}: ${e.message}`))
  page.on('console', (m) => { if (m.type() === 'error' && /Content Security Policy/i.test(m.text())) errors.push(`${name}: ${m.text()}`) })
  await page.goto(BASE)
  await page.fill('[data-test=code]', code)
  await page.fill('[data-test=name]', name)
  await page.click('[data-test=pair]')
  await until(name + ' is online', () => page.evaluate(() => window.__phe?.state.status), (s) => s === 'online')
  return page
}
const call = (p: Page, m: string, path: string, body?: unknown) => p.evaluate(([m, path, body]) => window.__phe.apiCall(m as string, path as string, body as Record<string, unknown>).then((r: unknown) => ({ ok: r }), (e: Error) => ({ no: e.message })), [m, path, body])
async function shots(p: Page, name: string) {
  for (const scheme of ['light', 'dark'] as const) {
    await p.emulateMedia({ colorScheme: scheme })
    await p.waitForTimeout(300)
    await p.screenshot({ path: `${OUT}/agents-${scheme}-${name}.png` })
  }
  await p.emulateMedia({ colorScheme: 'light' })
}
const t = (p: Page, id: string) => p.locator(`[data-test="${id}"]`)
const msgs = (p: Page) => t(p, 'msg').evaluateAll((l) => l.map((e) => [(e as HTMLElement).dataset.state, (e.querySelector('.ph-said') ?? e.querySelector('.ph-bubble'))?.textContent?.trim() ?? '']))
const said = (p: Page, words: RegExp, state = 'done') => until('the last message says ' + words, () => msgs(p), (l) => { const m = l[l.length - 1]; return !!m && m[0] === state && words.test(m[1]!) })
const write = async (p: Page, text: string) => { await t(p, 'agent-text').fill(text); await t(p, 'agent-send').click() }
const choose = async (p: Page, menu: string) => { await t(p, 'agent-menu').click(); await t(p, menu).click() }
/** a conversation in the list by its name */
const conv = (p: Page, name: string) => t(p, 'agent-conv').filter({ has: p.locator('.ph-row2__title', { hasText: new RegExp(`^${name}$`) }) })
const gone = (l: Locator) => l.waitFor({ state: 'detached' })

const a = await pairIn(MANAGES, 'Owner desktop', { width: 1100, height: 850 })
const b = await pairIn(MANAGES2, 'Owner phone', { width: 390, height: 780 })
const other = await pairIn(PLAIN, 'Old phone', { width: 390, height: 780 })

// ---- Settings, AI
await a.goto(BASE + '/#/settings/ai')
await t(a, 'agents-empty').waitFor()
await t(a, 'agent-add').click()
await t(a, 'agent-no-models').waitFor()
await t(a, 'agent-cancel').click()
await gone(t(a, 'agent-form'))
step('no agents at first, and without a service the form says what is missing')

assert('ok' in await call(a, 'POST', '/phe/ai/connections', { id: '', kind: 'openai', name: 'Example AI', url: AI + '/v1', key: 'sk-fake-talk-key', enabled: true }))
async function add(name: string, purpose: string, model: string) {
  await t(a, 'agent-add').click()
  await a.locator('.q-dialog:focus-within', { has: t(a, 'agent-form') }).waitFor({ state: 'attached' })
  await t(a, 'agent-name').locator('input').fill(name)
  await t(a, 'agent-purpose').locator('textarea').fill(purpose)
  await t(a, 'agent-model').click()
  await a.getByRole('option', { name: model + ' · Example AI' }).click()
  assert.match(await t(a, 'agent-runs').innerText(), /Where it runs: talk\.\s+What you write to it goes there\./)
}
await add('Ada', 'Helps me plan trips. Short answers.', 'small')
const pic = await a.evaluate(() => { const c = document.createElement('canvas'); c.width = 400; c.height = 300; const g = c.getContext('2d')!; g.fillStyle = '#2a7'; g.fillRect(0, 0, 400, 300); g.fillStyle = '#fd3'; g.beginPath(); g.arc(200, 150, 90, 0, 7); g.fill(); return c.toDataURL('image/png').split(',')[1] })
await t(a, 'agent-pic').setInputFiles({ name: 'sun.png', mimeType: 'image/png', buffer: Buffer.from(pic, 'base64') })
await t(a, 'agent-pic-remove').waitFor()
await shots(a, 'form')
await t(a, 'agent-save').click()
await t(a, 'agent-row-Ada').waitFor()
await add('Ben', 'Knows about money and prices.', 'large')
await t(a, 'agent-save').click()
await t(a, 'agent-row-Ben').waitFor()
assert.match((await t(a, 'agent-row-Ada').locator('img').getAttribute('src')) ?? '', /^data:image\//)
await t(a, 'agent-row-Ada').scrollIntoViewIfNeeded()
await gone(t(a, 'agent-form'))
await shots(a, 'settings')
await add('', '', 'small')
await t(a, 'agent-save').click()
await t(a, 'agent-form-error').waitFor()
await t(a, 'agent-cancel').click()
step('two agents, one with a picture; one without a name is refused')

// ---- a conversation
await a.goto(BASE + '/#/chats')
await b.goto(BASE + '/#/chats')
await t(a, 'new-chat').click()
await t(a, 'pick-agent').first().waitFor()
assert.equal(await t(a, 'pick-agent').count(), 2)
await shots(a, 'new')
await t(a, 'pick-agent').filter({ hasText: 'Ada' }).click()
await t(a, 'agent-empty').waitFor()
assert.match(await t(a, 'agent-where').innerText(), /talk/)
await next('**Porto** is close, [the timetable](https://trains.example.org/porto) says:\n\n- the train takes `3 hours`\n- <img src=x onerror=alert(1)> is only text', { hold: 14 })
await write(a, 'Where to for a weekend?')
await said(a, /^Porto is/, 'writing')
assert.equal((await asked()).open, 1)
await t(a, 'agent-stop').waitFor()
await conv(b, 'Ada').click()
await said(b, /^Porto is/, 'writing')
await shots(a, 'writing')
step('the beginning of an answer shows in both browsers while the rest is being written')

await a.reload()
await conv(a, 'Ada').click()
await said(a, /^Porto is/, 'writing')
await goOn()
for (const p of [a, b]) {
  await said(p, /is only text$/)
  assert.equal(await p.locator('.ph-said strong').innerText(), 'Porto')
  assert.equal(await p.locator('.ph-said img').count(), 0, 'nothing in an answer becomes a part of the page')
  assert.equal(await p.locator('.ph-said p').first().textContent(), 'Porto is close, the timetable (https://trains.example.org/porto) says:')
  await p.locator('.ph-said .ph-link').click()
  await t(p, 'link-site').filter({ hasText: /^trains\.example\.org$/ }).waitFor()
  await t(p, 'link-cancel').click()
  await gone(t(p, 'link-dialog'))
}
assert.equal((await msgs(a)).length, 2)
step('reloaded in the middle of the answer: it goes on where it was, and ends in both')

const first = (await asked()).asked[0]
assert.equal(first.tools ?? first.functions, undefined, 'an agent is given no tools')
assert.match(first.messages[0].content, /Helps me plan trips/)

await next('A long story that nobody waits for to the end', { hold: 10 })
await write(b, 'Tell me a story')
await said(b, /^A long story/, 'writing')
await t(b, 'agent-stop').click()
await said(a, /^A long story/, 'stopped')
await until('the service is left', asked, (x) => x.open === 0)
await t(b, 'agent-send').waitFor()
step('Stop, from the other browser: what was written stays, and the service is not asked further')

await next('Overloaded', { status: 503 })
await write(a, 'And then?')
await t(a, 'agent-retry').last().waitFor()
await said(a, /^$/, 'failed')
assert.match(await t(a, 'msg-status').last().innerText(), /Example AI had a problem/)
await shots(a, 'failed')
await next('Then they came home.')
await t(a, 'agent-retry').last().click()
for (const p of [a, b]) await said(p, /came home\.$/)
assert.equal((await msgs(a)).length, 6, 'the new try stands where the failed one was')
step('a failure is said in words; Try again puts the answer in its place')

// ---- the list: search, unread, archive
await t(b, 'agent-text').waitFor()
await b.getByRole('button', { name: 'Back to the conversations' }).click()
await next('You are welcome.', { hold: 5 })
await write(a, 'Thanks')
await said(a, /^You are/, 'writing')
await t(b, 'agent-conv').filter({ hasText: 'Writing…' }).waitFor()
await shots(b, 'list-phone')
await a.goto(BASE + '/#/settings/ai')
await t(a, 'agent-row-Ada').waitFor()
await goOn()
await t(b, 'agent-conv').filter({ hasText: 'New' }).filter({ hasText: 'You are welcome.' }).waitFor()
await a.goto(BASE + '/#/chats')
await t(a, 'agent-conv').filter({ hasText: 'New' }).click()
await said(a, /welcome\.$/)
await gone(t(b, 'agent-conv').filter({ hasText: 'New' }))
step('an answer that nobody saw is marked as new, until it is read in one of the browsers')
await tool(a, 'Search')
await a.locator('.ph-list-search input').fill('3 hours')
await t(a, 'agent-conv').filter({ hasText: '3 hours' }).waitFor()
await a.locator('.ph-list-search input').fill('no such words')
await t(a, 'no-found').waitFor()
await a.locator('.ph-list-search input').fill('')
await conv(a, 'Ada').click()
await choose(a, 'agent-archive')
await t(a, 'archive-open').click()
await conv(a, 'Ada').click()
await until('it is on its shelf in the other browser', () => t(b, 'agent-conv').count(), (n) => n === 1)
await choose(a, 'agent-archive')
await conv(b, 'Ada').waitFor()
step('found by words further up in it; archived and taken out again')

// ---- memory
await next('They like trains and Porto.') // the summary
await choose(a, 'agent-compact')
await t(a, 'agent-line-compact').waitFor()
await next('By train, then.')
await write(a, 'How do we get there?')
await said(a, /By train/)
const after = (await asked()).asked.at(-1)!
assert(after.messages.some((m) => m.content.includes('They like trains and Porto.')), 'the summary is given')
assert(!after.messages.some((m) => m.content === 'Where to for a weekend?'), 'what was summed up is not')
assert.match(JSON.stringify(await msgs(a)), /Where to for a weekend/, 'the owner keeps all messages')
await choose(a, 'agent-clear')
await t(a, 'agent-confirm-ok').click()
await t(a, 'agent-line-clear').waitFor()
await conv(b, 'Ada').click()
await t(b, 'agent-line-clear').waitFor()
await shots(a, 'cleared')
await next('Who are you?')
await write(a, 'Do you remember me?')
await said(a, /Who are you/)
const cleared = (await asked()).asked.at(-1)!
assert.equal(cleared.messages.filter((m) => m.role !== 'system').length, 1)
assert(!JSON.stringify(cleared).includes('trains and Porto'))
step('Compact gives the agent a summary instead; Clear gives it nothing of before; the messages stay to be read')

// ---- a group
await t(a, 'new-chat').click()
await t(a, 'new-group').click()
await t(a, 'group-name').locator('input').fill('Holiday')
await t(a, 'group-agent-Ada').click()
await t(a, 'group-agent-Ben').click()
await shots(a, 'group-form')
await t(a, 'group-save').click()
await until('the group is open', () => t(a, 'agent-title').innerText().catch(() => ''), (s) => s === 'Holiday')
await next('About 200 for two.')
await t(a, 'agent-text').fill('How much is it, @B')
await t(a, 'agent-call').click()
assert.equal(await t(a, 'agent-text').inputValue(), 'How much is it, @Ben ')
await t(a, 'agent-send').click()
await said(a, /200 for two/)
let n = (await asked()).asked.length
await until('nobody else is asked', async () => (await t(a, 'agent-send').count()), (x) => x === 1)
assert.equal((await asked()).asked.length, n, 'only the one that was named answers')
assert.equal((await asked()).asked.at(-1)!.model, 'large')
for (let i = 0; i < 6; i++) await next(i % 2 ? 'I say so too. @Ada and you?' : 'I would go. @Ben and you?')
await write(a, 'What do you all think?')
await t(a, 'agent-paused').waitFor()
assert.equal((await asked()).asked.length, n + 6, 'they stop after six messages')
assert.equal((await msgs(a)).length, 2 + 1 + 6)
await t(b, 'agent-text').waitFor()
await b.getByRole('button', { name: 'Back to the conversations' }).click()
await conv(b, 'Holiday').click()
await t(b, 'agent-paused').waitFor()
await shots(a, 'group')
await shots(b, 'group-phone')
await t(a, 'agent-end').click()
await gone(t(b, 'agent-paused'))
step('a group: the named one answers; they talk to each other, and wait for the owner after six messages')

// ---- edit, from the conversation
await conv(a, 'Ada').click()
await choose(a, 'agent-edit')
await t(a, 'agent-no-logins').waitFor()
await t(a, 'agent-name').locator('input').fill('Ada Lovelace')
await t(a, 'agent-save').click()
await t(b, 'agent-where').filter({ hasText: 'Ada Lovelace' }).waitFor()
step('renamed: the group in the other browser says so at once')

// ---- which phone logins reach it: none until they are chosen
assert('ok' in await call(a, 'POST', '/phe/sip/logins', { name: 'n9' }))
await a.goto(BASE + '/#/settings/ai')
await t(a, 'agent-edit-Ben').click()
await t(a, 'agent-login-n9').waitFor()
assert.equal(await t(a, 'agent-address').innerText(), 'agent.ben')
assert.match(await t(a, 'agent-logins').innerText(), /can ask the agent what you wrote in it/)
await t(a, 'agent-login-n9').scrollIntoViewIfNeeded()
await t(a, 'agent-login-n9').click()
await shots(a, 'form-logins')
await t(a, 'agent-save').click()
await t(a, 'agent-row-Ben').filter({ hasText: 'Reachable from n9' }).waitFor()
await a.goto(BASE + '/#/chats')
step('a phone login is chosen for an agent, and the form says what that means')

// ---- a paired phone that can't manage Cloud Companion, then lost
const ben = ((await call(a, 'GET', '/phe/agents')) as { ok: { agents: { id: string; name: string }[] } }).ok.agents.find((x) => x.name === 'Ben')!
await other.goto(BASE + '/#/chats')
await t(other, 'new-chat').click()
await t(other, 'agents-where').waitFor()
for (const x of ['chat-error', 'new-number', 'sms-text']) assert.equal(await t(other, x).count(), 0, 'it may read text messages, not send one: ' + x)
await shots(other, 'new-read-only')
await t(other, 'pick-agent').filter({ hasText: 'Ben' }).click()
await t(other, 'agent-menu').click()
await t(other, 'agent-clear').waitFor()
assert.equal(await t(other, 'agent-edit').count(), 0, 'nothing to change an agent with')
await other.keyboard.press('Escape')
await gone(t(other, 'agent-clear'))
for (const [m, path, body] of [['POST', '/phe/agents', { id: ben.id, name: 'x' }], ['DELETE', '/phe/agents/' + ben.id], ['GET', '/phe/agents/models']] as const) {
  assert.deepEqual(await call(other, m, path, body), { no: "This device can't manage Cloud Companion. You can change that in Settings, Devices." }, `${m} ${path}`)
}
await next('Of course.', { hold: 3 })
await write(other, 'Are you there?')
await said(other, /^Of/, 'writing')
await goOn()
await said(other, /^Of course\.$/)
const chat = await call(a, 'GET', '/phe/agents/chats') as { ok: { chats: { id: number }[] } }
const id = chat.ok.chats[0].id
const all = [['GET', '/phe/agents'], ['POST', '/phe/agents', { name: 'x', model: 'openai/small' }], ['GET', '/phe/agents/models'], ['GET', '/phe/agents/chats'], ['GET', '/phe/agents/chats/' + id],
  ['POST', `/phe/agents/chats/${id}/send`, { text: 'Hello' }], ['DELETE', '/phe/agents/chats/' + id]] as const
step("a phone that can't manage writes to agents, and has nothing to change them with")

// ---- its list changes while an answer is written: the answer ends, and the conversation leaves the phone at once
const dev = await other.evaluate(() => window.__phe.state.dev)
const list = await other.evaluate(() => ({ ...window.__phe.mine.access })) as Record<string, string>
const allow = async (access: Record<string, string>) => assert('ok' in await call(a, 'PUT', `/phe/devices/${dev}/access`, { manage: false, access }))
const without = (kind: string) => Object.fromEntries(Object.entries(list).filter(([k]) => k !== kind))
await b.getByRole('button', { name: 'Back to the conversations' }).click()
await conv(b, 'Ben').click()
await next('One moment, I am counting.', { hold: 10 })
await write(other, 'How much was it in all?')
await said(other, /^One moment,?$/, 'writing')
await allow(without('mail'))
await until('the phone knows', () => other.evaluate(() => window.__phe.mine.access.mail ?? ''), (x) => x === '')
assert.equal((await asked()).open, 1, 'another kind does not end it')
await allow(without('ai'))
await until('the service is let go', async () => (await asked()).open, (x) => x === 0)
await said(b, /^One moment,?$/, 'stopped')
assert.match(await t(b, 'msg-status').last().innerText(), /the device that asked has no access to it now/)
await gone(t(other, 'agent-title'))
assert.equal(await t(other, 'agent-conv').count(), 0, 'no agent stands among its chats')
assert.deepEqual(await call(other, 'GET', '/phe/agents/chats/' + id), { no: "This device can't use AI models. You can change that in Settings, Devices." })
await shots(other, 'without-ai')
await b.getByRole('button', { name: 'Back to the conversations' }).click()
await conv(b, 'Holiday').click()
await allow(without('sms'))
await conv(other, 'Ben').waitFor()
assert.equal(await t(other, 'chat-error').count(), 0, 'without text messages the agents are there alone')
await allow(list)
await conv(other, 'Ben').click()
await t(other, 'agent-title').waitFor()
step('AI models off in the middle of an answer: it ends there, the phone has no agents, and has them again when it is on')

// the phone is lost: what it could still sign with its key is refused, and so is what nobody signed
const lost = await other.evaluate(() => new Promise<{ dev: string; key: number[] }>((ok) => {
  indexedDB.open('phecloud', 1).onsuccess = (e) => {
    const q = (e.target as IDBOpenDBRequest).result.transaction('kv').objectStore('kv').get('creds')
    q.onsuccess = () => ok({ dev: q.result.dev, key: [...q.result.key] })
  }
}))
async function signed(m: string, path: string, body: string) {
  const head = `v2.${lost.dev}.${Math.floor(Date.now() / 1000)}.${randomBytes(12).toString('hex')}.${createHash('sha256').update(body).digest('hex')}`
  const sig = createHmac('sha256', Buffer.from(lost.key)).update(`${head}.${m} ${path}`).digest('hex')
  return (await fetch(BASE + path, { method: m, headers: { 'X-Phe-Auth': `${head}.${sig}` }, body: m === 'GET' ? undefined : body })).status
}
assert.equal(await signed('GET', '/phe/agents', ''), 200, 'its key is good until then')
const before = (await msgs(b)).length
await a.evaluate((dev) => (window.__phe.api as unknown as { revoke: (id: string) => void }).revoke(dev), lost.dev)
await until('the phone is told', () => other.evaluate(() => window.__phe.state.status), (s) => s !== 'online')
for (const [m, path, body] of all) {
  const text = m === 'GET' ? '' : JSON.stringify(body ?? {})
  assert.equal(await signed(m, path, text), 403, `${m} ${path} of a revoked device is refused`)
  assert.equal((await fetch(BASE + path, { method: m, body: text || undefined })).status, 403, `${m} ${path} without a signature is refused`)
}
assert.equal((await msgs(b)).length, before)
step('refused: a revoked phone, and requests that nobody signed')

// ---- the desktop's window
await a.setViewportSize({ width: 1440, height: 900 })
await openApp(a, 'Desktop')
await a.waitForSelector('[data-test=desktop]') // the section that was open is its first window
await conv(a, 'Holiday').click()
await t(a, 'agent-title').waitFor()
await shots(a, 'window')
step('in a window of the desktop')

await b.setViewportSize({ width: 768, height: 1024 })
await shots(b, 'group-tablet')
await b.setViewportSize({ width: 390, height: 780 })

// ---- delete
await b.goto(BASE + '/#/settings/ai')
await t(b, 'agent-row-Ada Lovelace').waitFor()
await shots(b, 'settings-phone')
await t(b, 'agent-delete-Ada Lovelace').click()
await t(b, 'agent-confirm-ok').click()
await gone(t(b, 'agent-row-Ada Lovelace'))
await until('its conversation is gone everywhere', () => a.locator('[data-test=agent-conv] .ph-row2__title').allInnerTexts(), (l) => l.join() === 'Ben,Holiday')
await choose(a, 'agent-delete')
await t(a, 'agent-confirm-ok').click()
await until('the group too', () => t(a, 'agent-conv').count(), (x) => x === 1)
assert.deepEqual((await call(a, 'GET', '/phe/agents/chats?q=Porto') as { ok: { found: unknown } }).ok.found, {}, 'nothing of them is found any more')
step('deleted: the agent with its conversation, then the group')

assert.deepEqual(errors, [])
await browser.close()
console.log('agents: all passed')
