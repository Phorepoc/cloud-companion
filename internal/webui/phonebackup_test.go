// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
)

// A phone's backup: its login reaches its own folder and nothing else, nothing else reaches that folder, and the login ends with
// the device while the backup stays for the next one.
func TestPhoneBackup(t *testing.T) {
	r := newAccessRig(t, "http://127.0.0.1:1", "http://127.0.0.1:1")
	phone, other, boss := r.device(access.Ordinary()), r.device(access.Ordinary()), r.device(access.Everything())
	os.WriteFile(filepath.Join(r.dir, "files", "notes.txt"), []byte("mine"), 0o644)

	type made struct{ ID, Name, Path, User, Password string }
	ask := func(d *fakeDevice, method, p, body string) (int, string) {
		t.Helper()
		var in any
		if body != "" {
			in = json.RawMessage(body)
		}
		code, out := d.call(t, method, p, in)
		b, _ := json.Marshal(out)
		return code, string(b)
	}
	call := func(d *fakeDevice, method, p, body string, want int) string {
		t.Helper()
		code, b := ask(d, method, p, body)
		if code != want {
			t.Fatalf("%s %s: %d %s", method, p, code, b)
		}
		return b
	}
	make := func(d *fakeDevice, p, body string) made {
		t.Helper()
		var m made
		if err := json.Unmarshal([]byte(call(d, "POST", p, body, 200)), &m); err != nil || m.Password == "" || m.Path != "/backup/" {
			t.Fatalf("%+v %v", m, err)
		}
		return m
	}
	dav := func(m made, method, p, body string, hdr ...string) (int, string) {
		t.Helper()
		q, _ := http.NewRequest(method, r.http.URL+p, strings.NewReader(body))
		q.SetBasicAuth(m.User, m.Password)
		for i := 0; i+1 < len(hdr); i += 2 {
			q.Header.Set(hdr[i], hdr[i+1])
		}
		res, err := http.DefaultClient.Do(q)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	call(phone, "POST", "/phe/phone-backups", `{"name":" "}`, 400)
	a, b := make(phone, "/phe/phone-backups", `{"name":"My phone"}`), make(other, "/phe/phone-backups", `{"name":"Tablet"}`)
	if code, _ := dav(a, "MKCOL", "/backup/.SeedVaultAndroidBackup", ""); code != 201 {
		t.Fatalf("MKCOL: %d", code)
	}
	if code, _ := dav(a, "PUT", "/backup/.SeedVaultAndroidBackup/blob", "sealed"); code != 201 {
		t.Fatalf("PUT: %d", code)
	}
	if code, body := dav(a, "PROPFIND", "/backup/", "", "Depth", "1"); code != 207 || strings.Contains(body, "notes.txt") || !strings.Contains(body, ".SeedVaultAndroidBackup") {
		t.Fatalf("its own folder: %d %s", code, body)
	}
	if code, _ := dav(b, "GET", "/backup/.SeedVaultAndroidBackup/blob", ""); code != 404 {
		t.Fatalf("another phone's backup: %d", code)
	}
	if code, body := dav(a, "GET", "/backup/../../notes.txt", ""); code < 300 || strings.Contains(body, "mine") {
		t.Fatalf("out of the folder: %d %q", code, body)
	}
	if code, _ := dav(a, "PROPFIND", "/dav/", "", "Depth", "1"); code != 401 {
		t.Fatalf("the owner's files with a backup's login: %d", code)
	}

	// hidden from the files, by any path
	if s := call(boss, "GET", "/phe/files?path=", "", 200); strings.Contains(s, ".phe-") || !strings.Contains(s, "notes.txt") {
		t.Fatalf("the files: %s", s)
	}
	for _, p := range []string{backupFolder, backupFolder + "/" + a.ID, backupFolder + "/" + a.ID + "/.SeedVaultAndroidBackup"} {
		if code, s := ask(boss, "GET", "/phe/files?path="+p, ""); code < 400 {
			t.Fatalf("%s in the files: %d %s", p, code, s)
		}
	}

	// a device sees and changes its own; one that can manage, all
	if s := call(phone, "GET", "/phe/phone-backups", "", 200); !strings.Contains(s, a.ID) || strings.Contains(s, b.ID) || !strings.Contains(s, `"size":6`) || strings.Contains(s, a.Password) {
		t.Fatalf("its own backups: %s", s)
	}
	if s := call(boss, "GET", "/phe/phone-backups", "", 200); !strings.Contains(s, a.ID) || !strings.Contains(s, b.ID) {
		t.Fatalf("all backups: %s", s)
	}
	call(other, "POST", "/phe/phone-backups/"+a.ID+"/take", `{}`, 404)
	call(other, "POST", "/phe/phone-backups/"+a.ID+"/delete", `{}`, 404)

	// the phone is lost: its login ends, the backup stays, and a new phone goes on with it
	if err := r.st.Revoke(phone.id); err != nil {
		t.Fatal(err)
	}
	if code, _ := dav(a, "GET", "/backup/.SeedVaultAndroidBackup/blob", ""); code != 401 {
		t.Fatalf("the login of a device that was signed out: %d", code)
	}
	n := make(boss, "/phe/phone-backups/"+a.ID+"/take", `{}`)
	if code, body := dav(n, "GET", "/backup/.SeedVaultAndroidBackup/blob", ""); code != 200 || body != "sealed" {
		t.Fatalf("the backup on the new phone: %d %q", code, body)
	}
	if code, _ := dav(a, "GET", "/backup/.SeedVaultAndroidBackup/blob", ""); code != 401 {
		t.Fatalf("the old password: %d", code)
	}

	call(boss, "POST", "/phe/phone-backups/"+a.ID+"/delete", `{}`, 200)
	if code, _ := dav(n, "GET", "/backup/.SeedVaultAndroidBackup/blob", ""); code != 401 {
		t.Fatalf("a deleted backup's login: %d", code)
	}
	if _, err := os.Stat(filepath.Join(r.dir, "files", backupFolder, a.ID)); !os.IsNotExist(err) {
		t.Fatalf("a deleted backup's files: %v", err)
	}
	if code, _ := dav(b, "PROPFIND", "/backup/", "", "Depth", "0"); code != 207 {
		t.Fatalf("the other backup: %d", code)
	}
}
