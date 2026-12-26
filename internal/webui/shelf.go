// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/agents"
	"github.com/phorepoc/cloud-companion/internal/chat"
	"github.com/phorepoc/cloud-companion/internal/davhub"
	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/proto"
	"github.com/phorepoc/cloud-companion/internal/remote"
	"github.com/phorepoc/cloud-companion/internal/store"
)

// shelf reads the things that are in the AI workspace (docs/agents.md) where they are: the calendar, mail, Files with the folders of
// other services, feeds, and the chats of the connected networks and the text messages. Who may read what is the engine's to know
// (internal/agents, sight.go). The owner's own phone lines are not among them, and nothing here writes.
type shelf struct {
	st    *store.Store
	hub   *davhub.Client
	chat  *chat.Hub
	feeds *feedsAPI
	files *filesAPI
}

const (
	shelfFile  = 256 << 10 // bytes of a file that are read
	shelfLines = 100       // messages of a chat
	shelfChats = 30        // chats to choose from
)

var (
	errNoText  = errors.New("It has no text that can be read: only files of plain text can be put in.")
	errNoHub   = errors.New("Mail and calendar are not set up on this server.")
	errFolder  = errors.New("A folder can't be put in. Take the files.")
	notInChats = []string{"sms", "sip", "agent"} // text messages are had from their own table
)

func (s *shelf) Name(ctx context.Context, i store.WorkspaceItem) (name, source string, err error) {
	switch i.Kind {
	case "event":
		e, err := s.Event(ctx, i.Ref)
		return cmpText(e.Title, "Event"), "Calendar", err
	case "mail":
		m, err := s.mail(i.Ref)
		if err != nil {
			return "", "", err
		}
		return cmpText(m.Subject, "No subject"), "Mail, " + cmpText(m.From, m.FromAddr), nil
	case "file":
		_, name, source, err := s.file(ctx, i.Ref)
		return name, source, err
	case "post":
		p, err := s.post(ctx, i.Ref)
		return cmpText(p.Title, "Post"), cmpText(p.Feed, "Feeds"), err
	case "chat":
		c, label, err := s.conv(i.Ref)
		return cmpText(c.PeerName, c.Peer), label, err
	}
	return "", "", agents.ErrGone
}

func (s *shelf) Text(ctx context.Context, i store.WorkspaceItem, zone *time.Location) (string, error) {
	switch i.Kind {
	case "mail":
		m, err := s.mail(i.Ref)
		if err != nil {
			return "", err
		}
		l := []string{"Subject: " + m.Subject, "From: " + strings.TrimSpace(m.From+" "+m.FromAddr)}
		if len(m.To) > 0 {
			l = append(l, "To: "+strings.Join(m.To, ", "))
		}
		if len(m.Cc) > 0 {
			l = append(l, "Cc: "+strings.Join(m.Cc, ", "))
		}
		if t, err := time.Parse(time.RFC3339, m.Date); err == nil {
			l = append(l, "Date: "+t.In(zone).Format("Mon 2 Jan 2006, 15:04"))
		}
		for _, f := range m.Files {
			l = append(l, "Attached, and not given here: "+f.Name)
		}
		return strings.Join(l, "\n") + "\n\n" + m.Text, nil
	case "file":
		text, _, _, err := s.file(ctx, i.Ref)
		return text, err
	case "post":
		p, err := s.post(ctx, i.Ref)
		if err != nil {
			return "", err
		}
		body := davhub.PlainText(p.HTML)
		if body == "" {
			body = davhub.PlainText(p.Summary)
		}
		return p.Title + "\n" + p.Feed + ", " + p.Published.In(zone).Format("Mon 2 Jan 2006, 15:04") + "\n" + p.Link + "\n\n" + body, nil
	case "chat":
		c, _, err := s.conv(i.Ref)
		if err != nil {
			return "", err
		}
		// the newest first: when only the beginning is given, it is that
		var ls []store.ChatLine
		if c.Conn == smsConn {
			for _, m := range s.st.SMSThread(c.Peer, shelfLines) {
				ls = append(ls, store.ChatLine{Dir: m.Dir, Body: m.Body, TS: m.TS, PeerName: m.Number})
			}
		} else {
			ls = s.st.ChatBefore(c.Conn, c.Peer, 0, shelfLines)
		}
		slices.Reverse(ls)
		var b strings.Builder
		b.WriteString("The newest message is first.\n")
		for _, l := range ls {
			who := "The user"
			if l.Dir == "in" {
				who = cmpText(l.PeerName, c.Peer)
			}
			fmt.Fprintf(&b, "\n%s, %s: %s\n", who, time.Unix(l.TS, 0).In(zone).Format("Mon 2 Jan 2006, 15:04"), l.Body)
		}
		return b.String(), nil
	}
	return "", agents.ErrGone
}

func cmpText(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func (s *shelf) Event(_ context.Context, href string) (proto.Event, error) {
	if s.hub == nil {
		return proto.Event{}, errNoHub
	}
	e, err := s.hub.Event(href)
	return e, hubSays(err)
}

func (s *shelf) Events(_ context.Context, from, to time.Time) ([]proto.Event, error) {
	if s.hub == nil {
		return nil, errNoHub
	}
	l, err := s.hub.Events(from.UTC().Format(time.DateOnly), to.UTC().AddDate(0, 0, 1).Format(time.DateOnly))
	return l, hubSays(err)
}

func (s *shelf) mail(id string) (*proto.MailBody, error) {
	if s.hub == nil {
		return nil, errNoHub
	}
	m, err := s.hub.MailRead(id)
	return m, hubSays(err)
}

// hubSays is a failure of the hub in words for the owner.
func hubSays(err error) error {
	switch {
	case err == nil:
		return nil
	case davhub.Code(err) == davhub.Away:
		return errors.New("Mail and calendar can't be reached right now.")
	case davhub.Code(err) == davhub.Gone, errors.Is(err, davhub.ErrNoMessage):
		return agents.ErrGone
	}
	return errors.New("It can't be read right now.")
}

func (s *shelf) post(ctx context.Context, id string) (feeds.Post, error) {
	for _, p := range s.feeds.f.All(ctx, s.feeds.list()).Posts {
		if p.ID == id {
			return p, nil
		}
	}
	return feeds.Post{}, errors.New("Its feed does not have it any more.")
}

// shelfChat is a chat that can be put in.
type shelfChat struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Source string `json:"source"`
	LastTS int64  `json:"last_ts"`
}

// smsConn stands for the text messages in a chat's ref. They are named by their number: the names are in the contacts, which are
// another kind.
const smsConn = "sms"

// Chats are the newest conversations that a device with this list may read: text messages, and the chats of the connected networks.
func (s *shelf) Chats(l access.List) []shelfChat {
	out := []shelfChat{}
	if l.Allows(access.Chat, access.Read) {
		for _, c := range s.st.ChatConvs(notInChats...) {
			out = append(out, shelfChat{c.Conn + " " + c.Peer, cmpText(c.PeerName, c.Peer), s.network(c.Conn), c.LastTS})
		}
	}
	if l.Allows(access.SMS, access.Read) {
		for _, c := range s.st.SMSConversations() {
			out = append(out, shelfChat{smsConn + " " + c.Key, c.Number, s.network(smsConn), c.LastTS})
		}
	}
	slices.SortStableFunc(out, func(a, b shelfChat) int { return cmp.Compare(b.LastTS, a.LastTS) })
	return out[:min(len(out), shelfChats)]
}

// network is what a connection is called.
func (s *shelf) network(conn string) string {
	if conn == smsConn {
		return "Text messages"
	}
	if s.chat != nil {
		for _, n := range s.chat.Conns() {
			if n.ID == conn {
				return n.Label
			}
		}
	}
	return "Chats"
}

// conv is a chat by its ref: the connection and the address, with a space between.
func (s *shelf) conv(ref string) (store.ChatConv, string, error) {
	conn, peer, _ := strings.Cut(ref, " ")
	if conn == smsConn {
		for _, c := range s.st.SMSConversations() {
			if c.Key == peer {
				return store.ChatConv{Conn: conn, Peer: peer, PeerName: c.Number}, s.network(conn), nil
			}
		}
	}
	for _, c := range s.st.ChatConvs(notInChats...) {
		if c.Conn == conn && c.Peer == peer {
			return c, s.network(conn), nil
		}
	}
	return store.ChatConv{}, "", agents.ErrGone
}

// file reads the beginning of a file of Files, or of a folder of another service there.
func (s *shelf) file(ctx context.Context, path string) (text, name, source string, err error) {
	var b []byte
	var more bool
	if id, rest, ok := remotePath(path); ok {
		src, err := s.files.source(ctx, id)
		if errors.Is(err, remote.ErrNotFound) {
			return "", "", "", agents.ErrGone
		} else if err != nil {
			return "", "", "", errors.New("Its service can't be reached right now.")
		}
		e, err := src.Stat(ctx, rest)
		switch {
		case errors.Is(err, remote.ErrNotFound):
			return "", "", "", agents.ErrGone
		case err != nil:
			return "", "", "", errors.New("Its service can't be reached right now.")
		case e.Dir:
			return "", "", "", errFolder
		}
		r, _ := http.NewRequestWithContext(ctx, "GET", "/", nil)
		r.Header.Set("Range", "bytes=0-"+strconv.Itoa(shelfFile-1))
		w := &firstBytes{h: http.Header{}}
		if e.Size > 0 { // an empty file has no such range
			src.Serve(w, r, rest)
		}
		if w.code >= 300 {
			return "", "", "", errors.New("Its service can't be reached right now.")
		}
		b, name, more = w.b.Bytes(), e.Name, e.Size > shelfFile
		source = "Files"
		for _, a := range s.files.mounts() {
			if a.ID == id {
				source = a.Name
			}
		}
	} else {
		e, err := s.files.fs.Stat(path)
		if err != nil {
			return "", "", "", agents.ErrGone
		}
		if e.Dir {
			return "", "", "", errFolder
		}
		f, e, err := s.files.fs.Open(path)
		if err != nil {
			return "", "", "", agents.ErrGone
		}
		defer f.Close()
		if b, err = io.ReadAll(io.LimitReader(f, shelfFile)); err != nil {
			return "", "", "", agents.ErrGone
		}
		name, source, more = e.Name, "Files", e.Size > shelfFile
	}
	if more { // the last character may be cut in the middle
		for n := 0; n < utf8.UTFMax && !utf8.Valid(b); n++ {
			b = b[:len(b)-1]
		}
	}
	b = bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))
	if len(bytes.TrimSpace(b)) == 0 || bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
		return "", name, source, errNoText
	}
	text = string(b)
	if more {
		text += "\n\n(The file goes on. Only its first 256 KB can be read here.)"
	}
	return text, name, source, nil
}

// firstBytes keeps the beginning of an answer.
type firstBytes struct {
	h    http.Header
	code int
	b    bytes.Buffer
}

func (w *firstBytes) Header() http.Header  { return w.h }
func (w *firstBytes) WriteHeader(code int) { w.code = code }
func (w *firstBytes) Write(p []byte) (int, error) {
	if room := shelfFile - w.b.Len(); len(p) > room {
		w.b.Write(p[:room])
		return room, io.ErrShortWrite // the rest is not wanted
	}
	return w.b.Write(p)
}
