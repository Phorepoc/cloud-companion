// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

// Package news has one of the owner's agents sum up their feeds, once a day or when asked (docs/feeds.md). Nothing is sent to a model
// before the owner chose the agent. The question is a message in that agent's conversation and goes the way every message to an agent
// goes (internal/agents); this package reads the answer and keeps the newest summary. Both messages tell of the feeds, so a device
// without them doesn't see them.
package news

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/phorepoc/cloud-companion/internal/access"
	"github.com/phorepoc/cloud-companion/internal/agents"
	"github.com/phorepoc/cloud-companion/internal/feeds"
	"github.com/phorepoc/cloud-companion/internal/store"
)

const (
	setting = "news.summary"
	via     = "Daily summary" // where the question was written, when no device asked
	each    = time.Minute     // how often it looks at the clock
	reading = 30 * time.Second
)

// What a caller is told; each is a sentence for the owner.
var (
	ErrNone  = errors.New("Choose an agent for the summary first.")
	ErrAgent = errors.New("That agent is not there any more. Choose another one.")
	ErrBusy  = errors.New("A summary is being made already.")
	ErrHour  = errors.New("Choose an hour from 0 to 23, and a time zone.")
)

const (
	tooFew   = "Your feeds have too few stories with a text to sum up."
	stopped  = "The summary was stopped."
	cutShort = "The server was restarted before the summary was complete."
)

// Setting is what the owner chose.
type Setting struct {
	Agent string `json:"agent"` // its id; empty: none, and nothing is made
	Hour  *int   `json:"hour"`  // of the day; none: only when asked
	Zone  string `json:"zone"`  // whose clock that is, "Europe/Berlin"
}

func (s Setting) place() (*time.Location, bool) {
	if s.Zone == "" || s.Zone == "Local" || len(s.Zone) > 64 {
		return nil, false
	}
	z, err := time.LoadLocation(s.Zone)
	return z, err == nil
}

// Summary is one that was made.
type Summary struct {
	Points []Point `json:"points"`
	TS     int64   `json:"ts"`
	Agent  string  `json:"agent"`          // its name, as it was then
	Chat   int64   `json:"chat,omitempty"` // the conversation it is from, while there is one
}

// State is all of it as clients get it.
type State struct {
	Setting
	Busy    bool     `json:"busy"`
	Error   string   `json:"error,omitempty"` // why there is no newer one
	Summary *Summary `json:"summary"`
}

// kept is what a restart has to know.
type kept struct {
	Setting
	Tried string   `json:"tried,omitempty"` // the last day on which it was made by itself, or tried
	Error string   `json:"error,omitempty"`
	Last  *Summary `json:"last,omitempty"`
}

type Service struct {
	St *store.Store
	E  *agents.Engine
	// Posts are the owner's, newest first
	Posts func(context.Context) []feeds.Post
	// Tell says that something changed. It must not wait.
	Tell func()
	Log  *slog.Logger
	Now  func() time.Time

	mu   sync.Mutex
	k    kept
	run  *run   // the one being made
	owed string // a day whose summary waits for the agent to have time
}

// run is a summary being made.
type run struct {
	agent   store.Agent
	day     string // the day it is for; empty: a device asked
	stories []story
	chat    int64 // 0: the agent was not asked yet
	cancel  context.CancelFunc
}

func New(st *store.Store, e *agents.Engine, posts func(context.Context) []feeds.Post, tell func(), log *slog.Logger) *Service {
	s := &Service{St: st, E: e, Posts: posts, Tell: tell, Log: log, Now: time.Now}
	json.Unmarshal([]byte(st.Setting(setting)), &s.k)
	return s
}

// Run makes the daily summary when it is time, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	t := time.NewTicker(each)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			s.Look()
		}
	}
}

// save keeps k. The lock is held.
func (s *Service) save() error {
	b, _ := json.Marshal(s.k)
	err := s.St.SetSetting(setting, string(b))
	if err != nil {
		s.Log.Warn("news: the summary was not kept", "err", err)
	}
	return err
}

func (s *Service) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := State{Setting: s.k.Setting, Error: s.k.Error}
	if r := s.run; r != nil && (r.day == "" || r.chat != 0) { // one that begins by itself shows once the agent has it
		v.Busy, v.Error = true, ""
	}
	if s.k.Last != nil {
		l := *s.k.Last
		if _, ok := s.St.AgentConv(l.Chat); !ok {
			l.Chat = 0
		}
		v.Summary = &l
	}
	return v
}

// today is the day it is for the owner, and whether their hour has come.
func (s *Service) today() (day string, come bool) {
	z, ok := s.k.place()
	if !ok || s.k.Hour == nil {
		return "", false
	}
	now := s.Now().In(z)
	return now.Format(time.DateOnly), now.Hour() >= *s.k.Hour
}

// Set takes the owner's choice. No agent: it ends, and the summary goes with it.
func (s *Service) Set(n Setting) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if n.Agent == "" {
		return s.finish()
	}
	if _, ok := s.St.Agent(n.Agent); !ok {
		return ErrAgent
	}
	if n.Hour == nil {
		n.Zone = ""
	} else if _, ok := n.place(); !ok || *n.Hour < 0 || *n.Hour > 23 {
		return ErrHour
	}
	was := s.k
	s.k.Setting = n
	if was.Agent == "" || was.Hour == nil || n.Hour == nil || *was.Hour != *n.Hour || was.Zone != n.Zone {
		s.owed = ""
		if day, come := s.today(); come { // it begins with the next time that hour comes
			s.k.Tried = max(s.k.Tried, day)
		}
	}
	if err := s.save(); err != nil {
		s.k = was
		return errors.New("The choice could not be kept.")
	}
	s.Tell()
	return nil
}

// finish ends all of it. The day it was made stays known: one that is switched on again makes no second one. The lock is held.
func (s *Service) finish() error {
	if r := s.run; r != nil {
		s.run = nil
		r.cancel()
	}
	s.k, s.owed = kept{Tried: s.k.Tried}, ""
	if err := s.save(); err != nil {
		return errors.New("The choice could not be kept.")
	}
	s.Tell()
	return nil
}

// AgentGone ends it when its agent was deleted.
func (s *Service) AgentGone(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.k.Agent == id {
		s.finish()
	}
}

// Look makes today's summary if it is time and it was not made yet. The hour can have passed while the server was off.
func (s *Service) Look() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.k.Agent == "" || s.run != nil {
		return
	}
	if _, ok := s.St.Agent(s.k.Agent); !ok {
		s.finish()
		return
	}
	day := s.owed
	if day == "" {
		d, come := s.today()
		if !come || d <= s.k.Tried {
			return
		}
		day = d
	}
	s.begin(day, agents.Origin{Via: via, Server: true})
}

// Make makes one now, for a device.
func (s *Service) Make(dev, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.k.Agent == "" {
		return ErrNone
	}
	if _, ok := s.St.Agent(s.k.Agent); !ok {
		s.finish()
		return ErrAgent
	}
	if s.run != nil {
		return ErrBusy
	}
	s.begin("", agents.Origin{Dev: dev, Via: name})
	s.Tell()
	return nil
}

// begin has a summary made in the background. The lock is held.
func (s *Service) begin(day string, o agents.Origin) {
	a, _ := s.St.Agent(s.k.Agent)
	ctx, cancel := context.WithTimeout(context.Background(), reading)
	r := &run{agent: a, day: day, cancel: cancel}
	s.run = r
	go func() {
		defer cancel()
		posts := s.Posts(ctx)
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.run == r { // else it was stopped, or ended
			s.ask(r, posts, o)
		}
	}()
}

// ask puts the stories to the agent. The lock is held.
func (s *Service) ask(r *run, posts []feeds.Post, o agents.Origin) {
	was := s.k
	if r.day != "" { // kept before anything is sent: whatever happens now, it is not made twice
		s.k.Tried = max(s.k.Tried, r.day)
		s.owed = ""
	}
	if r.stories = pick(posts); len(r.stories) < least {
		s.over(r, tooFew)
		return
	}
	chat, err := s.E.Open(r.agent.ID)
	if err == nil {
		s.k.Error = cutShort // what is true if the server goes away now
		if err = s.save(); err == nil {
			o.Tells, o.Most, o.Over = []access.Kind{access.Feeds}, maxAnswer, func(m store.AgentMsg) { s.answered(r, m) }
			err = s.E.Send(chat, prompt(r.stories), o)
		}
	}
	switch {
	case err == nil:
		r.chat = chat
		s.Tell()
	case errors.Is(err, agents.ErrBusy) && r.day != "": // it is made when the agent has time
		s.k, s.owed, s.run = was, r.day, nil
		s.save()
	case errors.Is(err, agents.ErrBusy):
		s.over(r, fmt.Sprintf("%s is still writing something else. Try again when that is done.", r.agent.Name))
	default:
		s.over(r, err.Error())
	}
}

// answered takes what the agent wrote.
func (s *Service) answered(r *run, m store.AgentMsg) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.run != r {
		return
	}
	body := m.Body
	if l := []rune(body); len(l) > maxAnswer {
		body = string(l[:maxAnswer])
	}
	ps := points(body, r.stories)
	switch {
	case m.ID == 0 || m.State == store.StateStopped:
		s.over(r, stopped)
	case len(ps) == 0 || m.State != "" && len(ps) < 2: // one that broke off can still have said enough
		if m.State != "" && m.Error != "" {
			s.over(r, m.Error)
			return
		}
		s.over(r, fmt.Sprintf("The answer could not be used. You can read it in your conversation with %s.", r.agent.Name))
	default:
		s.k.Last = &Summary{Points: ps, TS: s.Now().Unix(), Agent: r.agent.Name, Chat: r.chat}
		s.over(r, "")
	}
}

// over ends a run. The lock is held.
func (s *Service) over(r *run, why string) {
	r.cancel()
	s.run, s.k.Error = nil, why
	s.save()
	s.Tell()
}

// Stop ends the one that is being made. What the agent wrote so far stays in its conversation.
func (s *Service) Stop(dev string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.run
	if r == nil {
		return nil
	}
	if r.chat == 0 {
		if r.day != "" {
			s.k.Tried = max(s.k.Tried, r.day)
		}
		s.over(r, stopped)
		return nil
	}
	return s.E.Stop(dev, r.chat) // it comes back in answered
}
