// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// The AI workspace on the desktop, through the real UI: filled by dragging, asked, and what an agent prepared saved by the person. The AI
// service is a fake whose answers and tool calls this suite writes (internal/fakes/talk), and what it was asked is looked at. There are two
// browsers: a device that manages Cloud Companion, and one with the list of a new device, which changes on the way.
//   BASE=http://localhost:8080 CODES=<manages>,<new> AI=http://talk:3100 IRC=irc OUT=/out node --experimental-strip-types workspace.ts
import { chromium, firefox, type Locator, type Page } from 'playwright'
import assert from 'node:assert/strict'
import { createServer } from 'node:http'
import { connect } from 'node:tls'
import { openApp, view } from './chrome.ts'

const BASE = process.env.BASE || 'http://localhost:8080'
const OUT = process.env.OUT || '.'
const AI = process.env.AI || 'http://talk:3100'
const IRC = process.env.IRC || 'irc'
const [MANAGES, NEW] = (process.env.CODES || '').split(',')
assert(MANAGES && NEW, 'CODES=<manages>,<new> is required')
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)

// ---- the fake service's other side
const suite = async (path: string, body: unknown) => { const r = await fetch(AI + '/suite/' + path, { method: 'POST', body: JSON.stringify(body) }); assert(r.ok, path) }
const next = (text: string, o: { status?: number; hold?: number } = {}) => suite('next', { text, ...o })
const calls = (...l: [string, object][]) => suite('next', { calls: l.map(([name, args]) => ({ name, args })) })
interface Asked { model: string; messages: { role: string; content: string }[]; tools?: { function: { name: string } }[] }
const asked = async () => ((await (await fetch(AI + '/suite/asked')).json()) as { asked: Asked[] }).asked
const toolsOf = (q: Asked) => (q.tools ?? []).map((t) => t.function.name)

/** Waits until something holds; what it was at the end is in the message. No code in the page: its policy forbids that. */
async function until<T>(what: string, get: () => Promise<T>, ok: (v: T) => boolean): Promise<T> {
  let v: T | undefined
  for (const end = Date.now() + 15000; Date.now() < end; await new Promise((r) => setTimeout(r, 50))) if (ok(v = await get())) return v
  throw new Error(`${what}: ${JSON.stringify(v)}`)
}
await until('the AI service', () => fetch(AI + '/suite/asked').then((r) => r.ok, () => false), (x) => x)
await until('the server', () => fetch(BASE).then((r) => r.ok, () => false), (x) => x)

const browser = await (process.env.BROWSER === 'firefox' ? firefox : chromium).launch()
const errors: string[] = []
async function pairIn(code: string, name: string) {
  const page = await (await browser.newContext({ viewport: { width: 1600, height: 1000 }, serviceWorkers: 'block', colorScheme: 'light', timezoneId: 'Europe/Athens', locale: 'en-GB' })).newPage()
  page.setDefaultTimeout(15000)
  await page.addInitScript(() => localStorage.setItem('phecloud-theme', 'system'))
  page.on('pageerror', (e) => { if (!/sandboxed/.test(e.message)) errors.push(`${name}: ${e.message}`) }) // this suite's own scripts, in the frame of a formatted mail
  page.on('console', (m) => { if (m.type() === 'error' && /Content Security Policy/i.test(m.text())) errors.push(`${name}: ${m.text()}`) })
  await page.goto(BASE)
  await page.fill('[data-test=code]', code)
  await page.fill('[data-test=name]', name)
  await page.click('[data-test=pair]')
  await until(name + ' is online', () => page.evaluate(() => window.__phe?.state.status), (s) => s === 'online')
  return page
}
type Answer = { ok?: any; no?: string }
const call = (p: Page, m: string, path: string, body?: unknown): Promise<Answer> => p.evaluate(([m, path, body]) => window.__phe.apiCall(m as string, path as string, body as Record<string, unknown>).then((r: unknown) => ({ ok: r }), (e: Error) => ({ no: e.message })), [m, path, body])
const hub = (p: Page, msg: object): Promise<any> => p.evaluate((m) => window.__phe.hubCall(m as never), msg)
const t = (p: Page, id: string) => p.locator(`[data-test="${id}"]`)
const gone = (l: Locator) => l.waitFor({ state: 'detached' })
const shot = async (p: Page, name: string) => { await p.waitForTimeout(400); await p.screenshot({ path: `${OUT}/workspace-${name}.png` }) } // the cards have come to rest

// ---- the desktop's parts
const card = (p: Page, id: string) => p.locator(`.x-ws [data-space="${id}"]`)
const chips = (p: Page) => p.locator('.x-ai__chip .x-ai__t').allTextContents()
const has = (p: Page, l: string[]) => until('in the workspace: ' + l, () => chips(p), (c) => c.join('|') === l.join('|'))
const overview = async (p: Page) => { if (!await p.locator('.x-shell-ov').count()) await p.locator('.x-shell-dock__overview').click(); await p.locator('.x-ws').waitFor() }
const row = (p: Page, kind: 'cal' | 'mail' | 'feed' | 'chat', text: string) => p.locator('.x-shell-ov').locator(`[data-test=events-${kind}]`, { hasText: text }).first()
const app = (p: Page, title: string) => p.locator('.x-shell-ov .hd-app-icon', { hasText: title }).first()
const winCard = (p: Page, title: string) => p.getByRole('option', { name: title, exact: true }).and(p.locator('.x-shell-card'))
async function centre(l: Locator) { await l.scrollIntoViewIfNeeded(); const b = (await l.boundingBox())!; return { x: b.x + Math.min(b.width / 2, 120), y: b.y + b.height / 2 } }
/** drags something onto a workspace's card like a hand: down, over, there */
async function dragTo(p: Page, from: Locator, space: string, drop = true) {
  const a = await centre(from), b = await centre(card(p, space))
  await p.mouse.move(a.x, a.y); await p.mouse.down()
  await p.mouse.move(a.x + 12, a.y + 8, { steps: 3 }); await p.mouse.move(b.x, b.y, { steps: 8 })
  if (drop) await p.mouse.up()
}
const ask = async (p: Page, text: string) => { await p.locator('.x-ai__ask input').fill(text); await p.locator('.x-ai__ask button').click() }
const answer = (p: Page, words: RegExp, state = 'done') => until('the answer says ' + words, () => t(p, 'ai-answer').evaluateAll((l) => l.map((e) => [(e as HTMLElement).dataset.state, e.querySelector('.x-ai__say')?.textContent ?? ''])), (l) => { const m = l.at(-1); return !!m && m[0] === state && words.test(m[1]!) })

const a = await pairIn(MANAGES, 'Desk')
const b = await pairIn(NEW, 'Laptop')

// ---- what there is to put in
const feed = createServer((_, res) => { res.setHeader('Content-Type', 'application/rss+xml'); res.end('<rss version="2.0"><channel><title>City paper</title><item><title>Tram line opens</title><link>https://paper.example/tram</link><guid>tram</guid><pubDate>Fri, 01 Jan 2027 10:00:00 GMT</pubDate><description>&lt;p&gt;Every ten minutes to the harbour.&lt;/p&gt;</description></item></channel></rss>') }).listen(8099)
assert('ok' in await call(a, 'POST', '/phe/feeds', { feeds: [{ url: 'http://localhost:8099/city.xml', title: 'City paper' }] }))
const day = new Intl.DateTimeFormat('en-CA', { timeZone: 'Europe/Athens' }).format(new Date())
const offset = Number(new Intl.DateTimeFormat('en-US', { timeZone: 'Europe/Athens', timeZoneName: 'shortOffset' }).formatToParts(new Date()).find((x) => x.type === 'timeZoneName')!.value.replace('GMT', '')) || 0
const at = (h: number) => new Date(Date.parse(`${day}T00:00:00Z`) + (h - offset) * 3600000).toISOString().replace('.000', '')
await hub(a, { op: 'events.save', event: { title: 'Dentist', start: at(9), end: at(10), location: 'Harbour street 4' } })
await a.goto(BASE + '/#/files')
await a.setInputFiles('[data-test=files-input]', [{ name: 'plan.txt', mimeType: 'text/plain', buffer: Buffer.from('Porto by train, two nights') }, { name: 'sun.png', mimeType: 'image/png', buffer: Buffer.from('iVBORw0KGgo=', 'base64') }])
await t(a, 'file-plan.txt').waitFor(); await t(a, 'file-sun.png').waitFor()
assert('ok' in await call(a, 'POST', '/phe/ai/connections', { id: '', kind: 'openai', name: 'Example AI', url: AI + '/v1', key: 'sk-fake-talk-key', enabled: true }))

// ---- off at first, and offered nowhere without an agent
await openApp(a, 'Desktop')
await t(a, 'desktop').waitFor()
await overview(a)
const names = async (p: Page) => (await p.locator('.x-ws__name').allTextContents()).map((n) => n.trim()).filter(Boolean)
assert.deepEqual(await names(a), ['Desktop 1'])
assert.match((await call(a, 'PUT', '/phe/agents/workspace', { on: true })).no!, /Add an agent/)
const ids: string[] = []
for (const name of ['Ada', 'Ben']) ids.push((await call(a, 'POST', '/phe/agents', { name, model: 'local/small'.replace('local', (await call(a, 'GET', '/phe/agents/models')).ok.models[0].id.split('/')[0]), purpose: 'Helps me plan.' })).ok.id)
assert.match((await call(b, 'PUT', '/phe/agents/workspace', { on: true })).no!, /can't manage/)
await a.goto(BASE + '/#/desktop?open=settings/ai'); await a.reload()
await t(a, 'ai-workspace-on').waitFor()
await overview(a)
assert.deepEqual(await names(a), ['Desktop 1'], 'off at first, also with agents')
await a.keyboard.press('Escape')
await t(a, 'ai-workspace-on').click()
await overview(a)
await card(a, 'ai').waitFor()
assert.match(await card(a, 'ai').innerText(), /Drag agents, windows and events here/)
await shot(a, 'row')
step('the ordinary workspaces are there; the AI workspace comes when a device that manages turns it on, and only once there is an agent')

// ---- filled by dragging
await dragTo(a, winCard(a, 'Settings'), 'ai', false)
assert.match(await a.locator('.x-shell-hint').innerText(), /^Settings can't be in the AI workspace\.$/)
await a.mouse.up()
await a.keyboard.press('Escape'); await a.locator('.x-win[data-win=settings] [aria-label=Close]').click()
await overview(a)
await dragTo(a, app(a, 'Chats'), 'ai')
await t(a, 'ai-question').waitFor()
assert.match(await t(a, 'ai-question').innerText(), /Add Chats\s+Which agents should work here\?/)
await a.locator('.x-aiq__a', { hasText: 'Ada' }).click()
await a.locator('.x-aiq__a', { hasText: 'Ben' }).click()
assert.equal(await t(a, 'ai-add').innerText(), 'Add 2 agents')
await a.locator('.x-aiq__a', { hasText: 'Ben' }).click()
assert.equal(await t(a, 'ai-add').innerText(), 'Add 1 agent')
await shot(a, 'chats')
await t(a, 'ai-add').click()
await gone(t(a, 'ai-question'))
await card(a, 'ai').locator('.hd-avatar').waitFor()
await dragTo(a, app(a, 'Calendar'), 'ai')
await t(a, 'ai-question').waitFor()
assert.match(await t(a, 'ai-question').innerText(), /Add Calendar\s+Agents can read: Your events/)
await shot(a, 'calendar')
await t(a, 'ai-add').click()
await gone(t(a, 'ai-question'))
step('Chats asks which agents, Calendar whether its feature; Settings is refused in words')

const lunch = row(a, 'mail', 'Lunch on Friday'), tram = row(a, 'feed', 'Tram line opens'), dentist = row(a, 'cal', 'Dentist')
for (const l of [dentist, lunch, tram]) { await l.scrollIntoViewIfNeeded(); await l.click({ modifiers: ['Control'] }) }
assert.equal(await a.locator('.x-shell-ov .is-picked').count(), 3)
await dragTo(a, tram, 'ai', false)
assert.equal(await a.locator('.x-aidrag .hd-count').innerText(), '3')
await shot(a, 'drag')
await a.mouse.up()
await card(a, 'ai').click()
await has(a, ['Ada', 'Calendar', 'Tram line opens', 'Dentist', 'Lunch on Friday?'])
step('Ctrl + click picks an event, a mail and a post, and one drag takes them all')
await shot(a, 'page')

// ---- windows: their words go with the question, read from the page as it stands
await dragTo(a, app(a, 'Files'), 'ai')
await dragTo(a, app(a, 'Browser'), 'ai')
await dragTo(a, app(a, 'Contacts'), '1')
await until('the windows are there', async () => [await winCard(a, 'Files').count(), await winCard(a, 'Browser').count(), await winCard(a, 'Contacts').count()], (n) => n.join() === '1,1,0')
await a.locator('.x-win[data-win=files] [data-test="file-plan.txt"]').waitFor()
assert.match(await a.locator('.x-ai__note').innerText(), /^Ada can read the windows above and what is listed here, nothing else\. Ada runs at talk\. Browser shows a picture, which can't be read\.$/)
await calls(['list_events', { from: day, to: day }], ['read_item', { item: 3 }], ['read_window', { window: 'files' }], ['read_window', { window: 'browse' }])
await calls(['prepare_event', { title: 'Lunch with Ada', start: `${day}T12:30`, end: `${day}T13:30`, place: 'Harbour' }], ['save_event', { title: 'Lunch with Ada' }])
await next('You are free from **10:00**. Lunch until 13:30 fits.', { hold: 12 })
const before = (await asked()).length
await ask(a, 'Can I have lunch today?')
await answer(a, /You are free/, 'writing')
await shot(a, 'writing')
await suite('go', {})
await answer(a, /You are free from 10:00\. Lunch until 13:30 fits\./)
assert.equal(await a.locator('.x-ai__ask input').inputValue(), '')
const q = (await asked()).slice(before)
assert.equal(q.length, 3)
assert.deepEqual(toolsOf(q[0]!).sort(), ['free_time', 'list_events', 'prepare_event', 'read_event', 'read_item', 'read_window'])
const got = q[1]!.messages.filter((m) => m.role === 'tool').map((m) => m.content)
assert.match(got[0]!, /Dentist/); assert.match(got[1]!, /Lunch on Friday\?/); assert.match(got[2]!, /plan\.txt/); assert.match(got[3]!, /picture/i)
assert(!got[2]!.includes('more_vert') && !got[2]!.includes('sym_o'), 'an icon is no word')
assert.match(q[2]!.messages.filter((m) => m.role === 'tool').at(-1)!.content, /no .*tool|not .*tool|unknown/i)
await shot(a, 'answer')
step('an agent reads the calendar, a mail and a window by itself; what shows a picture says so; there is no tool that saves')

const events = async () => ((await hub(a, { op: 'events.list', from: day, to: new Date(Date.parse(day) + 86400000).toISOString().slice(0, 10) })).events as { title: string; start: string }[]).map((e) => `${e.title} ${e.start}`)
assert.deepEqual(await events(), [`Dentist ${at(9)}`], 'nothing was saved by the agent')
await t(a, 'ai-button').click()
await t(a, 'event-form').waitFor()
const field = (id: string) => t(a, id).evaluate((e) => (e.matches('input, textarea') ? (e as HTMLInputElement) : e.querySelector<HTMLInputElement>('input, textarea')!).value)
assert.deepEqual([await field('event-title'), await field('event-start-time'), await field('event-end-time'), await field('event-location')], ['Lunch with Ada', '12:30', '13:30', 'Harbour'])
await shot(a, 'form')
assert.deepEqual(await events(), [`Dentist ${at(9)}`], 'nor by opening the form')
await t(a, 'event-cancel').click(); await gone(t(a, 'event-form'))
assert.deepEqual(await events(), [`Dentist ${at(9)}`])
await overview(a)
assert.equal(await a.locator('.x-ws .is-current').getAttribute('data-space'), '1', 'the calendar opened beside the AI workspace, not in it')
await card(a, 'ai').click()
await t(a, 'ai-button').click()
await t(a, 'event-title').locator('visible=true').first().waitFor()
await t(a, 'event-save').click(); await gone(t(a, 'event-form'))
assert.deepEqual((await events()).sort(), [`Dentist ${at(9)}`, `Lunch with Ada ${at(12.5)}`])
step('what it prepared is a button: the form opens filled in, and only Save saves')

// ---- in Chats, also on the other device, in the classic layout
await overview(a); await card(a, 'ai').click()
await t(a, 'ai-open-chats').click()
await until('Chats shows it', () => t(a, 'agent-title').innerText().catch(() => ''), (x) => x === 'AI workspace')
assert.equal(await t(a, 'agent-button').innerText().then((x) => x.replace(/^\w+\n/, '')), await a.locator('[data-test=agent-button] .block').innerText())
await b.goto(BASE + '/#/chats')
await t(b, 'agent-conv').filter({ hasText: 'AI workspace' }).click()
await t(b, 'agent-button').waitFor()
await t(b, 'agent-menu').click()
await t(b, 'agent-compact').waitFor()
assert.equal(await t(b, 'agent-edit').count(), 0)
await b.keyboard.press('Escape')
await next('Good. See you there.')
await t(b, 'agent-text').fill('Thank you'); await t(b, 'agent-send').click()
await t(b, 'msg').filter({ hasText: 'See you there' }).waitFor()
await t(a, 'msg').filter({ hasText: 'See you there' }).waitFor()
const bare = (await asked()).at(-1)!
assert(!toolsOf(bare).includes('read_window'), 'a question from Chats brings no windows')
await t(b, 'agent-button').click()
await t(b, 'event-form').waitFor()
await shot(b, 'classic-form')
await t(b, 'event-cancel').click()
step('the same conversation is in Chats, on the other device too, and the button works there too')

// ---- the other device fills it as well: a file, a chat of a network, dropped text; what can't go in says why
await openApp(b, 'Desktop'); await overview(b); await card(b, 'ai').click()
await has(b, ['Ada', 'Calendar', 'Tram line opens', 'Dentist', 'Lunch on Friday?'])
assert.equal(await b.locator('.x-shell-ov .hd-app-icon', { hasText: 'Android' }).count(), 0)
await b.keyboard.press('Escape')
await b.locator('.x-shell-dock button[aria-label^="Files"]').first().click()
const inFile = async (name: string) => { await t(b, 'file-more-' + name).click(); await t(b, 'file-ai-' + name).click() }
await inFile('sun.png')
await b.locator('.ph-note.is-error', { hasText: 'only files of plain text can be put in' }).waitFor()
await inFile('plan.txt')
await b.locator('.hd-toast', { hasText: 'plan.txt is in the AI workspace' }).waitFor()
const line = connect({ host: IRC, port: 6697, rejectUnauthorized: false })
line.setEncoding('utf8'); let heard = ''; line.on('data', (d) => { heard += d; if (/^PING (.*)/m.test(d as unknown as string)) line.write('PONG x\r\n') })
line.write('NICK mara\r\nUSER mara 0 * :Mara\r\n')
await until('on the network', async () => heard, (x) => / 001 /.test(x))
assert.deepEqual(Object.keys(await call(a, 'POST', '/phe/connections', { kind: 'irc', provider: 'generic', name: 'Harbour IRC', config: JSON.stringify({ server: IRC, nick: 'cc', channels: ['#team'], insecure: true }), secret: '' })), ['ok'])
step('a file goes in from its menu, one without text does not')
await until('a chat came', async () => { line.write('PRIVMSG cc :Meet me at the pier\r\n'); await new Promise((r) => setTimeout(r, 300)); return (await call(b, 'GET', '/phe/agents/workspace/chats')).ok?.chats?.length ?? 0 }, (n) => n === 1)
await overview(b)
await dragTo(b, app(b, 'Chats'), 'ai')
await b.locator('.x-aiq__a', { hasText: 'mara' }).click()
await b.locator('.x-aiq__a', { hasText: 'Ben' }).click()
await shot(b, 'network-chats')
assert.equal(await t(b, 'ai-add').innerText(), 'Add 1 agent and 1 conversation')
await t(b, 'ai-add').click()
const text = await b.evaluateHandle(() => { const d = new DataTransfer(); d.setData('text/plain', 'Bring the red folder'); return d })
for (const e of ['dragenter', 'dragover', 'drop']) await card(b, 'ai').dispatchEvent(e, { dataTransfer: text })
await overview(b); if (await card(b, 'ai').getAttribute('class').then((c) => !c!.includes('is-current'))) await card(b, 'ai').click()
const all = ['Ada', 'Ben', 'Calendar', 'Tram line opens', 'Dentist', 'Lunch on Friday?', 'plan.txt', 'mara', 'Bring the red folder']
for (const p of [a, b]) { await overview(p); if (!await p.locator('.x-ai').count()) await card(p, 'ai').click(); await has(p, all) }
await shot(b, 'full')
step('a conversation of a network, and text from another program, go in; both devices see the same')

// ---- taken out: not to be read from the next call on, also in the middle of an answer
await calls(['read_item', { item: 4 }])
await next('Working on it, one moment please', { hold: 10 })
await ask(a, '@Ada What is in the plan?')
await answer(a, /Working on/, 'writing')
await a.locator('[aria-label="Take plan.txt out"]').click()
await has(b, all.filter((x) => x !== 'plan.txt'))
await suite('go', {})
await answer(a, /one moment please/)
await calls(['read_item', { item: 4 }])
await next('I can no longer read it.')
await ask(a, '@Ada And now?')
await answer(a, /no longer read/)
const reads = (await asked()).slice(-1)[0]!.messages.filter((m) => m.role === 'tool')
assert(!JSON.stringify(reads.at(-1)).includes('Porto'), 'it is gone')
step('what is taken out can not be read any more, and is gone on both devices')

// ---- a text conversation goes in like one of a network, and the Chats window shows them as well
const sms = await call(b, 'POST', '/sms/sync', { messages: [{ id: 'm1', number: 'ROSABANK', dir: 'in', body: 'The code is 4471', ts: Math.floor(Date.now() / 1000) }] })
assert.deepEqual(Object.keys(sms), ['ok'], JSON.stringify(sms))
await a.keyboard.press('Escape'); await overview(a)
await a.locator('.x-shell-ov').getByLabel('Refresh').click()
const rosa = row(a, 'chat', 'ROSABANK')
await rosa.waitFor()
await dragTo(a, rosa, 'ai')
const rosaChip = (p: Page) => p.locator('.x-ai__chip', { hasText: 'ROSABANK' })
await rosaChip(b).waitFor()
assert.match(await rosaChip(b).innerText(), /ROSABANK\s+Text messages/)
await dragTo(a, winCard(a, 'Files'), '1')
await dragTo(a, winCard(a, 'Browser'), '1')
await card(a, '1').click()
await dragTo(a, winCard(a, 'Chats'), 'ai')
await card(a, 'ai').click()
await a.locator('.x-win[data-win=chats]').getByText('ROSABANK').first().waitFor()
await calls(['read_window', { window: 'chats' }])
await next('Your bank sent a code.')
await ask(a, '@Ada What does Chats show?')
await answer(a, /sent a code/)
const seen = (await asked()).at(-1)!.messages.filter((m) => m.role === 'tool').at(-1)!.content
assert.match(seen, /ROSABANK/)
assert.match(JSON.stringify((await asked()).at(-1)), /4471/, 'what is in it is given to the agent')
await dragTo(a, winCard(a, 'Chats'), '1')
await until('what is said is there too', () => t(b, 'ai-answer').last().innerText(), (x) => x.includes('sent a code'))
await shot(a, 'texts')
step('a text conversation can be put in, and the agents read it')

// ---- a device whose list lacks one kind that is in it is told which, and gets nothing else
const { dev, list } = await b.evaluate(() => ({ dev: window.__phe.state.dev, list: { ...window.__phe.mine.access } as Record<string, string> }))
const allow = async (access: Record<string, string>) => assert('ok' in await call(a, 'PUT', `/phe/devices/${dev}/access`, { manage: false, access }))
const without = (kind: string) => Object.fromEntries(Object.entries(list).filter(([k]) => k !== kind))
const LACKS = /^To see the AI workspace, this device also needs access to text messages\. You can change that in Settings, Devices\.$/
const told = async () => {
  await t(b, 'ai-missing').waitFor()
  assert.match(await t(b, 'ai-missing').innerText(), /also needs access to text messages\. You can change that in Settings, Devices\./)
  assert.equal(await b.locator('.x-ai').count(), 0)
  const w = (await call(b, 'GET', '/phe/agents/workspace')).ok
  assert.deepEqual([w.on, w.items, w.apps, w.chat], [true, [], [], undefined])
  assert.match(w.missing, LACKS)
  const c = (await call(a, 'GET', '/phe/agents/workspace')).ok.chat.id
  assert(!JSON.stringify((await call(b, 'GET', '/phe/agents/chats?q=code')).ok).includes('sent a code'))
  for (const [m, path, body] of [['GET', `/phe/agents/chats/${c}`], ['POST', `/phe/agents/chats/${c}/send`, { text: 'Hi' }], ['POST', '/phe/agents/workspace/ask', { text: 'Hi', windows: [] }], ['POST', '/phe/agents/workspace/add', { agents: ids }]] as const) assert.match((await call(b, m, path, body)).no!, LACKS, path)
}
await allow(without('sms'))
await told()
await shot(b, 'missing')
await b.emulateMedia({ colorScheme: 'dark' }); await shot(b, 'missing-dark'); await b.emulateMedia({ colorScheme: 'light' })
await dragTo(b, app(b, 'Calendar'), 'ai', false)
assert.match(await b.locator('.x-shell-hint').innerText(), LACKS)
await b.mouse.up()
await a.locator('[aria-label="Take ROSABANK out"]').click()
await gone(rosaChip(a))
await told()
step('a device without text messages is told so, also once the conversation is taken out: what was said about it is there')

// ---- Clear ends that: it sees the workspace again, and not the messages from before
const space = (await call(a, 'GET', '/phe/agents/workspace')).ok.chat.id as number
assert('ok' in await call(a, 'POST', `/phe/agents/chats/${space}/clear`, {}))
await b.locator('.x-ai').waitFor()
await has(b, all.filter((x) => x !== 'plan.txt'))
await t(b, 'ai-asked').waitFor()
assert.match(await t(b, 'ai-asked').innerText(), /And now\?/, 'the newest question it may read: not the one about the text messages')
await next('A fresh start.')
await ask(a, '@Ada Is it Friday?')
await answer(a, /fresh start/)
await answer(b, /fresh start/)
await t(b, 'ai-open-chats').click()
await until('Chats shows it', () => t(b, 'agent-title').innerText().catch(() => ''), (x) => x === 'AI workspace')
assert.match(await t(b, 'agent-missing').innerText(), /^To see all older messages, this device also needs access to .*text messages/)
assert(!(await b.locator('[data-test=thread]').innerText()).includes('sent a code'))
await shot(b, 'older')
assert.match(JSON.stringify((await call(a, 'GET', `/phe/agents/chats/${space}`)).ok), /sent a code/, 'the other one still has them')
step('cleared, it is there again, without the messages from before')

// ---- an event is prepared with the calendar to read; to save it takes more
await allow({ ...list, calendar: 'read' })
await calls(['prepare_event', { title: 'Pier walk', start: `${day}T18:00`, end: `${day}T19:00` }])
await next('I prepared the walk.')
await overview(b); await card(b, 'ai').click()
await ask(b, '@Ada Plan a walk')
await answer(b, /prepared the walk/)
assert.equal(await t(b, 'ai-button').isDisabled(), true)
assert.equal(await t(b, 'ai-button-why').innerText(), 'This device can only read the calendar. You can change that in Settings, Devices.')
assert.equal(await t(a, 'ai-button').isEnabled(), true)
await shot(b, 'calendar-read')
await allow(list)
await until('it can be pressed', () => t(b, 'ai-button').isEnabled(), (x) => x)

// ---- the list changes in the middle of an answer
await next('The harbour is open and so is the office', { hold: 14 })
await ask(b, '@Ada What is open?')
await answer(a, /The harbour/, 'writing')
await allow(without('mail'))
await answer(a, /the device that asked has no access to it now/, 'stopped')
await t(b, 'ai-missing').waitFor()
assert.match(await t(b, 'ai-missing').innerText(), /access to mail\./)
await allow(list)
await b.locator('.x-ai').waitFor()
step('a prepared event needs the calendar to change; an answer ends when the device that asked loses a kind that is in it')

// ---- a mail that is open stays open on the way to another workspace and back, and its formatted words are read; a password is not
await dragTo(a, app(a, 'Mail'), 'ai')
await winCard(a, 'Mail').click()
const mail = a.locator('.x-win[data-win=mail]')
await view(a, 'Junk')
await mail.locator('[data-test=mail-list] button', { hasText: 'Harbour festival programme' }).click()
await mail.getByText('Formatted view').click()
await mail.locator('[data-test=mail-frame]').waitFor()
await overview(a); await card(a, '1').click()
assert.equal(await mail.isVisible(), false)
await card(a, 'ai').click()
await mail.locator('[data-test=mail-frame]').waitFor()
await mail.locator('.x-win__body').evaluate((el) => { for (const [type, value] of [['text', 'field-in-sight'], ['password', 'secret-hunter2']]) { const i = document.createElement('input'); i.type = type!; i.value = value!; el.append(i) } })
await calls(['read_window', { window: 'mail' }])
await next('The festival.')
await ask(a, '@Ada Which mail is open?')
await answer(a, /The festival/)
const open = (await asked()).at(-1)!.messages.filter((m) => m.role === 'tool').at(-1)!.content
assert.match(open, /Harbour festival programme/); assert.match(open, /The programme is out\./); assert.match(open, /field-in-sight/)
assert(!JSON.stringify((await asked()).slice(-2)).includes('hunter2'), 'a password is not read')
step('a mail stays open in its window on another workspace, and what the window shows is read without passwords')

// ---- without dragging: the menu of a row
await row(a, 'mail', 'City Library').click({ button: 'right' })
await a.getByRole('menuitem', { name: 'Add to AI workspace' }).click()
await a.locator('.x-ai__chip', { hasText: 'Your books are due' }).waitFor()
await a.locator('[aria-label^="Take Your books are due"]').click()
await gone(a.locator('.x-ai__chip', { hasText: 'Your books are due' }))
step('a row goes in from its menu as well')

// ---- a model without tools gets the beginnings; six messages, then they wait
await next('This model does not support tools', { status: 400 })
await next('I read the page.')
await ask(a, '@Ada And without tools?')
await answer(a, /I read the page/)
const plainAsk = (await asked()).at(-1)!
assert.deepEqual(toolsOf(plainAsk), [])
assert.match(JSON.stringify(plainAsk.messages), /harbour/)
assert(!/ROSABANK|4471/.test(JSON.stringify(plainAsk)))
for (let i = 0; i < 6; i++) await next(`${i % 2 ? '@Ada' : '@Ben'} your turn, number ${i + 1}`)
await ask(a, '@Ada Talk to each other')
await t(a, 'ai-paused').waitFor()
assert.match(await t(a, 'ai-paused').innerText(), /The agents wait for you/)
assert.equal(await t(a, 'ai-answer').count(), 6)
await shot(a, 'paused')
await t(a, 'ai-paused').getByRole('button', { name: 'End' }).click()
await gone(t(a, 'ai-paused'))
step('a model without tools is given what is there as text; after six messages the agents wait')

// ---- a link asks first here too, in what the owner wrote and in an answer
await next('See [your bank](https://bank.example.org@evil.example.com/a).')
await ask(a, '@Ada Is www.example.org the right one?')
await answer(a, /your bank/)
for (const [where, site] of [['ai-asked', 'www.example.org'], ['ai-answer', 'evil.example.com']]) {
  await t(a, where).locator('.ph-link').click()
  await until('the site it leads to', () => t(a, 'link-site').innerText(), (x) => x === site)
  if (where === 'ai-answer') await shot(a, 'link')
  await a.keyboard.press('Escape')
  await gone(t(a, 'link-dialog'))
}
assert.equal(a.context().pages().length, 1, 'nothing was opened')
step('a link in the AI workspace asks first')

// ---- dark, narrow, and a reload: all is as it was
await a.emulateMedia({ colorScheme: 'dark' }); await shot(a, 'dark')
await a.setViewportSize({ width: 1100, height: 760 }); await shot(a, 'narrow')
await a.setViewportSize({ width: 1600, height: 1000 }); await a.emulateMedia({ colorScheme: 'light' })
await a.waitForTimeout(800) // the desktop's state is sent half a second after its last change
await a.reload(); await overview(a)
await until('the AI workspace is the current one', () => a.locator('.x-ws .is-current').getAttribute('data-space'), (x) => x === 'ai')
assert.equal(await winCard(a, 'Mail').count(), 1)
await t(a, 'ai-answer').first().waitFor()

// ---- turned off
assert.match((await call(b, 'PUT', '/phe/agents/workspace', { on: false })).no!, /can't manage/)
assert('ok' in await call(a, 'PUT', '/phe/agents/workspace', { on: false }))
for (const p of [a, b]) await gone(card(p, 'ai'))
assert.equal(await winCard(a, 'Mail').count(), 1, 'its windows are on the first workspace')
assert.deepEqual((await call(a, 'GET', '/phe/agents/workspace')).ok.items, [])
assert.equal((await call(a, 'GET', '/phe/agents/chats')).ok.chats[0].name, 'AI workspace')
step('after a reload all is as it was; turned off, it is empty and gone, and the conversation stays')
await browser.close(); feed.close()
line.destroy()
assert.deepEqual(errors, [])
void ids
console.log('workspace: all passed')
