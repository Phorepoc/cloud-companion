// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package access

import "sync"

// Live is what devices and logins have running: a download, an upload, the cloud browser's stream. When a list changes, what it
// no longer allows is cut off there and then. The zero Live is ready.
type Live struct {
	mu   sync.Mutex
	next int
	run  map[int]*running
}

type running struct {
	who string
	may func(List) bool
	cut func()
}

// Start notes something that runs for a device (or a login) as long as may says yes to its list; cut ends it. The caller looks at
// the list after Start, not before, so that no change falls between the two, and calls done when it is over.
func (v *Live) Start(who string, may func(List) bool, cut func()) (done func()) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.run == nil {
		v.run = map[int]*running{}
	}
	v.next++
	id := v.next
	v.run[id] = &running{who, may, cut}
	return func() { v.mu.Lock(); delete(v.run, id); v.mu.Unlock() }
}

// Apply cuts what the list a device has now doesn't allow.
func (v *Live) Apply(who string, l List) {
	v.end(who, func(r *running) bool { return !r.may(l) })
}

// End cuts everything a device has running: it was signed out.
func (v *Live) End(who string) {
	v.end(who, func(*running) bool { return true })
}

func (v *Live) end(who string, which func(*running) bool) {
	v.mu.Lock()
	var out []func()
	for id, r := range v.run {
		if r.who == who && which(r) {
			out = append(out, r.cut)
			delete(v.run, id)
		}
	}
	v.mu.Unlock()
	for _, cut := range out {
		cut()
	}
}

// Who lists those that have something running.
func (v *Live) Who() []string {
	v.mu.Lock()
	defer v.mu.Unlock()
	seen := map[string]bool{}
	var out []string
	for _, r := range v.run {
		if !seen[r.who] {
			seen[r.who] = true
			out = append(out, r.who)
		}
	}
	return out
}
