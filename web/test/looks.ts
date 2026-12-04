// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Checks on how a screen looks, run by the integration tests wherever a screen is shown (fields, dialogs, toasts):
//   - a field's floated label never overlaps the text typed in it
//   - a dialog's card is opaque (the page behind never shows through)
//   - button labels stay on one line
//   - toasts and dialog text are readable: contrast of at least 4.5:1 against what is behind them
import type { Page } from 'playwright'
import assert from 'node:assert/strict'

export async function looks(page: Page, where: string) {
  // judge the screen at rest: wait for running transitions (a label floating up, a dialog opening) to end; toasts stay
  await page.evaluate(() => Promise.all(document.getAnimations().filter((x) => !(x.effect as KeyframeEffect)?.target?.closest?.('.q-notification')).map((x) => x.finished.catch(() => {}))))
  const problems: string[] = await page.evaluate((debug) => {
    const out: string[] = []
    const rgb = (c: string) => (c.match(/[\d.]+/g) || []).map(Number)
    // the colour actually behind an element: walk up until an opaque background, blending translucent ones on the way
    const behind = (el: Element | null): number[] => {
      const layers: number[][] = []
      for (let e = el; e; e = e.parentElement) {
        // a design-system shape (.hd-sqf) paints its fill on ::after: that is its background
        const own = getComputedStyle(e).backgroundColor
        const c = rgb(e.classList.contains('hd-sqf') && rgb(own)[3] === 0 ? getComputedStyle(e, '::after').backgroundColor : own); const a = c.length > 3 ? c[3] : 1
        if (a > 0) { layers.push([c[0], c[1], c[2], a]); if (a >= 1) break }
      }
      let base = [255, 255, 255]
      for (const [r, g, b, a] of layers.reverse()) base = [r * a + base[0] * (1 - a), g * a + base[1] * (1 - a), b * a + base[2] * (1 - a)]
      return base
    }
    const lum = ([r, g, b]: number[]) => { const f = (v: number) => { v /= 255; return v <= 0.03928 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4 }; return 0.2126 * f(r) + 0.7152 * f(g) + 0.0722 * f(b) }
    const contrast = (el: Element) => {
      const s = getComputedStyle(el); const c = rgb(s.color); const a = (c.length > 3 ? c[3] : 1) * Number(s.opacity)
      const bg = behind(el); const fg = [0, 1, 2].map((i) => c[i] * a + bg[i] * (1 - a))
      const [x, y] = [lum(fg), lum(bg)].sort((p, q) => q - p); return (x + 0.05) / (y + 0.05)
    }
    const shown = (e: Element) => { const r = e.getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(e).visibility !== 'hidden' }
    // 1. labels: only fields with a value (an empty field's label sits in the middle, as a placeholder)
    for (const f of document.querySelectorAll('.q-field--float.q-field--labeled')) {
      const lab = f.querySelector('.q-field__label'); const nat = f.querySelector('.q-field__native, .q-field__input')
      if (!lab || !nat || !shown(lab) || !shown(nat)) continue
      const text = (nat as HTMLInputElement).value ?? nat.textContent
      if (!text) continue
      // the first line of text: the native box's top plus its padding
      const s = getComputedStyle(nat); const r = nat.getBoundingClientRect()
      const lineTop = r.top + parseFloat(s.paddingTop) + (parseFloat(s.lineHeight) - parseFloat(s.fontSize)) / 2
      const gap = lineTop - lab.getBoundingClientRect().bottom
      // a drop-down shows its value flush under the label (Quasar's layout, it reads fine); typed text needs a pixel
      if (gap < (f.classList.contains('q-select') ? 0 : 1)) out.push(`label "${lab.textContent?.trim()}" overlaps its text (${gap.toFixed(1)} px apart)` + (debug ? ` [label ${lab.getBoundingClientRect().top.toFixed(1)}-${lab.getBoundingClientRect().bottom.toFixed(1)} ${getComputedStyle(lab).transform} | native ${r.top.toFixed(1)} pt ${s.paddingTop} lh ${s.lineHeight} fs ${s.fontSize} | field ${f.getBoundingClientRect().top.toFixed(1)} ${f.className.replace(/q-field|row|no-wrap|items-start/g,'').trim()}]` : ''))
    }
    // 2. dialogs are opaque
    for (const c of document.querySelectorAll('.q-dialog .q-card')) {
      if (!shown(c)) continue
      const a = rgb(getComputedStyle(c).backgroundColor)[3] ?? 1
      if (a < 1) out.push(`dialog "${c.textContent?.trim().slice(0, 30)}" is see-through (alpha ${a})`)
    }
    // 3. button labels stay on one line
    for (const b of document.querySelectorAll('.q-btn .q-btn__content .block')) {
      if (!shown(b) || !b.textContent?.trim()) continue
      const lines = new Set([...b.getClientRects()].map((r) => Math.round(r.top))).size
      const lh = parseFloat(getComputedStyle(b).lineHeight) || parseFloat(getComputedStyle(b).fontSize) * 1.2
      if (lines > 1 || b.getBoundingClientRect().height > lh * 1.5) out.push(`button "${b.textContent.trim()}" wraps onto two lines`)
    }
    // 4. readable toasts and dialog text
    for (const el of document.querySelectorAll('.q-notification__message, [data-test=toast], .q-dialog .q-card [role=alert], .q-dialog .q-card .text-negative, .q-dialog .q-field__messages')) {
      if (!shown(el) || !el.textContent?.trim()) continue
      const k = contrast(el)
      if (k < 4.5) out.push(`"${el.textContent.trim().slice(0, 30)}" is hard to read (contrast ${k.toFixed(1)}:1)`)
    }
    return out
  }, !!process.env.LOOKS_SOFT)
  if (process.env.LOOKS_SOFT) { for (const x of problems) console.log(`LOOKS ${where}: ${x}`); return }
  assert.deepEqual(problems, [], `looks, ${where}`)
}
