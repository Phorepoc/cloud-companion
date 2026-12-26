// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/davhub"
	fakehub "github.com/phorepoc/cloud-companion/internal/fakes/hub"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// A message's file leaves the server only for a paired device, only by its message and part, and always as a download under
// a safe name: never as a type a browser would show. Files to send are taken up to the limits.
func TestMailFiles(t *testing.T) {
	hubSrv := httptest.NewServer(fakehub.New())
	defer hubSrv.Close()
	hub := &davhub.Client{URL: hubSrv.URL, Owner: fakehub.Owner, Token: fakehub.Token, HTTP: http.DefaultClient}
	st := store.OpenTest(t)
	mux := newRouter(newAuth(st))
	(&mailAPI{a: newAuth(st), hub: hub}).routes(mux)
	srv := httptest.NewServer(mux)
	defer srv.Close()
	id, key, err := st.NewDevice("phone", access.Ordinary())
	if err != nil {
		t.Fatal(err)
	}
	get := func(path string, signed bool) *http.Response {
		t.Helper()
		req, _ := http.NewRequest("GET", srv.URL+path, nil)
		if signed {
			req.Header.Set("X-Phe-Auth", signV2(id, key, "GET", req.URL, nil))
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return res
	}
	folders, _ := hub.MailFolders()
	var inbox string
	for _, f := range folders {
		if f.Role == "inbox" {
			inbox = f.ID
		}
	}
	list, _, err := hub.MailList(inbox, 0, "report")
	if err != nil || len(list) != 1 {
		t.Fatalf("the report: %v %v", list, err)
	}
	m, err := hub.MailRead(list[0].ID)
	if err != nil || len(m.Files) != 2 {
		t.Fatalf("its files: %+v %v", m, err)
	}

	// the trap: a page its sender called a picture, with folders and a direction change in its name
	res := get("/phe/mail/file?id="+m.ID+"&part="+m.Files[1].ID, true)
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != 200 || !strings.Contains(string(body), "<script>") {
		t.Fatalf("the file: %d %q", res.StatusCode, body)
	}
	for k, want := range map[string]string{"Content-Type": "application/octet-stream", "X-Content-Type-Options": "nosniff", "Cache-Control": "no-store",
		"Content-Disposition": "attachment; filename*=UTF-8''holidaygpj.html", "Content-Security-Policy": "default-src 'none'; sandbox"} {
		if got := res.Header.Get(k); got != want {
			t.Errorf("%s: %q, want %q", k, got, want)
		}
	}
	for why, path := range map[string]string{"another part": "/phe/mail/file?id=" + m.ID + "&part=p99", "no part": "/phe/mail/file?id=" + m.ID,
		"a blob id for a part": "/phe/mail/file?id=" + m.ID + "&part=blob40", "no message": "/phe/mail/file?part=" + m.Files[0].ID} {
		if res := get(path, true); res.StatusCode != 404 {
			t.Errorf("%s: %d", why, res.StatusCode)
		}
	}
	if res := get("/phe/mail/file?id="+m.ID+"&part="+m.Files[0].ID, false); res.StatusCode != 403 {
		t.Errorf("without a paired device: %d", res.StatusCode)
	}

	// files to send
	upload := func(signed bool, files map[string]string, order ...string) (int, map[string]any) {
		t.Helper()
		var b bytes.Buffer
		w := multipart.NewWriter(&b)
		for _, name := range order {
			p, _ := w.CreateFormFile("file", name)
			p.Write([]byte(files[name]))
		}
		w.Close()
		req, _ := http.NewRequest("POST", srv.URL+"/phe/mail/upload", &b)
		req.Header.Set("Content-Type", w.FormDataContentType())
		if signed {
			req.Header.Set("X-Phe-Auth", signV2Hash(id, key, "POST", req.URL, "u"))
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		var j map[string]any
		json.NewDecoder(res.Body).Decode(&j)
		return res.StatusCode, j
	}
	code, j := upload(true, map[string]string{"../../a\u202eb.txt": "hello", "photo.JPG": "not really"}, "../../a\u202eb.txt", "photo.JPG")
	fs, _ := j["files"].([]any)
	if code != 200 || len(fs) != 2 || fs[0].(map[string]any)["name"] != "ab.txt" || fs[0].(map[string]any)["size"] != float64(5) || fs[1].(map[string]any)["name"] != "photo.JPG" {
		t.Fatalf("upload: %d %v", code, j)
	}
	attach, err := hub.MailAttachments([]string{fs[0].(map[string]any)["id"].(string), fs[1].(map[string]any)["id"].(string)}, "", nil)
	if err != nil || len(attach) != 2 || attach[0].Name != "ab.txt" {
		t.Fatalf("what was uploaded can be sent: %+v %v", attach, err)
	}
	if code, _ := upload(false, map[string]string{"a.txt": "x"}, "a.txt"); code != 403 {
		t.Errorf("an upload without a paired device: %d", code)
	}
	if code, j := upload(true, map[string]string{"empty.txt": ""}, "empty.txt"); code != 422 || !strings.Contains(j["error"].(string), "empty") {
		t.Errorf("an empty file: %d %v", code, j)
	}
	many := map[string]string{}
	var names []string
	for i := 0; i <= davhub.MaxFiles; i++ {
		n := "f" + string(rune('a'+i)) + ".txt"
		many[n], names = "x", append(names, n)
	}
	if code, _ := upload(true, many, names...); code != 413 {
		t.Errorf("more files than a message may carry: %d", code)
	}
	// without a hub there is nothing to read
	mux2 := newRouter(newAuth(st))
	(&mailAPI{a: newAuth(st), hub: nil}).routes(mux2)
	srv2 := httptest.NewServer(mux2)
	defer srv2.Close()
	req, _ := http.NewRequest("GET", srv2.URL+"/phe/mail/file?id=x&part=y", nil)
	req.Header.Set("X-Phe-Auth", signV2(id, key, "GET", req.URL, nil))
	if res, err := http.DefaultClient.Do(req); err != nil || res.StatusCode != 404 {
		t.Errorf("without a hub: %v %v", res, err)
	}
}
