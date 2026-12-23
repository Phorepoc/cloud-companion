// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import "testing"

func TestClampViewport(t *testing.T) {
	for _, c := range [][4]int{
		{360, 640, 360, 640}, {10, 10, 240, 240}, {1280, 720, 1280, 720}, {2560, 1600, 2560, 1600},
		// a tall phone in its own pixels, upright and turned
		{1080, 2400, 1080, 2400}, {1440, 3200, 1440, 3200}, {1644, 3840, 1644, 3840}, {3840, 1644, 3840, 1644},
		// more than the largest window: a side is cut, then the height until the pixels fit
		{5000, 5000, 3840, 2160}, {3000, 3840, 3000, 2764}, {1 << 30, 1 << 30, 3840, 2160}, {240, 1 << 30, 240, 3840},
	} {
		if w, h := clampViewport(c[0], c[1]); w != c[2] || h != c[3] {
			t.Errorf("clampViewport(%d,%d) = %d,%d want %d,%d", c[0], c[1], w, h, c[2], c[3])
		}
	}
}
