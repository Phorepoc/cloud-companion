// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package webui

// Agents (docs/agents.md): the owner's contacts that are a model, their conversations and groups (internal/agents). Whoever may use the
// AI models sees the agents, writes to them and makes groups of them; what happens is told to all of these as events of the topic
// "agents". Adding, changing and deleting an agent chooses a connected service, what it may spend, and the phone logins that reach it:
// that is for a device that can manage Cloud Companion. What each address needs is in access.Routes.
//
//	GET  /phe/agents
//	POST /phe/agents, DELETE /phe/agents/{id}                   to manage
//	GET  /phe/agents/models                                     to manage: what an agent can be, and where each runs
//	GET  /phe/agents/chats[?q=words], POST /phe/agents/chats    the conversations; open one with an agent, or make a group
//	GET, PUT, DELETE /phe/agents/chats/{id}                     its messages; a group's name and agents
//	POST /phe/agents/chats/{id}/{send|stop|retry|goon|compact|clear|read|archive}
//	GET  /phe/agents/workspace                                  the AI workspace: what is in it (workspace.go)
//	PUT  /phe/agents/workspace                                  to manage: on or off
//	POST /phe/agents/workspace/{add|remove|ask}
//	GET  /phe/agents/workspace/chats                            the the text messages and chats that can be put in

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"net/http"
	"strconv"
	"strings"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/agents"
	"github.com/phorepoc/cloud-companion/internal/aigw"
	"github.com/phorepoc/cloud-companion/internal/store"
)

type agentsAPI struct {
	a  *auth
	st *store.Store
	e  *agents.Engine
	gw *aigw.Gateway
	// shelf reads what is put in the AI workspace
	shelf *shelf
	// gone hears of an agent that was deleted (nil: nobody has to)
	gone func(id string)
}

const (
	maxPicture = 512 // pixels, either way
	agentsPage = 60  // messages of a conversation at once
)

// says answers with what came of a request: ok, or why not, in words for the owner.
func (g *agentsAPI) says(w http.ResponseWriter, err error) {
	var no *access.Refusal
	switch {
	case err == nil:
		reply(w, 200, map[string]any{"ok": true})
	case errors.As(err, &no):
		refused(w, no)
	case errors.Is(err, agents.ErrNotFound):
		bad(w, 404, err.Error())
	case errors.Is(err, agents.ErrBusy):
		bad(w, 409, err.Error())
	default:
		bad(w, 400, err.Error())
	}
}

// read is readJSON for what may be longer: a message, a picture.
func (g *agentsAPI) read(w http.ResponseWriter, r *http.Request, v any) bool {
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v) != nil {
		bad(w, 400, "bad request")
		return false
	}
	return true
}

// view is an agent as a device gets it. The phone logins that reach it are for one that manages.
func (g *agentsAPI) view(a store.Agent, manage bool) map[string]any {
	p := g.gw.Place(a.Model)
	v := map[string]any{"id": a.ID, "name": a.Name, "address": agents.Address(a.Slug), "purpose": a.Purpose, "model": a.Model, "compact": a.Compact,
		"where": p.String(), "service": p.Service}
	if manage {
		v["logins"] = append([]string{}, a.Logins...)
	}
	if len(a.Picture) > 0 {
		v["picture"] = "data:" + http.DetectContentType(a.Picture) + ";base64," + base64.StdEncoding.EncodeToString(a.Picture)
	}
	return v
}

func (g *agentsAPI) routes(mux *router) {
	chat := func(pattern string, f func(w http.ResponseWriter, r *http.Request, id int64)) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
			if err != nil {
				g.says(w, agents.ErrNotFound)
				return
			}
			f(w, r, id)
		})
	}

	mux.HandleFunc("GET /phe/agents", func(w http.ResponseWriter, r *http.Request) {
		out := []map[string]any{}
		for _, a := range g.st.Agents() {
			out = append(out, g.view(a, callerOf(r).list.Manage))
		}
		v := map[string]any{"agents": out}
		if callerOf(r).list.Manage {
			logins := []string{} // the phone logins that an agent can be opened to
			for _, u := range g.st.SIPUsers() {
				logins = append(logins, u.Name)
			}
			v["logins"] = logins
		}
		reply(w, 200, v)
	})
	mux.HandleFunc("POST /phe/agents", g.save)
	mux.HandleFunc("DELETE /phe/agents/{id}", func(w http.ResponseWriter, r *http.Request) {
		err := g.e.Delete(r.PathValue("id"))
		if err == nil && g.gone != nil {
			g.gone(r.PathValue("id"))
		}
		g.says(w, err)
	})

	mux.HandleFunc("GET /phe/agents/models", func(w http.ResponseWriter, r *http.Request) {
		ms, st := g.gw.Models(r.Context())
		out := []map[string]string{}
		for _, m := range ms {
			_, name, _ := aigw.Split(m.ID)
			if m.Name != "" {
				name = m.Name
			}
			p := g.gw.Place(m.ID)
			out = append(out, map[string]string{"id": m.ID, "name": name, "service": p.Service, "where": p.String()})
		}
		problems := []map[string]string{}
		for _, s := range st {
			if s.Error != "" {
				problems = append(problems, map[string]string{"service": g.gw.Place(s.ID + "/-").Service, "error": s.Error})
			}
		}
		reply(w, 200, map[string]any{"models": out, "problems": problems})
	})

	mux.HandleFunc("GET /phe/agents/workspace", func(w http.ResponseWriter, r *http.Request) { reply(w, 200, g.e.Workspace(callerOf(r).dev)) })
	mux.HandleFunc("PUT /phe/agents/workspace", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			On *bool `json:"on"`
		}
		if !g.read(w, r, &in) {
			return
		}
		if in.On == nil {
			bad(w, 400, "bad request")
			return
		}
		if err := g.e.SetWorkspace(*in.On); err != nil {
			g.says(w, err)
			return
		}
		reply(w, 200, g.e.Workspace(callerOf(r).dev))
	})
	mux.HandleFunc("POST /phe/agents/workspace/{op}", g.workspace)
	mux.HandleFunc("GET /phe/agents/workspace/chats", func(w http.ResponseWriter, r *http.Request) {
		if !g.e.Workspace(callerOf(r).dev).On {
			g.says(w, agents.ErrOff)
			return
		}
		reply(w, 200, map[string]any{"chats": g.shelf.Chats(callerOf(r).list)})
	})

	mux.HandleFunc("GET /phe/agents/chats", func(w http.ResponseWriter, r *http.Request) {
		v := map[string]any{"chats": g.e.Chats(callerOf(r).dev)}
		if q := r.URL.Query().Get("q"); q != "" {
			v["found"] = g.e.Search(callerOf(r).dev, q)
		}
		reply(w, 200, v)
	})
	mux.HandleFunc("POST /phe/agents/chats", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Agent   string   `json:"agent"`
			Title   string   `json:"title"`
			Members []string `json:"members"`
		}
		if !g.read(w, r, &in) {
			return
		}
		var id int64
		var err error
		if in.Agent != "" {
			id, err = g.e.Open(in.Agent)
		} else {
			id, err = g.e.NewGroup(in.Title, in.Members)
		}
		if err != nil {
			g.says(w, err)
			return
		}
		reply(w, 200, map[string]any{"id": id})
	})
	chat("GET /phe/agents/chats/{id}", func(w http.ResponseWriter, r *http.Request, id int64) {
		before, _ := strconv.ParseInt(r.URL.Query().Get("before"), 10, 64)
		p, err := g.e.Chat(callerOf(r).dev, id, before, agentsPage)
		if err != nil {
			g.says(w, err)
			return
		}
		reply(w, 200, p)
	})
	chat("PUT /phe/agents/chats/{id}", func(w http.ResponseWriter, r *http.Request, id int64) {
		var in struct {
			Title   *string  `json:"title"`
			Members []string `json:"members"`
		}
		if g.read(w, r, &in) {
			g.says(w, g.e.SetGroup(callerOf(r).dev, id, in.Title, in.Members))
		}
	})
	chat("DELETE /phe/agents/chats/{id}", func(w http.ResponseWriter, r *http.Request, id int64) { g.says(w, g.e.DeleteChat(callerOf(r).dev, id)) })
	chat("POST /phe/agents/chats/{id}/{op}", func(w http.ResponseWriter, r *http.Request, id int64) {
		var in struct {
			Text    string `json:"text"`
			Message int64  `json:"message"`
			On      bool   `json:"on"`
		}
		if !g.read(w, r, &in) {
			return
		}
		dev := callerOf(r).dev
		switch r.PathValue("op") {
		case "send":
			g.says(w, g.e.Send(id, in.Text, agents.Origin{Via: g.st.DeviceName(dev), Dev: dev}))
		case "stop":
			g.says(w, g.e.Stop(dev, id))
		case "retry":
			g.says(w, g.e.Retry(dev, id, in.Message))
		case "goon":
			g.says(w, g.e.GoOn(dev, id))
		case "compact":
			g.says(w, g.e.Compact(dev, id))
		case "clear":
			g.says(w, g.e.Clear(dev, id))
		case "read":
			g.says(w, g.e.Read(dev, id))
		case "archive":
			g.says(w, g.e.Archive(dev, id, in.On))
		default:
			bad(w, 404, "there is no such thing to do")
		}
	})
}

// workspace answers for the AI workspace.
func (g *agentsAPI) workspace(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Agents  []string        `json:"agents"`
		Items   json.RawMessage `json:"items"` // add: things; remove: their numbers
		Apps    []string        `json:"apps"`
		Windows json.RawMessage `json:"windows"` // remove: their ids; ask: the windows
		Text    string          `json:"text"`
		Zone    string          `json:"zone"`
	}
	if !g.read(w, r, &in) {
		return
	}
	list := func(b json.RawMessage, v any) bool {
		if len(b) > 0 && json.Unmarshal(b, v) != nil {
			bad(w, 400, "bad request")
			return false
		}
		return true
	}
	var err error
	dev := callerOf(r).dev
	switch r.PathValue("op") {
	case "add":
		var items []agents.NewItem
		if !list(in.Items, &items) {
			return
		}
		err = g.e.AddToWorkspace(r.Context(), dev, in.Agents, items, in.Apps)
	case "remove":
		var items []int64
		var windows []string
		if !list(in.Items, &items) || !list(in.Windows, &windows) {
			return
		}
		err = g.e.TakeOut(dev, in.Agents, items, in.Apps, windows)
	case "ask":
		var windows []agents.Window
		if !list(in.Windows, &windows) {
			return
		}
		_, err = g.e.AskWorkspace(in.Text, in.Zone, windows, agents.Origin{Via: g.st.DeviceName(dev), Dev: dev})
	default:
		bad(w, 404, "there is no such thing to do")
		return
	}
	if err != nil {
		g.says(w, err)
		return
	}
	reply(w, 200, g.e.Workspace(dev))
}

// save keeps an agent. What is left out of the request stays as it is, so that an older client does not undo what it does not know.
func (g *agentsAPI) save(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID      string    `json:"id"`
		Name    *string   `json:"name"`
		Purpose *string   `json:"purpose"`
		Model   *string   `json:"model"`
		Compact *bool     `json:"compact"`
		Logins  *[]string `json:"logins"`
		Picture *string   `json:"picture"` // a data: URL; empty: none
	}
	if !g.read(w, r, &in) {
		return
	}
	a := store.Agent{Compact: true}
	if in.ID != "" {
		var ok bool
		if a, ok = g.st.Agent(in.ID); !ok {
			g.says(w, agents.ErrNotFound)
			return
		}
	}
	for _, f := range []struct{ to, from *string }{{&a.Name, in.Name}, {&a.Purpose, in.Purpose}, {&a.Model, in.Model}} {
		if f.from != nil {
			*f.to = *f.from
		}
	}
	if in.Compact != nil {
		a.Compact = *in.Compact
	}
	if in.Logins != nil {
		a.Logins = *in.Logins
	}
	if in.Picture != nil {
		p, err := picture(*in.Picture)
		if err != nil {
			g.says(w, err)
			return
		}
		a.Picture = p
	}
	a, err := g.e.Save(a)
	if err != nil {
		g.says(w, err)
		return
	}
	reply(w, 200, g.view(a, true))
}

var errPicture = errors.New("The picture must be a JPEG or PNG of at most 512 by 512 pixels.")

// picture reads a data: URL and draws it anew, so that nothing but the picture is kept.
func picture(s string) ([]byte, error) {
	if s == "" {
		return nil, nil
	}
	_, data, ok := strings.Cut(s, ";base64,")
	b, err := base64.StdEncoding.DecodeString(data)
	if !ok || err != nil {
		return nil, errPicture
	}
	c, kind, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || kind != "jpeg" && kind != "png" || c.Width > maxPicture || c.Height > maxPicture {
		return nil, errPicture
	}
	img, _, err := image.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, errPicture
	}
	var out bytes.Buffer
	if kind == "jpeg" {
		err = jpeg.Encode(&out, img, &jpeg.Options{Quality: 88})
	} else {
		err = png.Encode(&out, img)
	}
	if err != nil {
		return nil, errPicture
	}
	return out.Bytes(), nil
}
