// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Command fakesvc runs the stand-in services for the browser suites (internal/fakes), all at once or the ones named:
//
//	fakesvc [name ...]
//
// It is a test tool: the release image does not contain it (Dockerfile target "fakes", web/test/compose.fakes.yml).
package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/phorepoc/cloud-companion/internal/fakes"
	// each fake registers itself
	_ "github.com/phorepoc/cloud-companion/internal/fakes/hub"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/immich"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/irc"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/matrix"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/news"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/nextcloud"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/openwebui"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/portainer"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/signal"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/sip"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/talk"
	_ "github.com/phorepoc/cloud-companion/internal/fakes/xmpp"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	want := os.Args[1:]
	if len(want) == 1 && want[0] == "all" {
		want = nil
	}
	errs := make(chan error)
	n := 0
	for _, f := range fakes.All() {
		if len(want) > 0 && !slices.Contains(want, f.Name) {
			continue
		}
		n++
		log.Printf("fake %s", f.Name)
		go func() { errs <- f.Run(ctx) }()
	}
	if n == 0 {
		log.Fatal("no fakes to run")
	}
	select {
	case <-ctx.Done():
	case err := <-errs:
		log.Fatal(err)
	}
}
