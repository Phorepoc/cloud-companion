// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package access

import "strings"

// Who is who a route or a frame is for.
type Who int

const (
	Nobody  Who = iota // not in the table: refused
	Public             // anyone: it shows nothing of the owner's, or asks for a proof of its own that is not a device (a code, a password)
	Token              // whoever holds the address: a link the owner made, or a ticket a device was given (checked again at use)
	Service            // a program of this server, by a shared secret
	Login              // a phone login (LoginKinds)
	Paired             // any paired device: its own things only
	Data               // a paired device whose list allows Kind at Level
	Manager            // a paired device that can manage Cloud Companion
)

// Need is what a route, a frame or an operation needs.
type Need struct {
	Who   Who
	Kind  Kind
	Level Level
	// Or is a second kind (at On) that also opens it, for part of what it serves: the handler looks at which part.
	Or Kind
	// And is a second kind (at On) that it needs as well.
	And Kind
	// OrManage: a device that can manage gets it as well.
	OrManage bool
	// Signed asks for the stronger signature (v2: good once, over the query and the body too).
	Signed bool
	// Others: it reaches other devices, which needs Devices as well. A device always reaches itself.
	Others bool
	// OrKey: an API key of the AI gateway does as well as a device.
	OrKey bool
}

func (n Need) signed() Need { n.Signed = true; return n }
func (n Need) others() Need { n.Others = true; return n }

func (n Need) and(k Kind) Need { n.And = k; return n }
func (n Need) orManage() Need  { n.OrManage = true; return n }

func data(k Kind, l Level) Need { return Need{Who: Data, Kind: k, Level: l} }

// Check says why a device with this list doesn't get what needs n, or nil when it does. Others is not looked at here: it depends
// on the device that is reached (Reach).
func (n Need) Check(l List) *Refusal {
	switch n.Who {
	case Paired:
		return nil
	case Manager:
		return l.CheckManage()
	case Data:
		if n.Or != "" && l.Allows(n.Or, On) || n.OrManage && l.Manage {
			return nil
		}
		if no := l.Check(n.Kind, n.Level); no != nil || n.And == "" {
			return no
		}
		return l.Check(n.And, On)
	}
	return &Refusal{"This is not open to devices."}
}

// Reach says why a device can't reach another one, or nil when it can: itself always, others with Devices.
func (l List) Reach(self, other string) *Refusal {
	if self == other {
		return nil
	}
	return l.Check(Devices, On)
}

var (
	public  = Need{Who: Public}
	token   = Need{Who: Token}
	service = Need{Who: Service}
	login   = Need{Who: Login}
	paired  = Need{Who: Paired}
	manager = Need{Who: Manager, Signed: true}
)

// Routes is what each REST route needs, by the pattern it is registered with.
var Routes = map[string]Need{
	// the app itself, and the ways in
	"/":                        public,
	"/ws":                      public, // the frames: a device proves itself in the first one
	"/passkey/status":          public,
	"/passkey/register/begin":  public, // a code, or a device that can manage
	"/passkey/register/finish": public,
	"/passkey/login/begin":     public,
	"/passkey/login/finish":    public,
	"/passkey/recover":         public,
	"/auth/status":             public,
	"/auth/login":              public,
	"/auth/login/totp":         public,
	"/sms/pair":                public, // a code
	"/phe/oauth/callback":      public, // the state a managing device was given

	// addresses that are their own right
	"/push/":                                         token,
	"GET /s/{token}":                                 token,
	"GET /feeds/index.json":                          token,
	"GET /feeds/opml":                                token,
	"GET /feeds/atom.xml":                            token,
	"GET /feeds/{token}/index.json":                  token,
	"GET /feeds/{token}/opml":                        token,
	"GET /feeds/{token}/atom.xml":                    token,
	"GET /catalogue/{id}/index.json":                 token,
	"GET /catalogue/{id}/{token}/index.json":         token,
	"GET /catalogue/{id}/files/{sha}/{name}":         token,
	"GET /catalogue/{id}/{token}/files/{sha}/{name}": token,
	"GET /phe/files/raw":                             token,
	"GET /phe/photos/img":                            token,
	"/phe/browser/neko/":                             token,
	"/phe/browser/bridge":                            token,
	"/phe/browser/ext":                               service,
	"GET /phe/browser/file/{tok}":                    service,
	"POST /phe/browser/ask":                          service,
	"/dav":                                           login,
	"/dav/":                                          login,
	"/backup":                                        login, // a phone backup's own login, for its own folder
	"/backup/":                                       login,

	// a device's own things, and what is nobody's in particular
	"GET /phe/phone-backups":              paired, // its own; all of them with Manage, the next ones too
	"POST /phe/phone-backups":             paired.signed(),
	"POST /phe/phone-backups/{id}/take":   paired.signed(),
	"POST /phe/phone-backups/{id}/delete": paired.signed(),

	"GET /phe/prefs":          paired, // the keys of a kind go by that kind (Pref)
	"PUT /phe/prefs/{key}":    paired,
	"GET /phe/weather":        paired,
	"GET /phe/weather/places": paired,
	// whether a link's site is on a list of harmful ones
	"GET /phe/linkcheck":        paired,
	"POST /phe/linkcheck/check": paired,
	"PUT /phe/linkcheck":        manager,

	// text messages
	"/sms/sync":          data(SMS, Read), // a phone's own texts, and those that wait for it to send
	"/sms/conversations": data(SMS, Read).signed(),
	"/sms/thread":        data(SMS, Read).signed(),
	"/sms/read":          data(SMS, Change).signed(),
	"/sms/send":          data(SMS, Change).signed(),

	// mail (the messages themselves are frames)
	"GET /phe/mail/file":    data(Mail, Read),
	"POST /phe/mail/upload": data(Mail, Change),

	// files, music, photos
	"GET /phe/files":          data(Files, Read),
	"GET /phe/files/shares":   data(Files, Read),
	"POST /phe/files/ticket":  {Who: Data, Kind: Files, Level: Read, Or: Music}, // with music alone: songs and their covers
	"POST /phe/files/mkdir":   data(Files, Change),
	"POST /phe/files/move":    data(Files, Change),
	"POST /phe/files/delete":  data(Files, Change),
	"POST /phe/files/upload":  data(Files, Change),
	"POST /phe/files/share":   data(Files, Change),
	"POST /phe/files/unshare": data(Files, Change),
	"GET /phe/music":          data(Music, On),
	"GET /phe/music/remote":   data(Music, On),
	"POST /phe/music/cast":    data(Music, On).others(),
	"POST /phe/music/control": data(Music, On).others(),
	"GET /phe/photos":         data(Photos, On),
	"GET /phe/photos/album":   data(Photos, On),
	"GET /phe/photos/albums":  data(Photos, On),
	"GET /phe/photos/folders": data(Photos, On),

	// feeds
	"GET /phe/feeds":       data(Feeds, Read),
	"GET /phe/feeds/state": data(Feeds, Read),
	"GET /phe/feeds/posts/{post}/pictures/{picture}": data(Feeds, Read),
	"POST /phe/feeds":        data(Feeds, Change).signed(),
	"POST /phe/feeds/add":    data(Feeds, Change),
	"POST /phe/feeds/remove": data(Feeds, Change),
	"POST /phe/feeds/mark":   data(Feeds, Change),
	// the daily summary, which an agent writes
	"GET /phe/feeds/summary":       data(Feeds, Read).and(AI).signed(),
	"PUT /phe/feeds/summary":       data(Feeds, Change).and(AI).signed(),
	"POST /phe/feeds/summary/{op}": data(Feeds, Change).and(AI).signed(),

	// the cloud browser, Android, AI
	"/phe/browser/ticket":              data(Browser, On),
	"POST /phe/browser/upload":         data(Browser, On),
	"/phe/android/ticket":              data(Android, On).signed(),
	"GET /phe/ai":                      data(AI, On),
	"GET /phe/ai/v1/models":            {Who: Data, Kind: AI, Level: On, OrKey: true},
	"POST /phe/ai/v1/chat/completions": {Who: Data, Kind: AI, Level: On, OrKey: true},

	// agents
	"GET /phe/agents":                  data(AI, On).signed().orManage(), // to choose what one is; not what is said to it
	"POST /phe/agents":                 manager,
	"DELETE /phe/agents/{id}":          manager,
	"GET /phe/agents/models":           manager,
	"GET /phe/agents/chats":            data(AI, On).signed(),
	"POST /phe/agents/chats":           data(AI, On).signed(),
	"GET /phe/agents/chats/{id}":       data(AI, On).signed(),
	"PUT /phe/agents/chats/{id}":       data(AI, On).signed(),
	"DELETE /phe/agents/chats/{id}":    data(AI, On).signed(),
	"POST /phe/agents/chats/{id}/{op}": data(AI, On).signed(),
	"GET /phe/agents/workspace":        data(AI, On).signed().orManage(), // and the kinds that are in it (internal/agents)
	"PUT /phe/agents/workspace":        manager,
	"POST /phe/agents/workspace/{op}":  data(AI, On).signed(),
	"GET /phe/agents/workspace/chats":  data(AI, On).signed(),

	// the server
	"/passkey/list":                               manager,
	"/passkey/remove":                             manager,
	"/passkey/recovery":                           manager,
	"/auth/settings":                              manager,
	"/auth/password":                              manager,
	"/auth/totp/begin":                            manager,
	"/auth/totp/confirm":                          manager,
	"/auth/totp/remove":                           manager,
	"/phe/pair/code":                              manager,
	"PUT /phe/devices/{id}/access":                manager,
	"POST /phe/photos/folders":                    manager,
	"GET /phe/feeds/share":                        manager,
	"POST /phe/feeds/share":                       manager,
	"/phe/weather/config":                         manager,
	"GET /phe/browser/settings":                   manager,
	"PUT /phe/browser/settings":                   manager,
	"/phe/routing":                                manager,
	"/phe/sip/logins":                             manager,
	"/phe/sip/logins/remove":                      manager,
	"PUT /phe/sip/logins/{name}/access":           manager,
	"/phe/signal/link":                            manager,
	"/phe/telegram/login":                         manager,
	"/phe/telegram/login/password":                manager,
	"/phe/connections":                            manager,
	"/phe/connections/test":                       manager,
	"/phe/connections/sync":                       manager,
	"/phe/connections/remove":                     manager,
	"PUT /phe/connections/{id}/access":            manager,
	"/phe/duplicates":                             manager,
	"/phe/duplicates/dismiss":                     manager,
	"/phe/duplicates/merge":                       manager,
	"/phe/devmerge/preview":                       manager,
	"/phe/devmerge/apply":                         manager,
	"/phe/devmerge/undo":                          manager,
	"/phe/links":                                  manager,
	"/phe/oauth/providers":                        manager,
	"/phe/oauth/start":                            manager,
	"POST /phe/nextcloud/login":                   manager,
	"GET /phe/nextcloud/login":                    manager,
	"/phe/catalogues":                             manager,
	"/phe/catalogues/update":                      manager,
	"/phe/catalogues/remove":                      manager,
	"/phe/catalogue/apps":                         manager,
	"/phe/catalogue/sources":                      manager,
	"/phe/catalogue/sources/update":               manager,
	"/phe/catalogue/sources/remove":               manager,
	"/phe/catalogue/sources/sync":                 manager,
	"/phe/catalogue/sources/mirror":               manager,
	"/phe/catalogue/library":                      manager,
	"/phe/catalogue/library/scan":                 manager,
	"/phe/catalogue/library/publish":              manager,
	"/phe/catalogue/library/edit":                 manager,
	"/phe/catalogue/library/icon":                 manager,
	"/phe/catalogue/library/remove":               manager,
	"/phe/catalogue/release/remove":               manager,
	"/phe/catalogue/upload":                       manager,
	"GET /phe/services/config":                    manager,
	"POST /phe/services/config":                   manager,
	"GET /phe/services":                           manager,
	"POST /phe/services/{endpoint}/{id}/{action}": manager,
	"GET /phe/services/{endpoint}/{id}/logs":      manager,
	"GET /phe/ai/connections":                     manager,
	"POST /phe/ai/connections":                    manager,
	"DELETE /phe/ai/connections/{id}":             manager,
	"POST /phe/ai/connections/{id}/test":          manager,
	"GET /phe/ai/keys":                            manager,
	"POST /phe/ai/keys":                           manager,
	"DELETE /phe/ai/keys/{id}":                    manager,
	"GET /phe/host":                               manager,
	"GET /phe/host/usage":                         manager,
	"GET /phe/host/features":                      manager,
	"GET /phe/host/features/status":               manager,
	"POST /phe/host/features/{id}":                manager,
	"DELETE /phe/host/features/{id}":              manager,
	"GET /phe/host/backup":                        manager,
	"PUT /phe/host/backup":                        manager,
	"POST /phe/host/backup/run":                   manager,
	"GET /phe/host/backup/snapshots":              manager,
	"GET /phe/host/backup/usb":                    manager,
	"GET /phe/host/ssh":                           manager,
	"PUT /phe/host/ssh":                           manager,
	"GET /phe/host/settings":                      manager,
	"PUT /phe/host/settings":                      manager,
	"GET /phe/host/system":                        manager,
	"GET /phe/host/tailscale":                     manager,
	"POST /phe/host/tailscale/connect":            manager,
	"PUT /phe/host/tailscale/name":                manager,
	"POST /phe/host/tailscale/disconnect":         manager,
	"GET /phe/host/update":                        manager,
	"PUT /phe/host/update":                        manager,
	"POST /phe/host/update":                       manager,
	"POST /phe/host/update/check":                 manager,
	"GET /phe/host/jobs":                          manager,
	"GET /phe/host/jobs/{id}":                     manager,
}

// Frames is what each frame a device sends needs. Those with operations of their own ("hub", "chat") are in the tables after it.
var Frames = map[string]Need{
	// the connection itself, and the device's own settings and answers
	"ping": paired, "beat": paired, "settings": paired, "node": paired, "cmdres": paired,
	"apppush": paired, "apppushack": paired, // other apps' messages for this phone, which the server can't read

	"devices": {Who: Manager}, "revoke": {Who: Manager},

	// itself, and the others with Devices; a tab is of the cloud browser as well (the handler)
	"nodes": paired.others(), "sessions": paired.others(), "remote": paired.others(), "cmd": paired.others(),

	"sms":        data(SMS, Read), // a phone's own texts, and those that wait for it to send
	"smshistory": data(SMS, Read),

	"open": data(Browser, On), "navigate": data(Browser, On), "input": data(Browser, On), "zoom": data(Browser, On),
	"viewport": data(Browser, On), "tab": data(Browser, On), "dialogreply": data(Browser, On),
}

// HubOps is what each operation of the "hub" frame needs.
var HubOps = map[string]Need{
	"contacts.list": data(Contacts, Read), "contacts.save": data(Contacts, Change), "contacts.delete": data(Contacts, Change),
	"events.list": data(Calendar, Read), "events.save": data(Calendar, Change), "events.delete": data(Calendar, Change),
	"mail.folders": data(Mail, Read), "mail.list": data(Mail, Read), "mail.unread": data(Mail, Read), "mail.read": data(Mail, Read),
	"mail.accounts": data(Mail, Read),
	"mail.mark":     data(Mail, Change), "mail.move": data(Mail, Change), "mail.delete": data(Mail, Change), "mail.send": data(Mail, Change),
	"apppw.list": {Who: Manager}, "apppw.add": {Who: Manager}, "apppw.revoke": {Who: Manager},
}

// ChatOps is what each operation of the "chat" frame needs, on a connection of the chat networks. ChatOp is what to ask.
var ChatOps = map[string]Need{
	"list": data(Chat, Read), "thread": data(Chat, Read), "conns": data(Chat, Read),
	"read": data(Chat, Change), "send": data(Chat, Change),
}

// ConnKind is the kind of what goes over a chat connection: text messages go out through the owner's phones.
func ConnKind(conn string) Kind {
	if conn == "sms" {
		return SMS
	}
	return Chat
}

// ChatOp is what an operation of the "chat" frame needs on a connection.
func ChatOp(op, conn string) Need {
	n := ChatOps[op]
	if n.Who == Data {
		n.Kind = ConnKind(conn)
	}
	return n
}

// Topics is what a device needs to hear of an event. An event whose topic isn't here is sent to nobody. "nodes" also goes to the
// device it is about.
var Topics = map[string]Need{
	"sms": data(SMS, Read), "chat": data(Chat, Read), "mail": data(Mail, Read), "contacts": data(Contacts, Read),
	"calendar": data(Calendar, Read), "feeds": data(Feeds, Read), "nodes": data(Devices, On),
	"sms.send":   data(SMS, Read), // texts that wait for this phone to send
	"media.play": data(Music, On),
	"agents":     data(AI, On),
}

// Caps is what a command run on another device needs, besides Devices: from the one that asks (From) and from the one that runs it
// (At). Commands that aren't here are the devices' own business (ring, show a notification).
var Caps = map[string]struct{ From, At Need }{
	"sms.send":   {data(SMS, Change), data(SMS, Read)},
	"media.play": {data(Music, On), data(Music, On)},
}

// Cap is Caps for any command: one named after a kind ("contacts.save", "files.list") needs that kind on both ends.
func Cap(name string) (from, at Need) {
	if c, ok := Caps[name]; ok {
		return c.From, c.At
	}
	top, _, _ := strings.Cut(name, ".")
	if ls := Kind(top).Levels(); ls != nil {
		n := data(Kind(top), ls[len(ls)-1])
		return n, n
	}
	return paired, paired
}

// Pref is the kind a key of the web app's own state belongs to ("feeds.read"), or "" for the desktop's.
func Pref(key string) Kind {
	top, _, _ := strings.Cut(key, ".")
	if Kind(top).Levels() != nil {
		return Kind(top)
	}
	return ""
}
