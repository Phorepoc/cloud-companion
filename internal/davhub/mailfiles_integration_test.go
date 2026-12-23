// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

//go:build integration

package davhub

// A message's files and pictures against a REAL hub (Stalwart). Needs the hub's environment (PHECLOUD_HUB_URL, _OWNER, _TOKEN).
// Run it like web/test/hubtest-run.sh runs the connectors' test: a golang container on the throwaway hub's network, with
// -tags integration,goolm -run TestRealHubMailFiles ./internal/davhub

import (
	"context"
	"encoding/base64"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/mailpics"
)

const tinyPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="

func TestRealHubMailFiles(t *testing.T) {
	c := FromEnv()
	if c == nil {
		t.Skip("no hub in the environment")
	}
	stamp := time.Now().Format("150405.000")
	// a message as it comes from outside: a picture of its own, one from outside, an attachment whose name and type are a trap
	raw := strings.ReplaceAll(`From: Festival <news@festival.example>
To: `+c.Owner+`
Subject: Programme `+stamp+`
Message-ID: <fest-`+stamp+`@festival.example>
Date: `+time.Now().Format(time.RFC1123Z)+`
MIME-Version: 1.0
Content-Type: multipart/mixed; boundary=mix

--mix
Content-Type: multipart/related; boundary=rel

--rel
Content-Type: text/html; charset=utf-8

<html><body><p>The programme is out.</p><img src="cid:banner@festival" alt="Festival banner" onerror="alert(1)"><img src="http://192.168.200.201/inside.png"><img src="http://203.0.113.7/outside.png"><script>alert(1)</script></body></html>
--rel
Content-Type: image/png; name=banner.png
Content-ID: <banner@festival>
Content-Disposition: inline; filename=banner.png
Content-Transfer-Encoding: base64

`+tinyPNG+`
--rel--
--mix
Content-Type: image/jpeg; name="=?UTF-8?B?Li4vLi4vZXRjL2hvbGlkYXnigK5ncGouaHRtbA==?="
Content-Disposition: attachment; filename="=?UTF-8?B?Li4vLi4vZXRjL2hvbGlkYXnigK5ncGouaHRtbA==?="
Content-Transfer-Encoding: base64

`+base64.StdEncoding.EncodeToString([]byte("<html><script>alert(1)</script></html>"))+`
--mix
Content-Type: text/plain; name=programme.txt
Content-Disposition: attachment; filename=programme.txt

Friday: boats.
--mix--
`, "\n", "\r\n")
	folder, err := c.MailFolderID("Inbox")
	if err != nil {
		t.Fatal(err)
	}
	id, err := c.MailImport(folder, []byte(raw), true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	defer c.MailDelete(id)
	defer c.MailDelete(id)

	m, err := c.MailRead(id)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("files %+v pics %d", m.Files, m.Pics)
	if len(m.Files) != 2 || m.Files[0].Name != "holidaygpj.html" || m.Files[1].Name != "programme.txt" || m.Pics != 3 || strings.Contains(m.Safe, "<img") {
		t.Fatalf("read: files %+v pics %d\n%s", m.Files, m.Pics, m.Safe)
	}
	name, size, r, err := c.MailFile(id, m.Files[1].ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(r)
	r.Close()
	if name != "programme.txt" || strings.TrimSpace(string(b)) != "Friday: boats." || size <= 0 {
		t.Errorf("the file: %q %d %q", name, size, b)
	}
	if _, _, r, err := c.MailFile(id, "nothing"); err == nil {
		r.Close()
		t.Error("a part that is not there was opened")
	}
	p, err := c.MailReadPictures(context.Background(), id, mailpics.NewFetcher())
	if err != nil || !p.PicsIn || p.PicsLeft != 2 || strings.Count(p.Safe, "<img") != 1 || !strings.Contains(p.Safe, `src="data:image/png;base64,`) {
		t.Fatalf("pictures: in %v left %d %v\n%s", p.PicsIn, p.PicsLeft, err, p.Safe)
	}
	for _, bad := range []string{"script", "onerror", "192.168", "203.0.113", "cid:"} {
		if strings.Contains(p.Safe, bad) {
			t.Errorf("the view with pictures has %q", bad)
		}
	}

	// send: an upload and a forwarded file, to the owner's own address
	up, err := c.MailUpload("../notes\u202e.txt", strings.NewReader("line one\n"))
	if err != nil || up.Name != "notes.txt" {
		t.Fatalf("upload: %+v %v", up, err)
	}
	attach, err := c.MailAttachments([]string{up.ID}, id, []string{m.Files[1].ID})
	if err != nil {
		t.Fatal(err)
	}
	subject := "With files " + stamp
	if err := c.MailSendWith(c.Owner, subject, "See attached.", "", "", attach); err != nil {
		t.Fatal(err)
	}
	var got string
	for i := 0; i < 40 && got == ""; i++ {
		time.Sleep(500 * time.Millisecond)
		list, _, _ := c.MailList(folder, 0, subject)
		for _, it := range list {
			if it.Subject == subject {
				got = it.ID
			}
		}
	}
	if got == "" {
		t.Fatal("the message with files did not arrive")
	}
	defer c.MailDelete(got)
	defer c.MailDelete(got)
	in, err := c.MailRead(got)
	if err != nil || len(in.Files) != 2 || in.Files[0].Name != "notes.txt" || in.Files[1].Name != "programme.txt" || !in.Attach {
		t.Fatalf("arrived: %+v attach %v %v", in.Files, in.Attach, err)
	}
	_, _, r, err = c.MailFile(got, in.Files[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	b, _ = io.ReadAll(r)
	r.Close()
	if string(b) != "line one\n" {
		t.Errorf("the uploaded file arrived as %q", b)
	}
}
