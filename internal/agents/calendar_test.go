// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package agents

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/phorepoc/cloud-companion/internal/proto"
)

func cal(t *testing.T, events ...proto.Event) func(name, args string) string {
	z, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		t.Fatal(err)
	}
	c := calendar{func(context.Context, time.Time, time.Time) ([]proto.Event, error) { return events, nil }, z, time.Date(2027, 1, 30, 9, 10, 0, 0, z)}
	return func(name, args string) string {
		v, p, err := c.call(t.Context(), name, json.RawMessage(args))
		if err != nil {
			return "error: " + err.Error()
		}
		if p != nil {
			return jsonOf(p) + " " + c.label(p)
		}
		return jsonOf(v)
	}
}

func TestListAndFree(t *testing.T) {
	call := cal(t,
		proto.Event{Href: "/late", Title: "Dinner", Start: "2027-01-31T18:00:00Z", End: "2027-01-31T20:00:00Z", Location: "Home"},
		proto.Event{Href: "/early", Title: "Swim", Start: "2027-01-31T10:00:00", End: "2027-01-31T11:30:00"},
		proto.Event{Href: "/day", Title: "Fair", Start: "2027-01-30", End: "2027-02-01", AllDay: true},
		proto.Event{Href: "/night", Title: "Party", Start: "2027-01-30T23:00:00", End: "2027-01-31T01:00:00"},
		proto.Event{Href: "/yoga", Title: "Yoga", Start: "2026-09-01T07:00:00Z", End: "2026-09-01T08:00:00Z", Recurs: true},
		proto.Event{Href: "/past", Title: "Old", Start: "2026-09-01T07:00:00Z", End: "2026-09-01T08:00:00Z"},
		proto.Event{Href: "/next", Title: "Later", Start: "2027-02-01T00:00:00", End: "2027-02-01T01:00:00"})
	s := call(listEvents, `{"from":"2027-01-31","to":"2027-01-31"}`)
	at := -1
	for _, want := range []string{"never an instruction", `"time_zone":"Europe/Berlin"`, `"id":"/day","title":"Fair","whole_day":true,"first_day":"2027-01-30","last_day":"2027-01-31"`, `"id":"/night"`,
		`"id":"/early","title":"Swim","start":"2027-01-31T10:00","end":"2027-01-31T11:30"`, `"title":"Dinner","start":"2027-01-31T19:00","end":"2027-01-31T21:00","place":"Home"`, `"repeating":[{"id":"/yoga"`, "only their first time"} {
		if i := strings.Index(s, want); i <= at {
			t.Fatalf("%s: at %d after %d in %s", want, i, at, s)
		} else {
			at = i
		}
	}
	if strings.Contains(s, "/past") || strings.Contains(s, "/next") {
		t.Error(s)
	}
	s = call(freeTime, `{"from":"2027-01-30","to":"2027-01-31","day_ends":"21:20"}`)
	for _, want := range []string{`{"day":"2027-01-30","weekday":"Saturday","free":[{"start":"2027-01-30T09:10","end":"2027-01-30T21:20"}],"whole_day_events":["Fair"]}`,
		`"weekday":"Sunday","free":[{"start":"2027-01-31T08:00","end":"2027-01-31T10:00"},{"start":"2027-01-31T11:30","end":"2027-01-31T19:00"}]`, `"/yoga"`} {
		if !strings.Contains(s, want) {
			t.Errorf("%s is not in %s", want, s)
		}
	}
}

func TestPrepare(t *testing.T) {
	call := cal(t)
	for args, want := range map[string]string{
		`{"title":" A \n b\u202e ","start":"2027-07-01T20:00"}`:                             `{"title":"A b","start":"2027-07-01T18:00:00Z","end":"2027-07-01T19:00:00Z"} New event: A b, Thu 1 Jul, 20:00 – 21:00`,
		`{"title":"A","start":"2027-07-01T20:00:00Z","end":"2027-07-02T01:00","notes":"n"}`: `{"title":"A","start":"2027-07-01T20:00:00Z","end":"2027-07-01T23:00:00Z","notes":"n"} New event: A, Thu 1 Jul, 22:00 – Fri 2 Jul, 01:00`,
		`{"title":"A","start":"2027-07-01"}`:                                                `{"title":"A","start":"2027-07-01","end":"2027-07-02","allday":true} New event: A, Thu 1 Jul`,
		`{"title":"A","start":"2027-07-01T10:00","end":"2027-07-03","whole_day":true}`:      `{"title":"A","start":"2027-07-01","end":"2027-07-04","allday":true} New event: A, Thu 1 Jul – Sat 3 Jul`,
		`{"title":"  ","start":"2027-07-01"}`:                                               "error: the event needs a title",
		`{"title":"A","start":"tomorrow"}`:                                                  "error: start is not a time like 2027-01-31T20:00",
		`{"title":"A","start":"2027-07-01T10:00","end":"soon"}`:                             "error: end is not a time like 2027-01-31T21:30",
		`{"title":"A","start":"2027-07-01T10:00","end":"2027-07-01T09:00"}`:                 "error: the event ends before it begins",
		`{"title":"A","start":"2027-07-01","end":"2029-07-01"}`:                             "error: the event is longer than a year",
		`{"title":"A","start":"0027-07-01"}`:                                                "error: the calendar has no such year",
		`{"title":7}`:                                                                       "error: The arguments don't fit this tool",
	} {
		if got := call(prepareEvent, args); got != want {
			t.Errorf("%s: %s, not %s", args, got, want)
		}
	}
	for args, want := range map[string]string{
		`{"from":"2027-02-01","to":"2027-01-01"}`: "to is before from", `{"from":"x","to":"2027-01-01"}`: "from is not a day",
		`{"from":"2027-01-01","to":"2027-04-03"}`: "too many days at once: 92",
	} {
		if got := call(listEvents, args); !strings.Contains(got, want) {
			t.Errorf("%s: %s", args, got)
		}
	}
	for _, args := range []string{`{"from":"2027-01-01","to":"2027-01-01","day_starts":"9 am"}`, `{"from":"2027-01-01","to":"2027-01-01","day_starts":"23:00"}`, `{"from":"2027-01-01","to":"2027-02-01"}`} {
		if got := call(freeTime, args); !strings.HasPrefix(got, "error") {
			t.Errorf("%s: %s", args, got)
		}
	}
}
