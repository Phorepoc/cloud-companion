// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only
// The web app's own Android page (#/android): a native component, not an iframe. Pairs as a device that can manage, streams (VP8 in this headless Chromium), checks layout at phone and
// desktop widths in light and dark, input through the page, rotation (the frame follows), the app's own controls, reconnect. Screenshots: OUT/androidapp-*.png
import { chromium } from 'playwright'
import { tool, view, shownTitle } from './chrome.ts'
import { looks } from './looks.ts'
import assert from 'node:assert/strict'
import fs from 'fs'

const BASE = process.env.BASE, CODE = process.env.CODE, OUT = process.env.OUT || '/out'
assert(BASE && CODE, 'BASE and CODE (a pairing code from `phecloud paircode --manage`) are required')
async function hook(name: string) {
  for (const x of ['.done', '.out']) try { fs.unlinkSync(`${OUT}/hook-${name}${x}`) } catch (e) {}
  fs.writeFileSync(`${OUT}/hook-${name}.req`, '')
  for (let i = 0; i < 200; i++) { if (fs.existsSync(`${OUT}/hook-${name}.done`)) return fs.readFileSync(`${OUT}/hook-${name}.out`, 'utf8'); await new Promise((r) => setTimeout(r, 250)) }
  throw new Error('hook ' + name + ' timed out')
}
const browser = await chromium.launch()
const ctx = await browser.newContext({ bypassCSP: true, viewport: { width: 1280, height: 800 } })
const page = await ctx.newPage()
const problems: string[] = []
page.on('pageerror', (e) => problems.push('pageerror: ' + e.message))
page.on('console', (m) => { if (m.type() === 'error') problems.push('console: ' + m.text()) })

await page.goto(BASE)
await page.fill('[data-test=code]', CODE)
await page.click('[data-test=pair]')
await page.waitForFunction(() => window.__phe && window.__phe.state.status === 'online')
await page.goto(BASE + '/#/android?codec=vp8')
await page.waitForFunction(() => document.querySelector('[data-test=android-state]')?.textContent?.includes('Connected'), null, { timeout: 90000 })
console.log('the app page is live:', ((await page.textContent('[data-test=android-state]')) ?? '').trim())

const canvas = () => page.evaluate(() => {
  const c = (document.querySelector('[data-test=android-screen]') as HTMLCanvasElement), x = c.getContext('2d')!, d = x.getImageData(0, 0, c.width, c.height).data
  let min = 255, max = 0
  for (let i = 0; i < d.length; i += 4 * 97) { const v = (d[i] + d[i + 1] + d[i + 2]) / 3; if (v < min) min = v; if (v > max) max = v }
  return { w: c.width, h: c.height, range: max - min, hash: Array.from(d.filter((_, i) => i % 4001 === 0)).join(',') }
})
const geometry = () => page.evaluate(() => {
  const f = document.querySelector('.ph-frame')!.getBoundingClientRect(), c = (document.querySelector('[data-test=android-screen]') as HTMLCanvasElement)
  return { fw: f.width, fh: f.height, ft: f.top, fb: f.bottom, vw: innerWidth, vh: innerHeight, scrollW: document.documentElement.scrollWidth, ar: c.width / c.height }
})
async function shots(name: string) {
  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme }); await page.waitForTimeout(400)
    await page.screenshot({ path: `${OUT}/androidapp-${name}-${scheme}.png` })
  }
  await page.emulateMedia({ colorScheme: 'light' })
}
const sizes: Record<string, unknown> = {}
async function layout(label: string) {
  await page.waitForTimeout(600)
  const g = await geometry(), c = await canvas()
  assert(c.range > 30, label + ': the canvas looks blank')
  assert(g.scrollW <= g.vw + 1, label + ': the page scrolls sideways (' + g.scrollW + ' > ' + g.vw + ')')
  assert(g.fw <= g.vw + 1, label + ': the frame is wider than the screen')
  assert(Math.abs(g.fw / g.fh - g.ar) < 0.03, label + ': the frame is not the stream shape (' + (g.fw / g.fh).toFixed(3) + ' vs ' + g.ar.toFixed(3) + ')')
  console.log(`${label}: frame ${g.fw.toFixed(0)}x${g.fh.toFixed(0)} in ${g.vw}x${g.vh}, stream ${c.w}x${c.h}`)
  sizes[label] = g
  return g
}

// the display follows the window: a desktop window gets a large landscape display, a phone-sized window a portrait one
const shapeIs = async (wide: boolean, label: string) => {
  const t0 = Date.now()
  for (;;) { const c = await canvas(); if ((c.w > c.h) === wide && c.range > 30) return; if (Date.now() - t0 > 40000) throw new Error(label + ': the stream did not become ' + (wide ? 'landscape' : 'portrait')); await page.waitForTimeout(500) }
}
await shapeIs(true, 'desktop')
let g = await layout('desktop')
assert(g.fw > g.fh, 'a desktop window gets a landscape frame')
assert(g.fb <= g.vh + 40, 'the whole screen should be (nearly) visible without scrolling on desktop')
await shots('1-desktop')

// the app's own controls work: Home shows the image's own launcher, then a click in the middle of the screen (through the page canvas) changes it
await tool(page, 'Home'); await page.waitForTimeout(2500)
const h0 = (await canvas()).hash
const box = await page.locator('[data-test=android-screen]').boundingBox()
assert(box, 'the screen is laid out')
await page.mouse.click(box.x + box.width * 0.5, box.y + box.height * 0.5)
await page.waitForTimeout(1800)
assert.notEqual((await canvas()).hash, h0, 'a click through the page canvas did not change the screen')
await page.screenshot({ path: `${OUT}/androidapp-tapped.png` })
await tool(page, 'Back'); await page.waitForTimeout(800)
console.log('input through the page: ok')
await tool(page, 'Home'); await page.waitForTimeout(1000)

// the screen fills the window in desktop mode: no padding around it
{
  const st = await page.locator('[data-test=android-stage]').boundingBox()
  const fr = await page.locator('.ph-frame').boundingBox()
  assert(st && fr, 'stage and frame are laid out')
  assert(fr.width >= st.width - 3 || fr.height >= st.height - 3, `the screen touches the stage on one axis (${JSON.stringify(fr)} in ${JSON.stringify(st)})`)
  assert(fr.width * fr.height >= st.width * st.height * 0.9, `the screen uses at least 90% of the area (${JSON.stringify(fr)} in ${JSON.stringify(st)})`)
  // the controls are in the title bar
  const hdr = await page.locator('.x-cl__bar').boundingBox()
  const hb = await page.locator('.x-cl__actions [aria-label=Home]').boundingBox()
  assert(hdr && hb && hb.y >= hdr.y - 1 && hb.y + hb.height <= hdr.y + hdr.height + 1, 'the Android buttons are in the title bar')
  console.log('desktop mode fills the window')
}

// the mode buttons: phone mode in a desktop-sized window (a portrait display, the phone launcher), then desktop mode again
await view(page, 'Phone mode')
await shapeIs(false, 'phone mode in a wide window')
assert.equal(await shownTitle(page), 'Phone mode')
g = await layout('phone mode, wide window')
assert(g.fh > g.fw, 'phone mode is portrait whatever the window')
await shots('2a-phone-mode')
await view(page, 'Desktop mode')
await shapeIs(true, 'desktop mode again')
assert.equal(await shownTitle(page), 'Desktop mode')
g = await layout('desktop mode again')
assert(g.fw > g.fh)
console.log('the mode buttons switch between phone and desktop Android')

// phone width: the display becomes phone-shaped (portrait)
await page.setViewportSize({ width: 390, height: 844 })
await shapeIs(false, 'phone')
g = await layout('phone')
assert(g.fh > g.fw, 'a phone window gets a portrait frame')
await shots('2-phone')

// and back: window resize is followed (debounced) in both directions
await page.setViewportSize({ width: 1280, height: 800 })
await shapeIs(true, 'desktop again')
g = await layout('desktop again'); assert(g.fw > g.fh)
await shots('3-desktop-again')

// the controls: sound toggles, installing from the title bar (an APK through the app, F-Droid's prompt), reconnect
await tool(page, 'Sound off')
await tool(page, 'Sound on') // the action is named for what it shows: it now reads Sound on
// Install an APK file opens the device's file picker on the page's own input
const [chooser] = await Promise.all([page.waitForEvent('filechooser'), tool(page, 'Install an APK file')])
await chooser.setFiles('/t/markor.apk')
await page.waitForFunction(() => /Installing/.test(document.querySelector('[data-test=android-note]')?.textContent ?? ''), null, { timeout: 10000 })
await page.waitForFunction(() => /installed|failed/.test((document.querySelector('[data-test=android-note]')?.textContent ?? '')), null, { timeout: 120000 })
const inst = (await page.textContent('[data-test=android-note]')) ?? ''
console.log('install through the app:', inst.trim())
assert(inst.includes('installed. Success'))
// Install from F-Droid asks for the package name in a small prompt; Cancel leaves it
await tool(page, 'Install from F-Droid'); await page.waitForSelector('[data-test=android-pkg]')
await page.fill('[data-test=android-pkg]', 'org.fossify.notes'); await looks(page, 'android-fdroid')
await page.screenshot({ path: `${OUT}/androidapp-5-install-fdroid.png` })
await page.keyboard.press('Escape'); await page.waitForTimeout(400)
await tool(page, 'Reconnect')
await page.waitForFunction(() => document.querySelector('[data-test=android-state]')?.textContent?.includes('Connected'), null, { timeout: 60000 })
assert((await canvas()).range > 30)
console.log('reconnect: live again')
// a viewer replaced by another one shows the closed state with the reconnect button (open a second page)
const p2 = await ctx.newPage()
await p2.goto(BASE + '/#/android?codec=vp8')
await p2.waitForFunction(() => document.querySelector('[data-test=android-state]')?.textContent?.includes('Connected'), null, { timeout: 60000 })
await page.waitForFunction(() => !(document.querySelector('[data-test=android-state]')?.textContent ?? '').includes('Connected'), null, { timeout: 20000 })
const st = ((await page.textContent('[data-test=android-state]')) ?? '').trim(); console.log('first viewer after the second took over:', st); assert(st.includes('took over'))
await page.screenshot({ path: `${OUT}/androidapp-6-replaced.png` })
await p2.close()
assert.deepEqual(problems.filter((p) => !/favicon|WebSocket connection/.test(p)), [], 'console problems')
await browser.close()
console.log('OK')
