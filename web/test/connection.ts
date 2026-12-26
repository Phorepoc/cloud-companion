// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Playwright test (Firefox) of the web app's connection to its server (connection.sh):
//   UPSTREAM=phecloud:8080 CODE=ABCD-EFGH OUT=/out node --experimental-strip-types connection.ts
//
// The browser reaches the server at http://localhost:8080 through a relay in this script. localhost counts as secure, so the
// service worker is registered as with a trusted certificate; taking the relay away is a server that stopped.
//   1. The server away: the app opens from its saved copy, says after a few seconds that it can't reach the server, and
//      connects by itself when the server is back, with nothing pressed.
//   2. A connection that is alive is left alone: one socket for more than two rounds of asking for a sign of life.
//   3. A connection the server no longer answers on is noticed within the time the app gives an answer, and made again.
//   4. A page that was not running (its timers fire late, as in a background tab or after sleep) while an answer was on its
//      way: the late timer proves nothing, the connection is kept.

import { firefox, type WebSocketRoute } from 'playwright'
import assert from 'node:assert/strict'
import net from 'node:net'

const [UP_HOST, UP_PORT] = (process.env.UPSTREAM || 'phecloud:8080').split(':')
const CODE = process.env.CODE
const OUT = process.env.OUT || '.'
const BASE = 'http://localhost:8080'
assert(CODE, 'CODE (a pairing code from `phecloud paircode --manage`) is required')
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)

// the relay: the server as this browser sees it
let relay: net.Server | null = null
const open = new Set<net.Socket>()
const serverUp = () => new Promise<void>((res, rej) => {
  relay = net.createServer((c) => {
    const u = net.connect(Number(UP_PORT), UP_HOST)
    for (const s of [c, u]) { open.add(s); s.on('error', () => { c.destroy(); u.destroy() }); s.on('close', () => { open.delete(s); c.destroy(); u.destroy() }) }
    c.pipe(u); u.pipe(c)
  }).on('error', rej).listen(8080, '127.0.0.1', () => res())
})
const serverDown = () => new Promise<void>((res) => { for (const s of open) s.destroy(); relay!.close(() => res()); relay = null })

await serverUp()
const ctx = await firefox.launchPersistentContext('/tmp/profile-connection', { viewport: { width: 1280, height: 900 } })
const errors: string[] = []
const watch = (p: import('playwright').Page) => p.on('pageerror', (e) => errors.push(e.message))
const status = (p: import('playwright').Page) => p.evaluate(() => (window as unknown as { __phe?: { state: { status: string } } }).__phe?.state.status || '').catch(() => '')
const until = async (f: () => boolean | Promise<boolean>, what: string, ms = 20000) => { const t = Date.now(); while (!(await f())) { assert(Date.now() - t < ms, 'timed out: ' + what); await new Promise((r) => setTimeout(r, 200)) } }

// ---- 1. the server away, and back
const first = ctx.pages()[0] || await ctx.newPage()
watch(first)
await first.goto(BASE)
await first.fill('[data-test=code]', CODE)
await first.click('[data-test=pair]')
await first.waitForSelector('[data-test=classic]')
await until(async () => (await status(first)) === 'online', 'the paired browser is connected')
await until(() => first.evaluate(() => !!navigator.serviceWorker.controller), 'the service worker has the page')
await first.reload() // a load through the service worker: this is the copy it keeps
await first.waitForSelector('[data-test=classic]')
await until(async () => (await status(first)) === 'online', 'connected after the reload')
const page = await ctx.newPage() // before the first one goes: Firefox's window goes with its last tab
watch(page)
await first.close()
await serverDown()
await page.goto(BASE) // the server is not there: without the saved copy this fails
await page.waitForSelector('[data-test=classic]')
assert.notEqual(await status(page), 'online')
await page.waitForSelector('[data-test=away]', { timeout: 30000 })
assert.match((await page.textContent('[data-test=away-title]')) || '', /Can.t reach your server/)
await page.screenshot({ path: `${OUT}/connection-1-away.png` })
step('the server is away: the app opens from its saved copy and says that it can\'t reach the server')
await serverUp()
await until(async () => (await status(page)) === 'online', 'connected by itself once the server is back', 60000)
await until(async () => (await page.locator('[data-test=away]').count()) === 0, 'the note goes away')
step('the server is back: the app connects by itself')

// ---- 2 to 4: what goes over the socket is in this script's hands
const p = await ctx.newPage()
watch(p)
await page.close()
await p.clock.install() // the page's clock runs as usual until it is moved on below
let sockets = 0
let silent = 0 // the socket (by its number) whose frames from the server are kept back
const kept: (() => void)[] = []
await p.routeWebSocket(/\/ws$/, (ws: WebSocketRoute) => {
  const mine = ++sockets
  const server = ws.connectToServer()
  ws.onMessage((m) => server.send(m))
  server.onMessage((m) => { if (silent === mine) kept.push(() => ws.send(m)); else ws.send(m) })
})
await p.goto(BASE)
await p.waitForSelector('[data-test=classic]')
await until(async () => (await status(p)) === 'online', 'connected through the watched socket')
const lookedAt = () => p.evaluate(() => { document.dispatchEvent(new Event('visibilitychange')) }) // the app asks for a sign of life when it is looked at again

await p.waitForTimeout(62000) // two rounds of asking (25 s) and of waiting for the answer (10 s)
assert.equal(await status(p), 'online')
assert.equal(sockets, 1, 'a connection that was alive was made again')
step('a connection that is alive is left alone for a minute')

// 4 first, on the same socket: the answer is on its way while the page does not run
silent = 1
await lookedAt()
await p.waitForTimeout(500)
await p.clock.fastForward(30000) // the page was away for 30 s: the timer of the 10 s it gives an answer fires late
assert.equal(await status(p), 'online', 'a timer that fired late was taken for a dead connection')
silent = 0
for (const send of kept.splice(0)) send() // what the server had answered arrives now
await p.waitForTimeout(13000) // the app asked again, and this time is answered
assert.equal(await status(p), 'online')
assert.equal(sockets, 1, 'the connection was made again though the server had answered')
step('a page that was not running does not take its own lateness for a dead connection')

// 3. the server no longer answers on this socket
silent = 1
await lookedAt()
await until(async () => (await status(p)) !== 'online', 'a connection without a sign of life is given up', 15000)
await until(async () => (await status(p)) === 'online', 'and made again by itself', 20000)
assert.equal(sockets, 2)
step('a connection that gives no sign of life is given up within the time for an answer, and made again')

assert.deepEqual(errors, [], 'page errors')
await ctx.close()
await serverDown()
