package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const export = "Export as CSV"

// exportPlan is goodPlan with a ticket for the export in an epic of its own.
func exportPlan() plan.Plan {
	p := goodPlan()
	p.Epics = append(p.Epics, plan.Epic{Key: "out", Title: "Out", Goal: "Data leaves", Milestone: "m1"})
	t := goodPlan().Tickets[1]
	t.Key, t.Epic, t.Title, t.After, t.Covers = "export", "out", "Export", []string{"store"}, []string{export}
	p.Tickets = append(p.Tickets, t)
	return p
}

// withExport returns the id of a session with exportPlan as the model would have made it.
func withExport(t *testing.T, s *Server) string {
	t.Helper()
	id := scoped(t, s)
	change(t, s, id, func(v *session.Session) {
		v.Brief.InScope = append(v.Brief.InScope, export)
		setPlan(v, exportPlan())
	})
	return id
}

func withoutExport() plan.Change {
	return plan.Change{Kind: plan.ChangeTakeOut, Key: "export", Tickets: []plan.Ticket{}, Drops: []string{export}, Quote: "export"}
}

func renamed(key, title string) plan.Change {
	for _, t := range exportPlan().Tickets {
		if t.Key == key {
			t.Title = title
			return plan.Change{Kind: plan.ChangeTicket, Key: key, Tickets: []plan.Ticket{t}, Drops: []string{}}
		}
	}
	panic("no ticket " + key)
}

func changesAnswer(t *testing.T, changes ...plan.Change) string {
	return text(t, map[string]any{"changes": changes})
}

func instruct(s *Server, id, instruction string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]string{"instruction": instruction}) // cannot fail
	return call(s, "POST", "/api/sessions/"+id+"/plan", string(body))
}

func take(t *testing.T, s *Server, id, hash string, changes ...plan.Change) *httptest.ResponseRecorder {
	t.Helper()
	return call(s, "POST", "/api/sessions/"+id+"/plan/changes", text(t, proposal{hash, changes}))
}

func TestInstructionStoresNothing(t *testing.T) {
	out := hushLog(t)
	s := fakeServer(t, changesAnswer(t, withoutExport()))
	id := withExport(t, s)
	hash := report(t, s, id).Hash
	answer[session.Session](t, approve(s, id, hash), http.StatusOK)
	before := read(t, s, id)

	got := answer[proposal](t, instruct(s, id, "we do not need export now"), http.StatusOK)
	if got.Hash != hash || !reflect.DeepEqual(got.Changes, []plan.Change{withoutExport()}) {
		t.Errorf("proposed %+v", got)
	}
	wantError(t, instruct(s, id, " "), http.StatusBadRequest)
	if out.Len() != 0 {
		t.Errorf("logged: %s", out)
	}
	wantError(t, instruct(s, id, "Something else"), http.StatusBadGateway) // the model has no answer left
	if after := read(t, s, id); !reflect.DeepEqual(after, before) {
		t.Errorf("stored %+v, want %+v", after, before)
	}
	wantError(t, instruct(s, unknownID, "Split it"), http.StatusNotFound)
	s.provider = nil
	wantError(t, instruct(s, id, "Split it"), http.StatusServiceUnavailable)
}

func TestInstructionWithoutChanges(t *testing.T) {
	s := fakeServer(t, `{"changes": []}`)
	w := instruct(s, withExport(t, s), "Good morning")
	answer[proposal](t, w, http.StatusOK)
	if !strings.Contains(w.Body.String(), `"changes":[]`) { // the page expects a list
		t.Errorf("body %s", w.Body)
	}
}

func TestTakeOverStoresOnlyTakenChanges(t *testing.T) {
	first, second := renamed("send", "Mail it"), renamed("store", "Keep it")
	s := fakeServer(t, changesAnswer(t, first, second))
	id := withExport(t, s)
	answer[session.Session](t, approve(s, id, report(t, s, id).Hash), http.StatusOK)
	got := answer[proposal](t, instruct(s, id, "Better titles"), http.StatusOK)

	after := answer[session.Session](t, take(t, s, id, got.Hash, got.Changes[1]), http.StatusOK)
	want := exportPlan()
	want.Tickets[1].Title = "Keep it"
	if !reflect.DeepEqual(*after.Plan, want) || !reflect.DeepEqual(read(t, s, id), after) {
		t.Errorf("stored %+v", after.Plan)
	}
	wantStage(t, s, id, session.StagePlanned, 1) // the approval is taken back
}

func TestTakeOverOldHashRefused(t *testing.T) {
	s := sessionServer(t)
	id := withExport(t, s)
	old := report(t, s, id).Hash
	mine := exportPlan()
	mine.Summary = "Mine"
	save(t, s, id, mine)
	before := read(t, s, id)
	wantError(t, take(t, s, id, old, withoutExport()), http.StatusConflict)

	hash := report(t, s, id).Hash
	unknown := withoutExport()
	unknown.Key = "gone"
	wantError(t, take(t, s, id, hash, renamed("send", "Mail it"), unknown), http.StatusUnprocessableEntity)
	wantError(t, take(t, s, id, "", withoutExport()), http.StatusBadRequest)
	wantError(t, take(t, s, id, hash), http.StatusBadRequest)
	wantError(t, take(t, s, unknownID, hash, withoutExport()), http.StatusNotFound)
	s.startRound(id) // its end would write the old scope again
	wantError(t, take(t, s, id, hash, withoutExport()), http.StatusConflict)
	s.endRound(id)
	if after := read(t, s, id); !reflect.DeepEqual(after, before) {
		t.Errorf("stored %+v, want %+v", after, before)
	}
	wantError(t, take(t, s, scoped(t, s), hash, withoutExport()), http.StatusNotFound) // no plan
}

func TestTakeOverDropsScopeAndCanBeApproved(t *testing.T) {
	s := sessionServer(t)
	id := withExport(t, s)
	got := answer[session.Session](t, take(t, s, id, report(t, s, id).Hash, withoutExport()), http.StatusOK)
	if !reflect.DeepEqual(*got.Plan, goodPlan()) {
		t.Errorf("plan %+v, want no export and no empty epic", got.Plan)
	}
	if slices.Contains(got.Brief.InScope, export) || !slices.Equal(got.Brief.OutOfScope, []string{export}) {
		t.Errorf("in scope %q, out of scope %q", got.Brief.InScope, got.Brief.OutOfScope)
	}
	answer[session.Session](t, approve(s, id, report(t, s, id).Hash), http.StatusOK)
}

func TestTakeOverDropsOpenPointWithItsLastTicket(t *testing.T) {
	const who, where, when = "Who may export?", "Where is it stored?", "When does it start?"
	mark := func(point string) string { return session.OpenPointMark + point }
	s := sessionServer(t)
	id := withExport(t, s)
	p := exportPlan()
	p.Tickets[1].Open = []string{where}
	p.Tickets[2].Open = []string{who, where, "Rain"}
	change(t, s, id, func(v *session.Session) {
		v.Brief.Risks = []string{"Rain", mark(who), mark(where), mark(when)}
		setPlan(v, p)
	})
	wantRisks := func(after string, want ...string) {
		t.Helper()
		if got := read(t, s, id).Brief.Risks; !slices.Equal(got, want) {
			t.Errorf("%s: risks %q, want %q", after, got, want)
		}
	}

	// A new text without the point decides nothing.
	answer[session.Session](t, take(t, s, id, report(t, s, id).Hash, renamed("export", "Out")), http.StatusOK)
	wantRisks("another text", "Rain", mark(who), mark(where), mark(when))

	change(t, s, id, func(v *session.Session) { setPlan(v, p) })
	answer[session.Session](t, take(t, s, id, report(t, s, id).Hash, withoutExport()), http.StatusOK)
	wantRisks("taken out", "Rain", mark(where), mark(when)) // store still asks where, and nobody asked when
	answer[session.Session](t, approve(s, id, report(t, s, id).Hash), http.StatusOK)
}

func TestHandEditsRecorded(t *testing.T) {
	s := fakeServer(t, planAnswers(t)...)
	id := withExport(t, s)
	want := func(when string, keys ...string) {
		t.Helper()
		want := session.KeySet{}
		for _, key := range keys {
			want[key] = true
		}
		if got := read(t, s, id).HandEdited; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: hand edited %v, want %v", when, got, want)
		}
	}
	save(t, s, id, exportPlan())
	want("the same plan")

	p := exportPlan()
	p.Tickets[0].Title = "Mine"
	save(t, s, id, p)
	want("a new title", "send")
	extra := p.Tickets[1]
	extra.Key = "extra"
	p.Tickets = append(p.Tickets, extra)
	save(t, s, id, p)
	want("a new ticket", "send", "extra")
	p.Tickets = append(p.Tickets[:1:1], p.Tickets[2:]...) // without store
	p.Tickets[0].After, p.Tickets[1].After = []string{}, []string{}
	save(t, s, id, p)
	want("a ticket was taken out", "send", "extra")

	// A person who takes a change over does not edit by hand, but a split keeps their words.
	first, second := p.Tickets[0], p.Tickets[0]
	second.Key = "send-b"
	split := plan.Change{Kind: plan.ChangeSplit, Key: "send", Tickets: []plan.Ticket{first, second}}
	other := renamed("export", "Out")
	answer[session.Session](t, take(t, s, id, report(t, s, id).Hash, split, other,
		plan.Change{Kind: plan.ChangeTakeOut, Key: "extra"}), http.StatusOK)
	want("changes taken over", "send", "send-b")

	change(t, s, id, func(v *session.Session) { v.Brief.InScope = []string{reminder} })
	answer[session.Session](t, makeIt(s, id), http.StatusOK)
	want("the plan is made anew")
}

func TestPlanChangesModuleServed(t *testing.T) {
	w := do(testServer(), newRequest("GET", "/planchanges.mjs", nil))
	if got := w.Header().Get("Content-Type"); w.Code != http.StatusOK || !strings.HasPrefix(got, "text/javascript") {
		t.Errorf("status %d, Content-Type %q", w.Code, got)
	}
}
