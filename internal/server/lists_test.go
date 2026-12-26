// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"

	"github.com/phorepoc/cloud-companion/internal/access"
)

// listOf is the list of a device that manages Cloud Companion, or of one paired without a choice.
func listOf(manage bool) access.List {
	if manage {
		return access.Everything()
	}
	return access.Ordinary()
}

// with gives a session made by hand its device's list.
func (s *session) with(l access.List) *session {
	s.list.Store(&l)
	return s
}

// dispatchNow is dispatch for tests that send one frame.
func (s *session) dispatchNow(typ string, raw []byte) error {
	return s.dispatch(context.Background(), typ, raw)
}
