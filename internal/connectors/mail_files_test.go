// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package connectors

import (
	"bytes"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	"net/mail"
	"strings"
	"testing"

	"github.com/phorepoc/cloud-companion/internal/davhub"
)

// A message with files for an outside account's server: the text first, each file an attachment under a safe name.
func TestBuildMessageWithFiles(t *testing.T) {
	data := bytes.Repeat([]byte{0, 1, 2, 250}, 100)
	raw := BuildMessageWith("me@example.org", []string{"you@example.org"}, "Two\r\nBcc: evil@example.org", "Hello\nthere", []davhub.FileData{
		{Name: "report.pdf", Type: "application/pdf", Data: data}, {Name: "../x\u202ey.html", Type: "application/octet-stream", Data: []byte("<b>")}})
	m, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if m.Header.Get("Bcc") != "" || m.Header.Get("Subject") != "Two  Bcc: evil@example.org" {
		t.Errorf("a line break in the subject made a header: %q", m.Header.Get("Subject"))
	}
	mt, params, err := mime.ParseMediaType(m.Header.Get("Content-Type"))
	if err != nil || mt != "multipart/mixed" {
		t.Fatalf("type: %q %v", mt, err)
	}
	mr := multipart.NewReader(m.Body, params["boundary"])
	text, err := mr.NextPart()
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := io.ReadAll(text); string(b) != "Hello\r\nthere" || !strings.HasPrefix(text.Header.Get("Content-Type"), "text/plain") {
		t.Errorf("the text: %q %q", b, text.Header.Get("Content-Type"))
	}
	for _, want := range []struct {
		name string
		data []byte
	}{{"report.pdf", data}, {"xy.html", []byte("<b>")}} {
		p, err := mr.NextPart()
		if err != nil {
			t.Fatal(err)
		}
		disp, dp, _ := mime.ParseMediaType(p.Header.Get("Content-Disposition"))
		b, _ := io.ReadAll(p)
		got, err := base64.StdEncoding.DecodeString(strings.NewReplacer("\r", "", "\n", "").Replace(string(b)))
		if disp != "attachment" || dp["filename"] != want.name || err != nil || !bytes.Equal(got, want.data) {
			t.Errorf("%s: disposition %q name %q, %d bytes, %v", want.name, disp, dp["filename"], len(got), err)
		}
		for _, line := range strings.Split(string(b), "\r\n") {
			if len(line) > 76 {
				t.Errorf("%s: a line of %d characters", want.name, len(line))
			}
		}
	}
	if _, err := mr.NextPart(); err != io.EOF {
		t.Errorf("more parts than the text and the files: %v", err)
	}
	if plain := BuildMessageWith("a@b.c", []string{"d@e.f"}, "s", "body", nil); !bytes.Contains(plain, []byte("text/plain")) || bytes.Contains(plain, []byte("multipart")) {
		t.Error("without files the message is plain text")
	}
}
