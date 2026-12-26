// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"testing"
	"time"
)

func TestBrowserTicket(t *testing.T) {
	now := time.Unix(1000, 0)
	tk := browserTicket("s", "dev1", now.Add(time.Minute))
	if browserTicketDev("s", tk, now) != "dev1" {
		t.Fatal("a fresh ticket must pass")
	}
	if browserTicketDev("s", tk, now.Add(2*time.Minute)) != "" {
		t.Fatal("an old ticket must fail")
	}
	if browserTicketDev("other", tk, now) != "" || browserTicketDev("s", "junk", now) != "" || browserTicketDev("s", "2000.00", now) != "" {
		t.Fatal("a wrong ticket must fail")
	}
}
