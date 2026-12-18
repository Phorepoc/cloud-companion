// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
//
// Settings → Services through the real UI (services.sh: a fake Portainer and Open WebUI next to Cloud Companion, internal/fakes). Portainer
// comes with an access token and five containers: phe-cloud, phe-caddy and phecloud-worker (Cloud Companion's compose project), whoami
// (the stack "tools", running) and backup-job (stopped). As a person would: a wrong token is refused and nothing is kept; the right
// one connects; the containers are listed under Cloud Companion and Other services; whoami's log shows; stopping asks first, and
// the state follows; Start brings it back; Open Portainer links to Portainer; Disconnect forgets it.
//   BASE=http://localhost:8080 CODE=<admin code> SERVER=http://portainer:9000 TOKEN=<access token> OUT=/out node --experimental-strip-types services.ts
import { chromium, type Page } from 'playwright'
import assert from 'node:assert/strict'

const BASE = process.env.BASE || 'http://localhost:8080'
const OUT = process.env.OUT || '.'
const { CODE, SERVER, TOKEN } = process.env
assert(CODE && SERVER && TOKEN, 'CODE, SERVER and TOKEN are required')
const t0 = Date.now()
const step = (s: string) => console.log(`[${((Date.now() - t0) / 1000).toFixed(1)}s] ${s}`)

for (let i = 0, last = ''; ; i++) {
  if (await fetch(SERVER + '/api/system/status').then((r) => r.ok || !(last = String(r.status)), (e) => { last = String(e.cause ?? e); return false })) break
  assert(i < 60, 'Portainer did not start: ' + last); await new Promise((r) => setTimeout(r, 1000))
}

const browser = await chromium.launch()
const ctx = await browser.newContext({ viewport: { width: 900, height: 1100 }, serviceWorkers: 'block' })
const page = await ctx.newPage()
const errors: string[] = []
page.on('pageerror', (e) => errors.push(e.message))
const shot = async (p: Page, name: string) => {
  for (const scheme of ['light', 'dark'] as const) {
    await p.emulateMedia({ colorScheme: scheme })
    await p.waitForTimeout(300)
    await p.screenshot({ path: `${OUT}/services-${scheme}-${name}.png` })
  }
  await p.emulateMedia({ colorScheme: 'light' })
}
const text = async (sel: string) => (await page.textContent(sel)) ?? ''

await page.goto(BASE)
await page.fill('[data-test=code]', CODE)
await page.click('[data-test=pair]')
await page.waitForFunction(() => window.__phe?.state.status === 'online', null, { timeout: 20000 })

await page.goto(BASE + '/#/settings/services')
await page.waitForSelector('[data-test=svc-form]')
await page.waitForSelector('[data-test=svc-ai]')
assert.match(await text('[data-test=svc-ai-text]'), /^Open WebUI at http:\/\/192\.168\.1\.20:3000\. Phones paired/)
assert.equal(await page.getAttribute('[data-test=svc-ai-open]', 'href'), 'http://192.168.1.20:3000')
step('AI models: where Open WebUI is, answering (the fake Open WebUI)')
await page.fill('[data-test=svc-url] input', SERVER)
await page.fill('[data-test=svc-token] input', 'ptr_wrong')
await page.click('[data-test=svc-connect]')
await page.waitForSelector('[data-test=svc-form-error]')
assert.match(await text('[data-test=svc-form-error]'), /refused the access token/)
await shot(page, 'connect')
await page.fill('[data-test=svc-token] input', TOKEN)
await page.click('[data-test=svc-connect]')
await page.waitForSelector('[data-test=svc-row-whoami]')
step('a wrong token refused; the right one connects')

const rows = (g: string) => page.locator(`[data-test=svc-group-${g}] li`).evaluateAll((l) => l.map((x) => x.getAttribute('data-test')))
assert.deepEqual(await rows('official'), ['svc-row-phe-caddy', 'svc-row-phe-cloud', 'svc-row-phecloud-worker'])
assert.deepEqual(await rows('other'), ['svc-row-backup-job', 'svc-row-whoami'])
assert.equal(await text('[data-test=svc-state-whoami]'), 'Running')
assert.equal(await text('[data-test=svc-state-backup-job]'), 'Stopped')
assert.match(await text('[data-test=svc-row-whoami]'), /traefik\/whoami:v1\.10 · Up 3 hours · tools/)
assert.equal(await page.getAttribute('[data-test=svc-open]', 'href'), SERVER)
assert.match(await text('[data-test=svc-stacks]'), /tools/)
await shot(page, 'list')
step('Cloud Companion and Other services listed, with states, stacks and the Portainer link')

await page.click('[data-test=svc-manage-whoami]')
await page.click('[data-test=svc-logs-btn]')
await page.waitForSelector('[data-test=svc-logs]')
assert.equal((await text('[data-test=svc-logs]')).trim(), 'whoami started\nwhoami warning: nothing to do\nwhoami ready')
await shot(page, 'logs')
step('whoami\'s log')

await page.click('[data-test=svc-stop]')
await page.waitForSelector('[data-test=svc-confirm]')
assert.match(await text('[data-test=svc-confirm]'), /Stop whoami\?/)
await page.click('[data-test=svc-confirm-cancel]')
assert.match(await text('[data-test=svc-dialog-state]'), /Running/, 'Cancel stopped it')
await page.click('[data-test=svc-stop]')
await page.click('[data-test=svc-confirm-ok]')
await page.waitForSelector('[data-test=svc-start]')
assert.match(await text('[data-test=svc-dialog-state]'), /Stopped/)
await page.click('[data-test=svc-start]')
await page.waitForSelector('[data-test=svc-stop]')
assert.match(await text('[data-test=svc-dialog-state]'), /Running/)
await page.click('[data-test=svc-close]')
step('stop asks first, then whoami stops; Start brings it back')

await page.click('[data-test=svc-manage-phe-cloud]')
await page.click('[data-test=svc-stop]')
assert.match(await text('[data-test=svc-confirm]'), /part of Cloud Companion/)
await page.click('[data-test=svc-confirm-cancel]')
await page.click('[data-test=svc-close]')
step('stopping a container of Cloud Companion says so')

await page.click('[data-test=svc-disconnect]')
await page.click('[data-test=svc-confirm-ok]')
await page.waitForSelector('[data-test=svc-form]')
await page.reload()
await page.waitForSelector('[data-test=svc-form]')
step('Disconnect forgets Portainer')

assert.deepEqual(errors, [], 'page errors')
await browser.close()
console.log('services: ok')
