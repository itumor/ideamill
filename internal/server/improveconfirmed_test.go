package server

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality/loop"
	"github.com/itumor/ideamill/internal/session"
)

// confirmedMeanwhile improves the text of R1 to next, and confirms the decision while the model works.
func confirmedMeanwhile(t *testing.T, next, decision string) (s *Server, id string, before session.Session, w *httptest.ResponseRecorder) {
	t.Helper()
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		return []string{flaws(t, 4), betterText(t, s, id, next), flaws(t, 3)}
	})
	s.cfg.SpecRounds = "1"
	g := newGate(s)
	running := make(chan *httptest.ResponseRecorder, 1)
	go func() { running <- improveIt(s, id, hash) }()
	<-g.started
	change(t, s, id, func(v *session.Session) {
		v.Brief.Decisions = append(v.Brief.Decisions, session.Decision{What: decision})
	})
	before = read(t, s, id)
	statementOf(t, before, session.KindDecision, decision)
	close(g.open)
	return s, id, before, <-running
}

func TestImproveConfirmedMeanwhileRefused(t *testing.T) {
	_, _, _, w := confirmedMeanwhile(t, better, "List the plants for send.")
	if w.Code != http.StatusOK {
		t.Fatalf("the words stay, but status %d: %s", w.Code, w.Body)
	}

	s, id, before, w := confirmedMeanwhile(t, "The system SHALL show all plants for send by name.", "List the plants for send.")
	wantError(t, w, http.StatusConflict)
	if body := w.Body.String(); !strings.Contains(body, "confirmed meanwhile") || !strings.Contains(body, "Improve the specification again") {
		t.Errorf("the answer says %s", body)
	}
	if after := read(t, s, id); !reflect.DeepEqual(after, before) {
		t.Errorf("stored %+v, want %+v", after, before)
	}
}

func TestImproveConfirmedMeanwhileStored(t *testing.T) {
	for name, decision := range map[string]string{
		"stays word for word": "The system SHALL list the plants",
		"never stood there":   "Only the team sees the list",
	} {
		t.Run(name, func(t *testing.T) {
			s, id, _, w := confirmedMeanwhile(t, better, decision)
			if got := answer[improvedSpec](t, w, http.StatusOK); !got.Changed {
				t.Errorf("answer %+v", got)
			}
			if got := getSpec(t, s, id).Spec.Requirements[0].Text; got != better {
				t.Errorf("stored %q", got)
			}
			statementOf(t, read(t, s, id), session.KindDecision, decision)
		})
	}
}

// Every place in which a statement can stand is compared with its own old version.
func TestCheckConfirmedPlaces(t *testing.T) {
	const said, other = "Water them on Monday", "Water them sometimes"
	worded := func(text string) (plan.Plan, plan.Spec) {
		p := goodPlan()
		p.Tickets[0].Build = []string{text}
		return p, plan.Spec{
			Requirements: []plan.Requirement{{ID: "R1", Text: text}},
			Design: &plan.Design{
				Parts:     []plan.DesignPart{{Topic: plan.TopicArchitecture, Text: text}},
				Decisions: []plan.DesignDecision{{What: "Timer", Why: text}},
				NotNeeded: []plan.DesignSkip{{Topic: plan.TopicCurrentState, Why: text}},
			},
		}
	}
	confirmed := []session.Statement{{ID: "S1", Kind: session.KindDecision, Text: said, Confirmed: true}}
	for name, c := range map[string]struct {
		edit  func(*plan.Plan, *plan.Spec)
		known bool // it was confirmed before the run
		want  error
	}{
		"nothing lost":      {edit: func(p *plan.Plan, _ *plan.Spec) { p.Tickets[0].Build = []string{"First: " + said + "."} }},
		"ticket":            {edit: func(p *plan.Plan, _ *plan.Spec) { p.Tickets[0].Build = []string{other} }, want: loop.ErrConfirmedMeanwhile},
		"requirement":       {edit: func(_ *plan.Plan, s *plan.Spec) { s.Requirements[0].Text = other }, want: loop.ErrConfirmedMeanwhile},
		"part":              {edit: func(_ *plan.Plan, s *plan.Spec) { s.Design.Parts[0].Text = other }, want: loop.ErrConfirmedMeanwhile},
		"design decision":   {edit: func(_ *plan.Plan, s *plan.Spec) { s.Design.Decisions[0].Why = other }, want: loop.ErrConfirmedMeanwhile},
		"topic not needed":  {edit: func(_ *plan.Plan, s *plan.Spec) { s.Design.NotNeeded = nil }, want: loop.ErrConfirmedMeanwhile},
		"confirmed earlier": {edit: func(_ *plan.Plan, s *plan.Spec) { s.Design.NotNeeded = nil }, known: true},
	} {
		t.Run(name, func(t *testing.T) {
			p, spec := worded(said)
			before := &session.Session{Plan: &p, Specs: map[string]plan.Spec{plan.Hash(p): spec}}
			if c.known {
				before.Statements = map[string]session.Statement{"S1": confirmed[0]}
			}
			result := &loop.Result{Changed: true}
			result.Plan, result.Spec = worded(said)
			c.edit(&result.Plan, &result.Spec)
			if err := loop.CheckConfirmed(before, result, confirmed); !errors.Is(err, c.want) {
				t.Errorf("error %v, want %v", err, c.want)
			}
		})
	}
}
