// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// Android in the browser (cmd/pheandroid is the stream bridge; docs/android.md).
//
//	GET /phe/android/ticket   -> {configured, ticket, path}
//
// The bridge shares a secret (PHECLOUD_ANDROID_SECRET here, PHE_ANDROID_SECRET there) and refuses a stream without a ticket
// (deviceTicket). A ticket is good for two minutes; the page renews it while it shows the stream, and the bridge ends a stream
// whose ticket has run out. When Android is switched off for a device, the bridge is told at once (cutAndroid), at
// PHECLOUD_ANDROID_BRIDGE.

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
)

const androidTicketTTL = 2 * time.Minute

func (a *auth) androidRoutes(mux *router) {
	secret := os.Getenv("PHECLOUD_ANDROID_SECRET")
	bridge := strings.TrimRight(envOr("PHECLOUD_ANDROID_BRIDGE", "http://phe-android:8090"), "/")
	if secret != "" {
		a.lost = append(a.lost, func(dev string, l access.List) {
			if !l.Allows(access.Android, access.On) {
				go cutAndroid(bridge, secret, dev)
			}
		})
	}
	mux.HandleFunc("/phe/android/ticket", func(w http.ResponseWriter, r *http.Request) {
		if secret == "" {
			reply(w, 200, map[string]any{"configured": false})
			return
		}
		reply(w, 200, map[string]any{"configured": true, "ticket": androidTicket(secret, callerOf(r).dev, time.Now().Add(androidTicketTTL)), "path": "/android/"})
	})
}

func androidTicket(secret, dev string, exp time.Time) string {
	return deviceTicket(secret, "android", dev, exp)
}

// cutAndroid has the bridge end the device's stream and refuse the tickets it was given until now. Where the bridge can't be
// reached the stream ends with its ticket.
func cutAndroid(bridge, secret, dev string) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	t := deviceTicket(secret, "androidcut", dev, time.Now().Add(androidTicketTTL))
	req, err := http.NewRequestWithContext(ctx, "POST", bridge+"/cut", strings.NewReader(t))
	if err != nil {
		return
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		slog.Warn("the Android bridge is not reachable: a stream ends within two minutes", "err", err)
		return
	}
	res.Body.Close()
}
