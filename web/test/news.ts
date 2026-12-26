// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Stories with their pictures and the summary an agent writes, through the real UI. The news site and the AI service are fakes
// (internal/fakes/news, talk); what each was asked is looked at. The site's address is not a private one (compose.news.yml), so the server's
// real rules for pictures hold. There are two browsers: a device that manages Cloud Companion, and a phone with the list of a new device.
//   BASE=http://localhost:8080 CODES=<manages>,<new> AI=http://talk:3100 NEWS=http://news OUT=/out node --experimental-strip-types news.ts
import { chromium, type Locator, type Page } from 'playwright'
import assert from 'node:assert/strict'
import { tool } from './chrome.ts'

const BASE = process.env.BASE || 'http://localhost:8080'
const OUT = process.env.OUT || '.'
const AI = process.env.AI || 'http://talk:3100'
const NEWS = process.env.NEWS || 'http://news'
const [MANAGES, NEW] = (process.env.CODES || '').split(',')
assert(MANAGES && NEW, 'CODES=<manages>,<new> is required')
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)

const suite = async (path: string, body: unknown) => { const r = await fetch(AI + '/suite/' + path, { method: 'POST', body: JSON.stringify(body) }); assert(r.ok, path) }
interface Asked { messages: { role: string; content: string }[]; tools?: unknown }
const askedAI = async () => ((await (await fetch(AI + '/suite/asked')).json()) as { asked: Asked[] }).asked
const askedNews = async () => (await (await fetch(NEWS + '/suite/asked')).json()) as { path: string; headers: Record<string, string[]> }[]

/** Waits until something holds; what it was at the end is in the message. No code in the page: its policy forbids that. */
async function until<T>(what: string, get: () => Promise<T>, ok: (v: T) => boolean): Promise<T> {
  let v: T | undefined
  for (const end = Date.now() + 15000; Date.now() < end; await new Promise((r) => setTimeout(r, 50))) if (ok(v = await get())) return v
  throw new Error(`${what}: ${JSON.stringify(v)}`)
}
for (const u of [AI + '/suite/asked', NEWS + '/suite/asked', BASE]) await until(u, () => fetch(u).then((r) => r.ok, () => false), (x) => x)

const browser = await chromium.launch()
const errors: string[] = [], outside: string[] = []
async function pairIn(code: string, name: string, viewport: { width: number; height: number }) {
  const page = await (await browser.newContext({ viewport, serviceWorkers: 'block', colorScheme: 'light', timezoneId: 'Europe/Athens', locale: 'en-GB' })).newPage()
  page.setDefaultTimeout(15000)
  await page.addInitScript(() => localStorage.setItem('phecloud-theme', 'system')) // light and dark as the browser says
  page.on('pageerror', (e) => errors.push(`${name}: ${e.message}`))
  page.on('console', (m) => { if (m.type() === 'error' && /Content Security Policy/i.test(m.text())) errors.push(`${name}: ${m.text()}`) })
  page.on('request', (r) => { if (!/^(blob|data):/.test(r.url()) && !r.url().startsWith(BASE)) outside.push(r.url()) })
  await page.goto(BASE)
  await page.fill('[data-test=code]', code)
  await page.fill('[data-test=name]', name)
  await page.click('[data-test=pair]')
  await until(name + ' is online', () => page.evaluate(() => window.__phe?.state.status), (s) => s === 'online')
  return page
}
type Answer = { ok?: any; no?: string }
const call = (p: Page, m: string, path: string, body?: unknown): Promise<Answer> => p.evaluate(([m, path, body]) => window.__phe.apiCall(m as string, path as string, body as Record<string, unknown>).then((r: unknown) => ({ ok: r }), (e: Error) => ({ no: e.message })), [m, path, body])
const t = (p: Page, id: string) => p.locator(`[data-test="${id}"]`)
const back = (p: Page) => p.click('button[aria-label=Back]:visible')
const gone = (l: Locator) => l.waitFor({ state: 'detached' })
async function shots(p: Page, name: string) {
  for (const scheme of ['light', 'dark'] as const) {
    await p.emulateMedia({ colorScheme: scheme })
    await p.waitForTimeout(400) // a dialog has come to rest
    await p.screenshot({ path: `${OUT}/news-${scheme}-${name}.png` })
  }
  await p.emulateMedia({ colorScheme: 'light' })
}

const a = await pairIn(MANAGES, 'Desktop', { width: 1100, height: 850 })
const b = await pairIn(NEW, 'Phone', { width: 390, height: 780 })
for (const f of ['city', 'world']) assert('ok' in await call(a, 'POST', '/phe/feeds/add', { url: `${NEWS}/${f}.xml` }), f)

// ---- pictures
await a.goto(BASE + '/#/feeds')
await a.click('.x-fl__row[data-feed=all]')
await a.locator('.x-fp__row').first().waitFor()
assert.deepEqual(await askedNews(), [], 'no picture is fetched before a story is opened')
await a.click('.x-fp__row:has-text("The tram to the harbour")')
const img = a.locator('.x-fr__body img')
await img.waitFor()
assert.deepEqual(await img.evaluateAll((l) => (l as HTMLImageElement[]).map((i) => [i.alt, i.src.slice(0, 5), i.naturalWidth, i.parentElement!.previousElementSibling?.tagName])),
  [['A tram at the harbour', 'blob:', 640, 'P']])
// only the one that is there, and the one that is gone; not the one that counts readers
const got = await until('the pictures were fetched', askedNews, (l) => l.length === 2)
assert.deepEqual(got.map((r) => r.path).sort(), ['/pics/gone.png', '/pics/tram.png'])
for (const r of got) for (const h of ['Cookie', 'Referer', 'Origin', 'Accept-Language']) assert.equal(r.headers[h], undefined, h)
await shots(a, 'story')
step('a story shows its picture where it belongs; the site hears from the server alone')

await back(a)
await a.click('.x-fp__row:has-text("The library")')
await img.waitFor()
assert.equal(await a.locator('.x-fr__body').evaluate((e) => !!e.firstElementChild!.querySelector('img')), true, 'the story\'s own picture is above its text')
await b.goto(BASE + '/#/feeds')
await b.click('.x-fl__row[data-feed=all]')
await b.click('.x-fp__row:has-text("The tram to the harbour")')
await b.locator('.x-fr__body img').waitFor()
assert(await b.locator('.x-fr__body img').evaluate((e) => e.getBoundingClientRect().right <= innerWidth), 'the picture is wider than the phone')
await shots(b, 'small-story')
assert.equal((await askedNews()).filter((r) => r.path === '/pics/tram.png').length, 1, 'a second device has what the first one fetched')
step('a picture of its own is above the text, and the second device costs the site nothing')

// ---- the summary: nothing before an agent is chosen
await back(a)
assert.equal(await t(a, 'feed-summary').count(), 0)
await back(a)
await tool(a, 'Daily summary')
await t(a, 'feed-summary-no-agents').waitFor()
await a.click('[data-test=feed-summary-form] button:has-text("Cancel")')
await gone(t(a, 'feed-summary-form'))
assert('ok' in await call(a, 'POST', '/phe/ai/connections', { id: '', kind: 'openai', name: 'Example AI', url: AI + '/v1', key: 'sk-fake-talk-key', enabled: true }))
const ada = (await call(a, 'POST', '/phe/agents', { name: 'Ada', model: (await call(a, 'GET', '/phe/agents/models')).ok.models[0].id })).ok
await tool(a, 'Daily summary')
await t(a, 'feed-summary-agent').click()
await a.getByRole('option', { name: 'Ada' }).click()
assert.match(await t(a, 'feed-summary-runs').innerText(), /Where it runs: talk\.\s+The titles, sources and beginnings of the stories go there\./)
await t(a, 'feed-summary-hour').click()
await a.getByRole('option', { name: 'Every day at 07:00' }).click()
assert.equal(await t(a, 'feed-summary-zone').innerText(), 'Time zone: Europe/Athens')
await shots(a, 'form')
await t(a, 'feed-summary-save').click()
await gone(t(a, 'feed-summary-form'))
const set = (await call(a, 'GET', '/phe/feeds/summary')).ok
assert.deepEqual([set.agent, set.hour, set.zone, set.busy, set.summary], [ada.id, 7, 'Europe/Athens', false, null])
assert.equal((await askedAI()).length, 0, 'nothing is sent before it is time, or asked for')
step('the owner chooses the agent and the hour')

await a.click('.x-fl__row[data-feed=all]')
await t(a, 'feed-summary').waitFor()
await shots(a, 'before')
await back(b)
await t(b, 'feed-summary').waitFor()
await suite('next', { text: '- The tram to the harbour is open, for two euros a ride. [1]\n- Northern lights may be seen far south tonight, best after ten. [2]\n- The library is open on Sundays from next month, and streets close for the marathon. [3, 5]\n- Read more at http://evil.test/now [1]', hold: 30 })
await t(a, 'feed-summary-do').click()
await t(a, 'feed-summary-busy').waitFor()
await t(b, 'feed-summary-busy').waitFor()
assert.equal((await t(a, 'feed-summary-busy').innerText()).trim(), 'Ada is reading the news…')
await until('the button says Stop', () => t(a, 'feed-summary-do').innerText(), (s) => s === 'Stop')
await shots(a, 'busy')
await suite('go', {})
for (const p of [a, b]) await until('three points', () => t(p, 'feed-summary-point').count(), (n) => n === 3)
assert.match(await t(a, 'feed-summary-by').innerText(), /^Ada · /)
const [q] = await askedAI()
assert.equal(q!.tools, undefined, 'no tools')
const asked = q!.messages.at(-1)!.content
assert.match(asked, /^Below are 5 news stories\./)
assert(!/http|<|pics/.test(asked), 'only titles, sources and texts are sent: ' + asked)
await shots(a, 'summary')
await shots(b, 'small-summary')
step('both devices see it being made and then the points; the agent was sent the texts of the stories and no more')

await t(a, 'feed-summary-story').first().click()
await a.locator('.x-fr__title').waitFor()
const first = await a.locator('.x-fr__title').innerText()
assert(asked.includes('STORY 1\nSource: ' + (await a.locator('.x-fr__meta span').first().innerText()) + '\nHeadline: ' + first), first)
await back(a)

// ---- one that is stopped, one that fails
await suite('next', { text: 'The beginning of an answer that nobody waits for', hold: 5 })
await until('it can be asked again', () => t(a, 'feed-summary-do').innerText(), (s) => s === 'Summarise again')
await t(a, 'feed-summary-do').click()
await until('the button says Stop', () => t(a, 'feed-summary-do').innerText(), (s) => s === 'Stop')
await until('the agent was asked', askedAI, (l) => l.length === 2)
await t(a, 'feed-summary-do').click()
await until('it was stopped', () => t(a, 'feed-summary-error').allInnerTexts(), (l) => /The summary was stopped\./.test(l.join()))
assert.equal(await t(a, 'feed-summary-point').count(), 3, 'the last one stays')
await suite('next', { text: 'Overloaded', status: 503 })
await until('it can be tried again', () => t(a, 'feed-summary-do').innerText(), (s) => s === 'Try again')
await t(a, 'feed-summary-do').click()
await until('it failed, in words', () => t(a, 'feed-summary-error').allInnerTexts(), (l) => l.length === 1 && !/stopped/.test(l[0]!) && /Example AI/.test(l[0]!))
await shots(a, 'failed')
step('it can be stopped, and says why there is none; the last one stays')

// ---- a device that may only read, and one without the feeds
const phone = (await b.evaluate(() => window.__phe.state.dev)) as string
const chats = async (p: Page) => (await call(p, 'GET', '/phe/agents/chats')).ok?.chats.length
assert.equal(await chats(b), 1, 'the conversation is on the phone too')
const change = async (access: object) => { const r = await call(a, 'PUT', '/phe/devices/' + phone + '/access', { manage: false, access }); assert('ok' in r, JSON.stringify(r)) }
const list = await b.evaluate(() => window.__phe.mine.access) as Record<string, string>
await change({ ...list, feeds: 'read' })
await until('no button on a device that only reads', () => t(b, 'feed-summary-do').count(), (n) => n === 0)
assert.equal(await t(b, 'feed-summary-point').count(), 3)
const { feeds: _, ...without } = list
await change(without)
await until('the conversation is gone with the feeds', () => chats(b), (n) => n === 0)
assert('no' in await call(b, 'GET', '/phe/feeds/summary'))
step('a device that reads has no button; one without the feeds has neither the summary nor the conversation')

// ---- the agent goes, and the summary with it
assert('ok' in await call(a, 'DELETE', '/phe/agents/' + ada.id))
await gone(t(a, 'feed-summary'))
assert.equal((await call(a, 'GET', '/phe/feeds/summary')).ok.agent, '')
step('a deleted agent ends it')

assert.deepEqual(outside, [], 'a browser asked somebody else than the server')
assert.deepEqual(errors, [])
await browser.close()
step('ok')
