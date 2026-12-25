// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package server

import (
	"context"
	"errors"
	"os"
	"strings"

	"github.com/phorepoc/cloud-companion/internal/davhub"
	"github.com/phorepoc/cloud-companion/internal/mailpics"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

// pictures gets the remote pictures of a message its reader asked to see (the rules are internal/mailpics').
var pictures = mailpics.NewFetcher()

// hubRequest answers one contacts/calendar request from the signed-in device. The owner of the hub is the person using the
// device, so any paired device may use it; the hub account's credentials never leave the server.
func (s *session) hubRequest(raw []byte) error {
	var h proto.Hub
	if err := proto.Decode(raw, &h); err != nil {
		return err
	}
	res := proto.HubRes{T: proto.THubRes, ID: h.ID}
	fail := func(err error) error {
		s.log.Warn("hub request failed", "op", h.Op, "err", err)
		res.Err, res.Code = err.Error(), davhub.Code(err)
		return s.c.send(res)
	}
	hub := s.srv.Hub
	if hub == nil {
		return fail(errors.New("the hub is not set up on this server"))
	}
	var err error
	switch h.Op {
	case "contacts.list":
		res.Contacts, err = hub.Contacts()
	case "contacts.save":
		if h.Contact == nil {
			return fail(errors.New("no contact"))
		}
		var c proto.Contact
		if c, err = hub.SaveContact(*h.Contact); err == nil {
			res.Contact = &c
		}
	case "contacts.delete":
		err = hub.Delete("card", h.Href, h.ETag)
	case "events.list":
		res.Events, err = hub.Events(h.From, h.To)
	case "events.save":
		if h.Event == nil {
			return fail(errors.New("no event"))
		}
		var e proto.Event
		if e, err = hub.SaveEvent(*h.Event); err == nil {
			res.Event = &e
		}
	case "events.delete":
		err = hub.Delete("cal", h.Href, h.ETag)
	case "apppw.list", "apppw.add", "apppw.revoke":
		if !s.admin {
			return fail(errors.New("only an admin device can manage app passwords"))
		}
		res.Owner, res.Domain = hub.Owner, os.Getenv("PHECLOUD_HUB_DOMAIN")
		switch h.Op {
		case "apppw.list":
			res.AppPws, err = hub.AppPasswords()
		case "apppw.add":
			var id, secret string
			if id, secret, err = hub.AddAppPassword(h.Name, h.Days); err == nil {
				res.Secret = secret
				res.AppPws = []proto.AppPw{{ID: id, Name: h.Name}}
			}
		case "apppw.revoke":
			err = hub.RevokeAppPassword(h.ID2)
		}
	case "mail.folders":
		res.Folders, err = hub.MailFolders()
	case "mail.list":
		res.Mails, res.Total, err = hub.MailList(h.Folder, h.Pos, h.Search)
	case "mail.unread":
		res.Mails, err = hub.MailUnread(MailNews)
	case "mail.read":
		if h.Pics { // asked for, for this message, this once
			res.Mail, err = hub.MailReadPictures(context.Background(), h.ID2, pictures)
		} else {
			res.Mail, err = hub.MailRead(h.ID2)
		}
	case "mail.mark":
		err = hub.MailMark(h.ID2, h.Flag == "read")
	case "mail.move":
		err = hub.MailMove(h.ID2, h.Role)
	case "mail.delete":
		err = hub.MailDelete(h.ID2)
	case "mail.accounts":
		if s.srv.Sender != nil {
			res.Accounts = s.srv.Sender.MailAccounts()
		}
	case "mail.send":
		var attach []davhub.Attach
		if attach, err = hub.MailAttachments(h.Files, h.FwdID, h.FwdParts); err != nil {
			break
		}
		if h.Account != "" { // through an outside account: its SMTP server, the copy in its Sent; no hub-domain restriction applies
			if s.srv.Sender == nil {
				return fail(errors.New("no mail account is connected"))
			}
			var to []string
			for _, r := range strings.Split(h.Rcpt, ",") {
				if r = strings.TrimSpace(r); r != "" {
					to = append(to, r)
				}
			}
			if len(attach) == 0 {
				err = s.srv.Sender.SendAs(h.Account, to, h.Subject, h.Body)
				break
			}
			with, can := s.srv.Sender.(interface {
				SendAsWith(account string, to []string, subject, body string, files []davhub.FileData) error
			})
			if !can {
				err = errors.New("this account cannot send files")
				break
			}
			var data []davhub.FileData
			if data, err = hub.MailFileData(attach); err == nil {
				err = with.SendAsWith(h.Account, to, h.Subject, h.Body, data)
			}
			break
		}
		err = hub.MailSendWith(h.Rcpt, h.Subject, h.Body, h.HTMLBody, h.ReplyTo, attach)
	default:
		err = errors.New("unknown hub operation")
	}
	if err != nil {
		return fail(err)
	}
	res.OK = true
	if err := s.c.send(res); err != nil {
		return err
	}
	// the other devices that keep the address book or the calendar in step (a phone) fetch the change now
	switch h.Op {
	case "contacts.save", "contacts.delete":
		s.srv.publishExcept(s, "contacts", "changed", nil)
	case "events.save", "events.delete":
		s.srv.publishExcept(s, "calendar", "changed", nil)
	case "mail.mark", "mail.move", "mail.delete":
		s.srv.mailLook() // read here: the other devices take their notification away now
	}
	return nil
}
