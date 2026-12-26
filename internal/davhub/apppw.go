// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package davhub

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/proto"
)

// App passwords are the owner account's own, one per mail, contacts or calendar app. What each may do is kept and enforced by the
// hub's server (Stalwart), on every protocol it speaks: a password with a limit holds only the permissions listed here and no
// other one, so it can neither make another password nor reach what a later version adds.

// AppKinds are the kinds an app password can reach.
var AppKinds = []access.Kind{access.Mail, access.Contacts, access.Calendar}

// words are the permissions with a common start: words("imap", "Fetch List") is imapFetch and imapList.
func words(prefix, names string) []string {
	out := strings.Fields(names)
	for i := range out {
		out[i] = prefix + out[i]
	}
	return out
}

func join(ls ...[]string) []string { return slices.Concat(ls...) }

var (
	appAlways = []string{"authenticate", "authenticateWithAlias"}
	davAlways = join(words("dav", "SyncCollection ExpandProperty PrincipalList PrincipalMatch PrincipalSearch PrincipalSearchPropSet"),
		words("jmapPrincipal", "Get Query Changes QueryChanges"))

	appRead = map[access.Kind][]string{
		access.Mail: join(
			words("imap", "Authenticate Capability Id Enable Namespace List Lsub Status Select Examine Fetch Search Sort Thread Idle MyRights"),
			words("pop3", "Authenticate List Uidl Stat Retr"),
			words("jmapEmail", "Get Changes Query QueryChanges Parse"), words("jmapMailbox", "Get Changes Query QueryChanges"),
			words("jmapThread", "Get Changes"), []string{"jmapSearchSnippetGet"}, words("jmapBlob", "Get Lookup"), words("jmapIdentity", "Get Changes")),
		access.Contacts: join(davAlways,
			words("davCard", "PropFind Get Query MultiGet"),
			words("jmapAddressBook", "Get Changes"), words("jmapContactCard", "Get Changes Query QueryChanges Parse")),
		access.Calendar: join(davAlways,
			words("davCal", "PropFind Get Query MultiGet FreeBusyQuery"),
			words("jmapCalendar", "Get Changes"), words("jmapCalendarEvent", "Get Changes Query QueryChanges Parse"),
			words("jmapParticipantIdentity", "Get Changes")),
	}
	appChange = map[access.Kind][]string{
		access.Mail: join([]string{"emailSend"},
			words("imap", "Store Append Copy Move Create Delete Rename Expunge Subscribe"), []string{"pop3Dele"},
			words("jmapEmail", "Create Update Destroy Copy Import"), words("jmapMailbox", "Create Update Destroy"),
			words("jmapEmailSubmission", "Get Changes Query QueryChanges Create Update Destroy"), words("jmapBlob", "Copy Upload"),
			words("jmapIdentity", "Create Update Destroy"), words("jmapVacationResponse", "Get Create Update Destroy"),
			words("jmapSieveScript", "Get Query Validate Create Update Destroy"),
			words("sieve", "Authenticate ListScripts SetActive GetScript PutScript DeleteScript RenameScript CheckScript HaveSpace")),
		access.Contacts: join(
			words("davCard", "PropPatch MkCol Delete Put Copy Move Lock"),
			words("jmapAddressBook", "Create Update Destroy"), words("jmapContactCard", "Create Update Destroy Copy"), words("jmapBlob", "Get Upload")),
		access.Calendar: join([]string{"calendarSchedulingSend", "calendarSchedulingReceive"},
			words("davCal", "PropPatch MkCol Delete Put Copy Move Lock"),
			words("jmapCalendar", "Create Update Destroy"), words("jmapCalendarEvent", "Create Update Destroy Copy"),
			words("jmapParticipantIdentity", "Create Update Destroy"), words("jmapBlob", "Get Upload")),
	}
	// what tells the level of a password that is there: the permission each level turns on
	appMark = map[access.Kind][2]string{
		access.Mail: {"imapFetch", "imapStore"}, access.Contacts: {"davCardGet", "davCardPut"}, access.Calendar: {"davCalGet", "davCalPut"},
	}
)

// appPermissions is a password's "permissions" for the access asked for; nil access is all of it, as the account has it.
func appPermissions(m map[string]string) (map[string]any, error) {
	if m == nil {
		return map[string]any{"@type": "Inherit"}, nil
	}
	ks, err := access.FromMap(m, AppKinds)
	if err != nil {
		return nil, err
	}
	all := true
	set := map[string]bool{}
	for _, p := range appAlways {
		set[p] = true
	}
	for _, k := range AppKinds {
		if ks[k] != access.Off {
			for _, p := range appRead[k] {
				set[p] = true
			}
		}
		if ks[k] == access.Change {
			for _, p := range appChange[k] {
				set[p] = true
			}
		} else {
			all = false
		}
	}
	if all {
		return map[string]any{"@type": "Inherit"}, nil
	}
	return map[string]any{"@type": "Replace", "permissions": set}, nil
}

// appAccess reads a password's access back from its permissions.
func appAccess(raw json.RawMessage) map[string]string {
	var p struct {
		Type        string          `json:"@type"`
		Permissions map[string]bool `json:"permissions"`
	}
	json.Unmarshal(raw, &p)
	may := func(name string) bool {
		switch p.Type {
		case "Replace":
			return p.Permissions[name]
		case "Disable":
			return !p.Permissions[name]
		}
		return true
	}
	out := map[string]string{}
	for k, m := range appMark {
		if may(m[1]) {
			out[string(k)] = string(access.Change)
		} else if may(m[0]) {
			out[string(k)] = string(access.Read)
		}
	}
	return out
}

func (c *Client) AppPasswords() ([]proto.AppPw, error) {
	rs, err := c.call([]string{capCore, capSW}, []any{"x:AppPassword/get", map[string]any{"ids": nil}, "c1"})
	if err != nil {
		return nil, err
	}
	var g struct {
		List []struct {
			ID, Description, CreatedAt string
			ExpiresAt                  *string
			Permissions                json.RawMessage
		} `json:"list"`
	}
	if err := result(rs[0], &g); err != nil {
		return nil, err
	}
	var out []proto.AppPw
	for _, p := range g.List {
		a := proto.AppPw{ID: p.ID, Name: p.Description, Created: p.CreatedAt, Access: appAccess(p.Permissions)}
		if p.ExpiresAt != nil {
			a.Expires = *p.ExpiresAt
		}
		out = append(out, a)
	}
	return out, nil
}

// AddAppPassword creates one that may do what the access says (nil: everything); the secret is returned once and never again.
// The access stays as it is made: the hub looks at it only when an app signs in, so a change would leave a connected app with what
// it had. Another access is another password; revoking the old one closes its connections at once.
func (c *Client) AddAppPassword(name string, days int, may map[string]string) (id, secret string, err error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", "", errors.New("give the device a name")
	}
	perms, err := appPermissions(may)
	if err != nil {
		return "", "", err
	}
	create := map[string]any{"description": name, "permissions": perms}
	if days > 0 {
		create["expiresAt"] = time.Now().UTC().AddDate(0, 0, days).Format("2006-01-02T15:04:05Z")
	}
	rs, err := c.call([]string{capCore, capSW}, []any{"x:AppPassword/set", map[string]any{"create": map[string]any{"a": create}}, "c1"})
	if err != nil {
		return "", "", err
	}
	var set struct {
		Created    map[string]struct{ ID, Secret string } `json:"created"`
		NotCreated map[string]json.RawMessage             `json:"notCreated"`
	}
	if err := result(rs[0], &set); err != nil {
		return "", "", err
	}
	if nc, bad := set.NotCreated["a"]; bad {
		return "", "", fmt.Errorf("not created: %.160s", nc)
	}
	cr := set.Created["a"]
	return cr.ID, cr.Secret, nil
}
