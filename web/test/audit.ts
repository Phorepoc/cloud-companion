// Copyright The Phorepoc Authors
// SPDX-License-Identifier: Apache-2.0
//
// Screenshots for a UI audit (not a test): every section in the classic layout (wide, phone; light, dark) and the desktop's
// states, in Firefox. BASE=… CODE=… OUT=/out/audit node --experimental-strip-types audit.ts
import { firefox, type Page } from 'playwright'

const BASE = process.env.BASE || 'http://localhost:8080'
const OUT = process.env.OUT || '.'
const SECTIONS = ['browse', 'chats', 'mail', 'calendar', 'contacts', 'files', 'photos', 'music', 'android', 'connections', 'catalogue', 'devices', 'settings']
const browser = await firefox.launch()
const ctx = await browser.newContext({ viewport: { width: 1280, height: 860 } })
const page = await ctx.newPage()
const snap = async (p: Page, name: string, schemes: ('light' | 'dark')[] = ['light']) => {
  for (const s of schemes) {
    await p.emulateMedia({ colorScheme: s }); await p.waitForTimeout(400)
    await p.screenshot({ path: `${OUT}/${name}-${s}.png` }); console.log('shot', name, s)
  }
  await p.emulateMedia({ colorScheme: 'light' })
}
const tryDo = async (what: string, f: () => Promise<unknown>) => { try { await f() } catch (e) { console.log('skip', what, String(e).split('\n')[0]) } }

await page.goto(BASE + '/#/pair')
await snap(page, 'pair', ['light', 'dark'])
await page.fill('[data-test=code]', process.env.CODE!)
await page.click('[data-test=pair]')
for (let i = 0; !(await page.evaluate(() => (window as any).__phe?.state.status === 'online')); i++) { if (i > 80) throw new Error('offline'); await page.waitForTimeout(250) }

for (const s of SECTIONS) { await page.goto(BASE + '/#/' + s); await page.waitForTimeout(1200); await snap(page, 'classic-' + s, ['light', 'dark']) }
await page.setViewportSize({ width: 390, height: 844 })
for (const s of SECTIONS) { await page.goto(BASE + '/#/' + s); await page.waitForTimeout(1000); await snap(page, 'phone-' + s) }
await tryDo('phone more', async () => { await page.getByText('More', { exact: true }).last().click(); await page.waitForTimeout(500); await snap(page, 'phone-more') })
await page.setViewportSize({ width: 800, height: 1100 })
for (const s of ['mail', 'files']) { await page.goto(BASE + '/#/' + s); await page.waitForTimeout(1000); await snap(page, 'tablet-' + s) }

await page.setViewportSize({ width: 1440, height: 900 })
// the layout is a per-device choice (desktop/layout.ts, Settings > Appearance): set it, then open the desktop route
await page.evaluate(() => localStorage.setItem('phecloud-layout', 'desktop'))
await page.goto(BASE + '/#/desktop?open=settings')
await page.waitForSelector('[data-test=desktop]')
await page.waitForTimeout(800)
await snap(page, 'desk-1-window', ['light', 'dark'])
await tryDo('mail', async () => { await page.click('[data-test=dock-mail]'); await page.waitForTimeout(600) })
await tryDo('music', async () => { await page.click('[data-test=dock-music]'); await page.waitForTimeout(600) })
await snap(page, 'desk-2-three-windows', ['light', 'dark'])
await tryDo('drag over dock', async () => {
  const b = (await page.locator('[data-test=win-music] header').boundingBox())!
  await page.mouse.move(b.x + 60, b.y + 15); await page.mouse.down(); await page.mouse.move(40, 300, { steps: 12 }); await page.mouse.move(30, 300, { steps: 3 }); await page.waitForTimeout(400)
  await snap(page, 'desk-3-dragging-to-left-edge'); await page.mouse.up(); await page.waitForTimeout(500)
  const b2 = (await page.locator('[data-test=win-mail] header').boundingBox())!
  await page.mouse.move(b2.x + 60, b2.y + 15); await page.mouse.down(); await page.mouse.move(b2.x - 200, b2.y + 200, { steps: 12 }); await page.mouse.up(); await page.waitForTimeout(400)
  await snap(page, 'desk-4-window-over-dock')
})
await tryDo('hover', async () => { await page.hover('[data-test=dock-mail]'); await page.waitForTimeout(900); await snap(page, 'desk-5-dock-hover') })
await page.mouse.move(700, 500)
await tryDo('overview', async () => { await page.click('[data-test=dock-launcher]'); await page.waitForSelector('[data-test=overview]'); await page.waitForTimeout(500); await snap(page, 'desk-6-overview', ['light', 'dark']); await page.keyboard.press('Escape') })
await tryDo('events', async () => { await page.click('[data-test=clock]'); await page.waitForTimeout(700); await snap(page, 'desk-7-events', ['light', 'dark']); await page.click('[data-test=clock]') })
await tryDo('menu', async () => { await page.getByRole('button', { name: 'Window' }).click(); await page.waitForTimeout(400); await snap(page, 'desk-8-window-menu'); await page.keyboard.press('Escape') })
await tryDo('right-click desktop', async () => { await page.mouse.click(1300, 860, { button: 'right' }); await page.waitForTimeout(400); await snap(page, 'desk-9-desktop-menu'); await page.keyboard.press('Escape') })
await browser.close()
