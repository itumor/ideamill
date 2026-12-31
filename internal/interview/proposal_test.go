package interview

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// proposed is what completeIdea says about the proposal.
func proposed() map[string][]entry {
	return map[string][]entry{
		"needs":   {{Text: "The team needs to know who waters the plants", Said: "Our team forgets who waters the plants"}},
		"success": {{Text: "No plant dies in a month", Said: "It worked if no plant dies in a month"}},
	}
}

func withProposal(a answer, proposal map[string][]entry) answer {
	a.Proposal = proposal
	return a
}

func asksFor(parts ...string) answer {
	a := askAnswer()
	a.Questions = questionsOf(1)
	a.Questions[0].AsksFor = parts
	return a
}

func texts(entries []session.ProposalEntry) []string {
	var out []string
	for _, e := range entries {
		out = append(out, e.Text)
	}
	return out
}

func TestRoundRefusesVagueSuccess(t *testing.T) {
	const idea = completeIdea + " And it is better than before."
	good := withProposal(readyAnswer(), proposed())
	vague := withProposal(readyAnswer(), map[string][]entry{"success": {{Text: "it is better than before", Said: "it is better than before"}}})
	got := refused(t, session.Session{}, vague, good, idea, `"it is better than before", which nobody can measure ("better")`)
	if s := texts(got.Proposal["success"]); !slices.Equal(s, []string{"No plant dies in a month"}) {
		t.Errorf("success %q", s)
	}
	if got, err := Round(t.Context(), newFake(t, vague, vague), &session.Session{}, idea); err == nil || got != nil {
		t.Errorf("two bad answers: got %+v, error %v", got, err)
	}
}

func TestProposalRulesRefused(t *testing.T) {
	const said = "Our team forgets"
	for name, tc := range map[string]struct {
		proposal map[string][]entry
		reason   string
	}{
		"unknown part":            {map[string][]entry{"cost": {{Text: "Much", Said: said}}}, `the part "cost"`},
		"none beside another":     {map[string][]entry{"depends": {{Text: "There is none", Said: said}, {Text: "The chat", Said: said}}}, "has other entries"},
		"alternative, no reason":  {map[string][]entry{"alternatives": {{Text: "A calendar", Said: said}}}, "without why_not"},
		"nobody said it":          {map[string][]entry{"impact": {{Text: "The list goes away", Said: "burn the list"}}}, `write "impact: The list goes away" into brief.assumptions`},
		"nobody said it, no word": {map[string][]entry{"impact": {{Text: "The list goes away"}}}, "without a word-for-word quote"},
	} {
		t.Run(name, func(t *testing.T) {
			refused(t, session.Session{}, withProposal(readyAnswer(), tc.proposal), readyAnswer(), completeIdea, tc.reason)
		})
	}

	t.Run("two questions", func(t *testing.T) {
		bad := asksFor("impact")
		bad.Questions = append(bad.Questions, question{Title: "What else", Text: "What does it need?", Recommended: "The chat.", AsksFor: []string{"depends"}})
		refused(t, session.Session{}, bad, asksFor("impact", "depends"), completeIdea, "all of them in one question")
	})
	t.Run("an assumption", func(t *testing.T) {
		a := withProposal(askAnswer(), map[string][]entry{"impact": {{Text: "The list goes away."}}})
		a.Brief.Assumptions = append(a.Brief.Assumptions, "impact: The list goes away")
		if got := play(t, newFake(t, a), inMode("guided"), completeIdea); len(got.Proposal["impact"]) != 1 {
			t.Errorf("proposal %+v", got.Proposal)
		}
	})
}

func TestNoAlternativesIsAnAnswer(t *testing.T) {
	sess := &session.Session{}
	first := asksFor("depends", "impact", "alternatives")
	first.Proposal = proposed()
	sess.Proposal = play(t, newFake(t, first), sess, completeIdea).Proposal
	if got := sess.MissingProposal(); !slices.Equal(got, []string{"depends", "impact", "alternatives"}) {
		t.Fatalf("missing %q", got)
	}

	second := withProposal(askAnswer(), map[string][]entry{"alternatives": {{Text: "there is none.", WhyNot: "x", Said: "There are no alternatives"}}})
	sess.Proposal = play(t, newFake(t, second), sess, "There are no alternatives, I looked.").Proposal
	if got := sess.Proposal["alternatives"]; !slices.Equal(got, []session.ProposalEntry{{Text: session.NoneText}}) {
		t.Errorf("stored %+v", got)
	}
	if got := sess.MissingProposal(); slices.Contains(got, "alternatives") {
		t.Errorf("missing %q", got)
	}

	// The model learns that it is answered, and asking again is refused.
	p := newFake(t, asksFor("alternatives"), asksFor("impact"))
	play(t, p, sess, "Go on")
	var data struct {
		Proposal map[string][]session.ProposalEntry `json:"proposal"`
		Missing  []string                           `json:"missing"`
	}
	if err := json.Unmarshal([]byte(p.requests[0].Prompt), &data); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(data.Missing, []string{"depends", "impact"}) || len(data.Proposal["alternatives"]) != 1 {
		t.Errorf("the model sees %+v", data)
	}
	if len(p.requests) != 2 || !strings.Contains(p.requests[1].Prompt, "asks for alternatives, which is answered already") {
		t.Errorf("%d requests, asking again was not refused", len(p.requests))
	}
}

func TestRoundWithoutProposalKeepsStored(t *testing.T) {
	stored := map[string][]session.ProposalEntry{"success": {{Text: "No plant dies in a month"}}, "alternatives": {{Text: "A calendar", WhyNot: "Nobody reads it"}}}
	for name, a := range map[string]answer{
		"no proposal": readyAnswer(),
		"empty parts": withProposal(readyAnswer(), map[string][]entry{"success": {}, "alternatives": {{Text: " "}}}),
	} {
		sess := &session.Session{Proposal: maps.Clone(stored)}
		got := play(t, newFake(t, a), sess, completeIdea)
		if !maps.EqualFunc(got.Proposal, stored, slices.Equal[[]session.ProposalEntry]) {
			t.Errorf("%s: %+v", name, got.Proposal)
		}
	}
	if got := play(t, newFake(t, readyAnswer()), &session.Session{}, completeIdea); got.Proposal == nil || len(got.Proposal) != 0 {
		t.Errorf("a session without one: %+v", got.Proposal)
	}

	sess := &session.Session{Proposal: maps.Clone(stored)}
	a := withProposal(readyAnswer(), map[string][]entry{"needs": proposed()["needs"]})
	if got := play(t, newFake(t, a), sess, completeIdea); len(got.Proposal) != 3 {
		t.Errorf("one new part: %+v", got.Proposal)
	}
	if !maps.EqualFunc(sess.Proposal, stored, slices.Equal[[]session.ProposalEntry]) {
		t.Errorf("the round changed the session: %+v", sess.Proposal)
	}
}

func TestAutonomousFillsProposal(t *testing.T) {
	good := withProposal(autonomousAnswer(), proposed())
	for part, text := range map[string]string{"depends": "The chat of the team", "impact": "The paper list goes away", "alternatives": "There is none"} {
		good.Proposal[part] = []entry{{Text: text}}
		good.Brief.Assumptions = append(good.Brief.Assumptions, part+": "+text)
		good.Reasons = append(good.Reasons, reason{part + ": " + text, "Nobody said more", "none"})
	}

	gap := good
	gap.Proposal = proposed()
	refused(t, *inMode("autonomous"), gap, good, completeIdea, "nothing in depends, impact, alternatives")
	noReason := good
	noReason.Reasons = autonomousAnswer().Reasons
	refused(t, *inMode("autonomous"), noReason, good, completeIdea, "has no reason")

	sess := inMode("autonomous")
	got := play(t, newFake(t, good), sess, completeIdea)
	sess.Proposal = got.Proposal
	if missing := sess.MissingProposal(); len(missing) != 0 || len(got.Questions) != 0 {
		t.Errorf("missing %q, questions %+v", missing, got.Questions)
	}
	if want := "impact: The paper list goes away. Why: Nobody said more"; !slices.Contains(got.Brief.Assumptions, want) {
		t.Errorf("assumptions %q lack %q", got.Brief.Assumptions, want)
	}
}

// The schema and the prompt are written by hand, so they could drift from the parts.
func TestProposalInSchemaAndPrompt(t *testing.T) {
	var schema struct {
		Properties struct {
			Proposal struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					Items struct {
						Required []string `json:"required"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"proposal"`
			Questions struct {
				Items struct {
					Properties struct {
						AsksFor struct {
							Items struct {
								Enum []string `json:"enum"`
							} `json:"items"`
						} `json:"asks_for"`
					} `json:"properties"`
				} `json:"items"`
			} `json:"questions"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(answerSchema, &schema); err != nil {
		t.Fatal(err)
	}
	parts := session.ProposalParts()
	if got := schema.Properties.Proposal.Required; !slices.Equal(got, parts) {
		t.Errorf("required %q", got)
	}
	if got := schema.Properties.Questions.Items.Properties.AsksFor.Items.Enum; !slices.Equal(got, parts) {
		t.Errorf("asks_for %q", got)
	}
	for _, part := range parts {
		if got := schema.Properties.Proposal.Properties[part].Items.Required; !slices.Equal(got, []string{"text", "why_not", "said"}) {
			t.Errorf("%s: required %q", part, got)
		}
		if !strings.Contains(systemPrompt, "- `"+part+"`: ") {
			t.Errorf("the prompt does not explain %s", part)
		}
	}
	if !strings.Contains(systemPrompt, `"`+session.NoneText+`"`) {
		t.Error("the prompt does not name the text for nothing")
	}
}

// The only entry of a part can go away without another in its place, and the part is missing then.
func TestEntryIsTakenBack(t *testing.T) {
	const (
		idea = "Forget that, the paper list stays."
		text = "The paper list goes away"
		mark = "impact: " + text
	)
	empty := map[string][]entry{"impact": {}}
	back := func(quote string) []session.Replacement { return []session.Replacement{{Old: mark, Quote: quote}} }
	stored := func(mode string, assumptions ...string) *session.Session {
		return &session.Session{
			Mode:     mode,
			Brief:    session.Brief{Assumptions: assumptions},
			Proposal: map[string][]session.ProposalEntry{"impact": {{Text: text}}, "success": {{Text: "No plant dies in a month"}}},
		}
	}
	assume := func(a *answer) { a.Brief.Assumptions = append(a.Brief.Assumptions, mark) }

	for name, tc := range map[string]struct {
		sess     *session.Session
		proposal map[string][]entry
		change   func(a *answer)
		stays    bool
	}{
		"assumption dropped":            {stored("guided", mark), empty, func(*answer) {}, false},
		"assumption with a reason":      {stored("assisted", mark+". Why: It is usual"), empty, func(*answer) {}, false},
		"assumption kept":               {stored("guided", mark), empty, assume, true},
		"assumption without a proposal": {stored("guided", mark), nil, func(*answer) {}, true},
		"assumption confirmed": {stored("guided", mark), empty, func(a *answer) {
			a.Brief.Decisions = append(a.Brief.Decisions, decided(text, "", "the paper list"))
		}, true},
		"words of the person": {stored("guided"), empty, func(a *answer) { a.Replaced = back("Forget that") }, false},
		"only left out":       {stored("guided"), empty, func(*answer) {}, true},
	} {
		t.Run(name, func(t *testing.T) {
			a := withProposal(readyAnswer(), tc.proposal)
			a.Brief.Decisions = nil
			tc.change(&a)
			got := play(t, newFake(t, a), tc.sess, idea)
			after := session.Session{Proposal: got.Proposal}
			if stays := !slices.Contains(after.MissingProposal(), "impact"); stays != tc.stays {
				t.Errorf("stays %v, want %v: %+v", stays, tc.stays, got.Proposal)
			}
			if len(got.Proposal["success"]) != 1 {
				t.Errorf("another part changed: %+v", got.Proposal)
			}
		})
	}

	good := withProposal(readyAnswer(), empty)
	good.Brief.Decisions = nil
	good.Replaced = back("Forget that")
	for name, tc := range map[string]struct {
		change func(a *answer)
		reason string
	}{
		"no quote":    {func(a *answer) { a.Replaced = back("burn it") }, "no word-for-word quote of new_message for \"" + mark},
		"still there": {func(a *answer) { a.Proposal = map[string][]entry{"impact": {{Text: text}}} }, "still in proposal.impact"},
	} {
		t.Run(name, func(t *testing.T) {
			bad := good
			tc.change(&bad)
			refused(t, *stored("guided"), bad, good, idea, tc.reason)
		})
	}

	t.Run("autonomous fills it again", func(t *testing.T) {
		bad := autonomousAnswer()
		bad.Proposal = map[string][]entry{"needs": proposed()["needs"], "depends": {{Text: session.NoneText}}, "alternatives": {{Text: session.NoneText}}}
		for _, part := range []string{"depends", "alternatives"} {
			none := part + ": " + session.NoneText
			bad.Brief.Assumptions = append(bad.Brief.Assumptions, none)
			bad.Reasons = append(bad.Reasons, reason{none, "Nobody said more", "none"})
		}
		good := bad
		good.Proposal = maps.Clone(bad.Proposal)
		good.Proposal["impact"] = []entry{{Text: "The paper list stays", Said: "the paper list stays"}}
		sess := *stored("autonomous", mark)
		sess.Messages = []session.Message{{Role: rolePerson, Text: completeIdea}}
		refused(t, sess, bad, good, idea, "nothing in impact")
	})
}
