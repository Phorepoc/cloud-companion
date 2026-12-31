// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// Backups of whole phones (docs/phone-backup.md). The phone's own backup app (Seedvault) encrypts and writes them over WebDAV at
// /backup/, with a login that reaches that phone's folder and nothing else. The folders lie hidden in the owner's files.
//
//	GET  /phe/phone-backups              {backups: [{id, name, mine, paired, created, used, size}]}   a device's own; all with Manage
//	POST /phe/phone-backups {name}       -> {id, name, path, user, password}   makes this device's (the password is shown once)
//	POST /phe/phone-backups/{id}/take    -> the same: this device goes on with that backup, and its old password stops
//	POST /phe/phone-backups/{id}/delete  -> {ok}   the login and everything in the folder

import (
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/phorepoc/cloud-companion/internal/store"
	"golang.org/x/net/webdav"
)

const (
	backupPrefix = "/backup"
	backupFolder = ".phe-phones" // in the owner's files; .phe- keeps it out of everything that shows them
)

func (f *filesAPI) backupDir(id string) string { return filepath.Join(f.fs.Dir, backupFolder, id) }

func dirSize(dir string) int64 {
	var n int64
	filepath.WalkDir(dir, func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if fi, err := d.Info(); err == nil {
				n += fi.Size()
			}
		}
		return nil
	})
	return n
}

func (f *filesAPI) phoneBackupRoutes(mux *router) {
	// the backup {id} names, if it is the caller's or the caller can manage; it answers when not
	find := func(w http.ResponseWriter, r *http.Request) (store.PhoneBackup, bool) {
		all, err := f.st.PhoneBackups()
		if err != nil {
			bad(w, 500, "could not read the backups")
			return store.PhoneBackup{}, false
		}
		c := callerOf(r)
		for _, b := range all {
			if b.ID == r.PathValue("id") && (b.Dev == c.dev || c.list.Manage) {
				return b, true
			}
		}
		bad(w, 404, "no such backup")
		return store.PhoneBackup{}, false
	}
	made := func(w http.ResponseWriter, id, name, password string) {
		w.Header().Set("Cache-Control", "no-store")
		reply(w, 200, map[string]any{"id": id, "name": name, "path": backupPrefix + "/", "user": id, "password": password})
	}

	mux.HandleFunc("GET /phe/phone-backups", func(w http.ResponseWriter, r *http.Request) {
		all, err := f.st.PhoneBackups()
		if err != nil {
			bad(w, 500, "could not read the backups")
			return
		}
		c := callerOf(r)
		out := []map[string]any{}
		for _, b := range all {
			if b.Dev != c.dev && !c.list.Manage {
				continue
			}
			_, gone := f.st.Access(b.Dev)
			out = append(out, map[string]any{"id": b.ID, "name": b.Name, "mine": b.Dev == c.dev, "paired": gone == nil,
				"created": b.Created, "used": b.Used, "size": dirSize(f.backupDir(b.ID))})
		}
		reply(w, 200, map[string]any{"backups": out})
	})
	mux.HandleFunc("POST /phe/phone-backups", func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Name string }
		if !readJSON(w, r, &in) {
			return
		}
		name := strings.TrimSpace(in.Name)
		if name == "" || utf8.RuneCountInString(name) > 60 {
			bad(w, 400, "give the backup a name of up to 60 characters")
			return
		}
		b, pw, err := f.st.NewPhoneBackup(callerOf(r).dev, name)
		if err != nil {
			bad(w, 500, "could not make the backup")
			return
		}
		made(w, b.ID, b.Name, pw)
	})
	mux.HandleFunc("POST /phe/phone-backups/{id}/take", func(w http.ResponseWriter, r *http.Request) {
		b, ok := find(w, r)
		if !ok {
			return
		}
		pw, err := f.st.TakePhoneBackup(b.ID, callerOf(r).dev)
		if err != nil {
			bad(w, 500, "could not make a new password")
			return
		}
		made(w, b.ID, b.Name, pw)
	})
	mux.HandleFunc("POST /phe/phone-backups/{id}/delete", func(w http.ResponseWriter, r *http.Request) {
		b, ok := find(w, r)
		if !ok {
			return
		}
		// the login first: nothing writes into the folder while it goes
		if err := f.st.RemovePhoneBackup(b.ID); err != nil {
			bad(w, 500, "could not delete the backup")
			return
		}
		if err := os.RemoveAll(f.backupDir(b.ID)); err != nil {
			bad(w, 500, "the backup is off, but not all of its files could be deleted")
			return
		}
		reply(w, 200, map[string]any{"ok": true})
	})

	var slow slowdown
	var mu sync.Mutex
	locks := map[string]webdav.LockSystem{} // one per backup: the same path in two of them is not the same file
	serve := func(w http.ResponseWriter, r *http.Request) {
		ip := infoOf(r).ClientIP
		id, pw, ok := r.BasicAuth()
		if !ok || !f.st.PhoneBackupLogin(id, pw) {
			if ok {
				slow.wrong(ip)
			}
			w.Header().Set("WWW-Authenticate", `Basic realm="Cloud Companion phone backup", charset="UTF-8"`)
			http.Error(w, "sign in with a phone backup's login", http.StatusUnauthorized)
			return
		}
		slow.right(ip)
		dir := f.backupDir(id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			http.Error(w, "the backup's folder can't be made", http.StatusInternalServerError)
			return
		}
		mu.Lock()
		ls := locks[id]
		if ls == nil {
			ls = webdav.NewMemLS()
			locks[id] = ls
		}
		mu.Unlock()
		w.Header().Set("Content-Security-Policy", "sandbox; default-src 'none'")
		(&webdav.Handler{Prefix: backupPrefix, FileSystem: webdav.Dir(dir), LockSystem: ls}).ServeHTTP(w, r)
	}
	mux.HandleFunc(backupPrefix+"/", serve)
	mux.HandleFunc(backupPrefix, serve)
}
