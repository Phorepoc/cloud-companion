// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

// The largest window a client may ask for: a side as long as a 4K screen's long side (a phone with such a screen, held upright, is 1644 x 3840),
// and no more pixels than a 4K screen has. The screenful is drawn, cut into tiles and sent, so the size is also what the browser and the
// network carry: a client cannot ask for more than that.
const (
	maxViewSide   = 3840
	maxViewPixels = 3840 * 2160
)

// clampViewport keeps a requested viewport in a sane range: at least a small phone's width, at most the largest window. One with too many
// pixels keeps its width and loses height.
func clampViewport(w, h int) (int, int) {
	w, h = min(max(w, 240), maxViewSide), min(max(h, 240), maxViewSide)
	if w*h > maxViewPixels {
		h = max(maxViewPixels/w, 240)
	}
	return w, h
}
