// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// The files of mail messages (the messages themselves go over the websocket: internal/server/hub.go). For any paired device,
// as the mail is the owner's.
//
//	GET  /phe/mail/file?id=<message>&part=<file>  -> the file, always as a download: never a type a browser shows in place
//	POST /phe/mail/upload  multipart, parts "file" -> {files: [{id, name, size}]}: ids for mail.send's files, kept two hours
//
// The rules are internal/davhub/mailfiles.go's.

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/phorepoc/cloud-companion/internal/davhub"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

type mailAPI struct {
	a   *auth
	hub *davhub.Client
}

func (m *mailAPI) dev(w http.ResponseWriter, r *http.Request) bool {
	if _, _, ok := m.a.signedDevice(r); !ok {
		bad(w, 403, "pair this device first")
		return false
	}
	if m.hub == nil {
		bad(w, 404, "the hub is not set up on this server")
		return false
	}
	return true
}

func (m *mailAPI) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /phe/mail/file", func(w http.ResponseWriter, r *http.Request) {
		if !m.dev(w, r) {
			return
		}
		q := r.URL.Query()
		name, size, body, err := m.hub.MailFile(q.Get("id"), q.Get("part"))
		if err != nil {
			bad(w, 404, err.Error())
			return
		}
		defer body.Close()
		h := w.Header()
		// whatever the file is and whatever its sender called it, a browser saves it and shows nothing of it in this site's name
		h.Set("Content-Type", "application/octet-stream")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Disposition", "attachment; filename*=UTF-8''"+url.PathEscape(name))
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
		h.Set("Cache-Control", "no-store")
		if size > 0 {
			h.Set("Content-Length", strconv.FormatInt(size, 10))
		}
		io.Copy(w, io.LimitReader(body, davhub.MaxFile))
	})
	mux.HandleFunc("POST /phe/mail/upload", func(w http.ResponseWriter, r *http.Request) {
		if !m.dev(w, r) {
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, davhub.MaxFilesTotal+1<<20)
		mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if mt != "multipart/form-data" {
			bad(w, 400, "send the files as a form")
			return
		}
		mr, err := r.MultipartReader()
		if err != nil {
			bad(w, 400, "send the files as a form")
			return
		}
		saved := []proto.MailFile{}
		for {
			part, err := mr.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				var tooBig *http.MaxBytesError
				if errors.As(err, &tooBig) {
					bad(w, 413, "The files are too large to send together: up to "+strconv.Itoa(davhub.MaxFilesTotal>>20)+" MB in all.")
				} else {
					bad(w, 400, "The upload was interrupted. Try again.")
				}
				return
			}
			if part.FormName() != "file" || part.FileName() == "" {
				part.Close()
				continue
			}
			if len(saved) >= davhub.MaxFiles {
				part.Close()
				bad(w, 413, "A message can carry up to "+strconv.Itoa(davhub.MaxFiles)+" files.")
				return
			}
			f, err := m.hub.MailUpload(part.FileName(), part)
			part.Close()
			if err != nil {
				msg := err.Error()
				bad(w, 422, strings.ToUpper(msg[:1])+msg[1:]+".")
				return
			}
			saved = append(saved, f)
		}
		reply(w, 200, map[string]any{"files": saved})
	})
}
