// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import "github.com/phorepoc/cloud-companion/internal/access"

// listOf is the list of a device that manages Cloud Companion, or of one paired without a choice.
func listOf(manage bool) access.List {
	if manage {
		return access.Everything()
	}
	return access.Ordinary()
}

// withDevices is an ordinary device that reaches the other ones.
func withDevices() access.List {
	l := access.Ordinary()
	l.Kinds[access.Devices] = access.On
	return l
}
