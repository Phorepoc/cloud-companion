// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package davhub

import (
	"strings"
	"testing"
	"time"
)

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"report.pdf":                      "report.pdf",
		"../../etc/passwd":                "passwd",
		`C:\Users\me\..\secret.txt`:       "secret.txt",
		"/abs/path/":                      "attachment",
		"":                                "attachment",
		"...":                             "attachment",
		".bashrc":                         "bashrc",
		"..hidden.":                       "hidden",
		"holiday\u202egpj.exe":            "holidaygpj.exe", // a direction change would show it as holidayexe.jpg
		"a\u200bb\u2066c\u2069.txt":       "abc.txt",
		"line\r\nbreak\x00\x1b[31m.txt":   "line break[31m.txt",
		`who?<is>:"this"|*.txt`:           "who__is___this___.txt",
		"  spaced   out  .txt ":           "spaced out .txt",
		"tab\there.txt":                   "tab here.txt",
		"Ünïcödé résumé.pdf":              "Ünïcödé résumé.pdf",
		"写真.jpg":                          "写真.jpg",
		strings.Repeat("a", 300) + ".pdf": strings.Repeat("a", 116) + ".pdf",
		strings.Repeat("b", 300):          strings.Repeat("b", 120),
		"x." + strings.Repeat("e", 200):   ("x." + strings.Repeat("e", 200))[:120],
		"dots.in.the.middle.tar.gz":       "dots.in.the.middle.tar.gz",
		"a/b\\c/..\\../final name.docx":   "final name.docx",
		"\xff\xfebroken-utf8.txt":         "broken-utf8.txt",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTypeByNameNeverTakesTheSendersWord(t *testing.T) {
	for name, want := range map[string]string{"a.pdf": "application/pdf", "A.PNG": "image/png", "notes.txt": "text/plain", "noending": "application/octet-stream", "odd.zzzz": "application/octet-stream"} {
		if got := typeByName(name); got != want {
			t.Errorf("typeByName(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestSealedUploads(t *testing.T) {
	now := time.Now()
	a := Attach{BlobID: "blob7", Name: "report.pdf", Size: 1234}
	token := seal(a, now.Add(time.Hour))
	if got, err := unseal(token, now); err != nil || got != a {
		t.Fatalf("a fresh note: %+v %v", got, err)
	}
	if _, err := unseal(token, now.Add(2*time.Hour)); err == nil {
		t.Error("a note past its time was taken")
	}
	body, sig, _ := strings.Cut(token, ".")
	other, _, _ := strings.Cut(seal(Attach{BlobID: "someone-elses-blob", Name: "x", Size: 1}, now.Add(time.Hour)), ".")
	for why, bad := range map[string]string{"another note's body under this signature": other + "." + sig, "no signature": body, "an empty signature": body + ".",
		"a changed signature": body + "." + sig[:len(sig)-2] + "AA", "nothing": "", "a bare blob id": "blob7", "not base64": "!!!.!!!"} {
		if _, err := unseal(bad, now); err == nil {
			t.Errorf("%s was taken", why)
		}
	}
}
