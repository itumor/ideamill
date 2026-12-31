package tracker

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/jira"
)

const testCommit = "0123456789abcdef0123456789abcdef01234567"

// scenario carries the first criterion of each ticket.
func scenario(id string, tickets ...string) plan.Scenario {
	s := plan.Scenario{
		ID: id, Name: "case " + id, Given: []string{"given " + id}, When: []string{"when " + id},
		Then: []string{"then " + id, "more " + id}, Test: "look at " + id,
	}
	for _, key := range tickets {
		s.Of = append(s.Of, plan.Criterion{Ticket: key, Text: "one"})
	}
	return s
}

// withSpec gives the session a specification with a design, evidence and checked assumptions. t1 is about the store,
// t2 about the bell and t3 about the page.
func withSpec(t *testing.T, s Session, change func(*session.Session, *plan.Spec)) {
	t.Helper()
	p := testPlan()
	for i, about := range []string{"page", "bell", "store"} {
		p.Tickets[i].Goal = "Somebody uses the " + about
		p.Tickets[i].NotIn = []string{"An app", "Not the work beside the " + about}
	}
	p.Tickets[2].Open = []string{"How long does the store keep a plant?"}
	spec := plan.Spec{Last: 4, Requirements: []plan.Requirement{
		{ID: "R1", Epic: "e1", Name: "Keep plants", Kind: "security", Text: "The store SHALL keep plants.", From: []int{1, 3},
			Scenarios: []plan.Scenario{scenario("R1.1", "t1"), scenario("R1.2", "t2")}},
		{ID: "R2", Epic: "e1", Name: "Ring", Kind: "functional", Text: "The bell SHALL ring.", From: []int{2},
			Scenarios: []plan.Scenario{scenario("R2.1", "t2")}},
		{ID: "R3", Epic: "e2", Name: "Show", Kind: "functional", Text: "The page SHALL show it.", Scenarios: []plan.Scenario{scenario("R3.1", "t3")}},
	}, Design: &plan.Design{
		Depth: plan.DepthDeep,
		Parts: []plan.DesignPart{
			{Topic: plan.TopicCurrentState, Text: "There is one program."},
			{Topic: plan.TopicArchitecture, Text: "All parts share one process."},
			{Topic: plan.TopicData, Text: "The bell has two states."},
			{Topic: plan.TopicSecurity, Text: "Only the owner reads the store."},
		},
		Decisions: []plan.DesignDecision{
			{What: "The store is a file", Why: "Nothing to install", Alternatives: []string{"A database"}, Evidence: []string{"E1"}},
			{What: "The bell is a sound", Why: "Everybody hears it", Alternatives: []string{"A lamp"}},
		},
	}}
	update(t, s, func(x *session.Session) {
		x.Brief.Assumptions = []string{"plants are few", "the bell is loud", "disks are big", "nobody needs this one"}
		x.Brief.OutOfScope = []string{"Selling plants"}
	})
	ids := map[string]string{}
	for id, statement := range get(t, s).Statements {
		if !statement.Gone && statement.Kind == session.KindAssumption {
			ids[statement.Text] = id
		}
	}
	number := func(text string) (n int) {
		if _, err := fmt.Sscanf(ids[text], "S%d", &n); err != nil {
			t.Fatalf("%q has no number: %v", text, err)
		}
		return n
	}
	spec.Requirements[0].From = []int{number("plants are few"), number("disks are big")}
	spec.Requirements[1].From = []int{number("the bell is loud")}
	hash := plan.Hash(p)
	update(t, s, func(x *session.Session) {
		x.DesignCode[hash] = session.DesignCode{Plan: hash, Repo: testRepo, Commit: testCommit, Evidence: []session.Evidence{
			{ID: "E1", File: "cmd/disk.go", Line: 12, Quote: "func write()", Says: "It writes files"},
			{ID: "E2", File: "sound.go", Line: 7, Quote: "func play()", Says: "It plays the bell"},
		}}
		x.Checks[ids["plants are few"]] = session.Check{State: session.CheckRefuted, Evidence: []session.Proof{
			{Repo: testRepo, File: "limit.go", Line: 3, Quote: "max = 9000", Says: "There can be many", Hash: "abc123"},
		}}
		if change != nil {
			change(x, &spec)
		}
		x.Specs[hash] = spec
	})
	approve(t, s, p)
}

// bodies returns the texts of the published issues by key.
func bodies(t *testing.T, h *hub, s Session) map[string]string {
	t.Helper()
	found := map[string]string{}
	for _, i := range h.issues {
		found[markedKey(s.ID, i.Body)] = i.Body
	}
	return found
}

// published returns the texts of a new session with a specification.
func published(t *testing.T, change func(*session.Session, *plan.Spec)) map[string]string {
	t.Helper()
	h := newHub(t)
	s, _ := newSession(t)
	withSpec(t, s, change)
	publish(t, h, s)
	return bodies(t, h, s)
}

// section returns what stands below a heading of a body, or "" without the heading.
func section(body, heading string) string {
	_, rest, _ := strings.Cut("\n"+body, "\n## "+heading+"\n")
	text, _, _ := strings.Cut(rest, "\n## ")
	return text
}

func wantIn(t *testing.T, name, text string, want ...string) {
	t.Helper()
	for _, one := range want {
		if !strings.Contains(text, one) {
			t.Errorf("%s has no %q:\n%s", name, one, text)
		}
	}
}

func wantNotIn(t *testing.T, name, text string, bad ...string) {
	t.Helper()
	for _, one := range bad {
		if strings.Contains(text, one) {
			t.Errorf("%s has %q:\n%s", name, one, text)
		}
	}
}

func TestIssueCanBeBuiltAlone(t *testing.T) {
	all := published(t, nil)
	t1, t2, t3 := all["t1"], all["t2"], all["t3"]
	wantIn(t, "Requirements", section(t1, "Requirements"), "R1 Keep plants", "The store SHALL keep plants.",
		"- R1.1 case R1.1: GIVEN given R1.1 WHEN when R1.1 THEN then R1.1 AND more R1.1 (Check: look at R1.1)", "in other tickets: R1.2")
	wantNotIn(t, "Requirements", section(t1, "Requirements"), "R2", "when R1.2")
	wantIn(t, "Context", section(t1, "Context"), "There is one program.", "E1, cmd/disk.go, line 12, commit "+testCommit, "It writes files", "func write()",
		"limit.go, line 3", "abc123")
	wantNotIn(t, "Context", section(t1, "Context"), "sound.go")
	wantIn(t, "Guidance", section(t1, "Guidance"), "The store is a file. Why: Nothing to install. Not taken: A database. Code: E1", "All parts share one process.")
	wantNotIn(t, "Guidance", section(t1, "Guidance"), "bell", "Only the owner")
	wantIn(t, "Security", section(t1, "Security"), "R1 is a requirement about security", "Only the owner reads the store.")
	for key, body := range map[string]string{"t1": t1, "t2": t2, "t3": t3} {
		done, _, _ := strings.Cut(section(body, "Definition of done"), "<!--")
		first, _, _ := strings.Cut(section(t1, "Definition of done"), "<!--")
		if strings.Count(done, "\n- ") != 4 || done != first {
			t.Errorf("%s has the definition of done %q", key, done)
		}
	}
	wantIn(t, "Guidance of t2", section(t2, "Guidance"), "The bell is a sound", "The bell has two states.")
	wantNotIn(t, "Guidance of t3", section(t3, "Guidance"), "The store is a file", "The bell")
	wantIn(t, "Context of t2", section(t2, "Context"), "sound.go")

	// A part without content is not there.
	wantNotIn(t, "t3", t3, "## Security", "## Open questions", "## Assumptions", "## Left out")
	bare := published(t, func(x *session.Session, spec *plan.Spec) {
		spec.Design = nil
		x.DesignCode, x.Checks = map[string]session.DesignCode{}, map[string]session.Check{}
	})
	wantNotIn(t, "an issue without a design", bare["t3"], "## Context", "## Guidance", "## Security")
	wantIn(t, "an issue without a design", bare["t3"], "## Requirements", "## Definition of done")
}

// The code of a repo is only shown in that repo.
func TestCodeOfAnotherRepoIsNotPublished(t *testing.T) {
	all := published(t, func(x *session.Session, _ *plan.Spec) {
		for hash, code := range x.DesignCode {
			code.Repo = "octo/secret"
			x.DesignCode[hash] = code
		}
	})
	for _, key := range []string{"t1", "t2", "t3"} {
		wantNotIn(t, key, all[key], "disk.go", "sound.go", "func write", "There is one program", "Code: ")
	}
}

func TestIssueSaysWhatHappensToAnExistingRequirement(t *testing.T) {
	all := published(t, func(_ *session.Session, spec *plan.Spec) {
		r := &spec.Requirements[2]
		r.Change, r.Spec, r.Reason, r.Migration = plan.Removed, "pages", "Nobody looks", "Use the bell"
	})
	wantIn(t, "Requirements", section(all["t3"], "Requirements"), "takes a requirement away", "Nobody looks", "Use the bell")
	wantIn(t, "the epic", section(all["e2"], "Requirements"), "R3 Show (removed)")
}

func TestIssueNamesOnlyItsOwnAssumptions(t *testing.T) {
	all := published(t, nil)
	first, second := section(all["t1"], "Assumptions"), section(all["t2"], "Assumptions")
	wantIn(t, "t1", first, "(refuted by the code): plants are few", "(not checked): disks are big")
	wantNotIn(t, "t1", first, "bell", "nobody needs")
	wantIn(t, "t2", second, "plants are few", "(not checked): the bell is loud") // it builds R1.2 too
	wantNotIn(t, "t2", second, "nobody needs")
	wantNotIn(t, "t3", all["t3"], "## Assumptions")

	// Without a shared requirement neither names one of the other.
	apart := published(t, func(_ *session.Session, spec *plan.Spec) {
		spec.Requirements[0].Scenarios = spec.Requirements[0].Scenarios[:1]
	})
	wantNotIn(t, "t2", section(apart["t2"], "Assumptions"), "plants are few", "disks are big")
	wantIn(t, "t2", section(apart["t2"], "Assumptions"), "the bell is loud")
}

func TestIssueHasItsOpenQuestions(t *testing.T) {
	all := published(t, nil)
	wantIn(t, "t1", section(all["t1"], "Open questions"), "- How long does the store keep a plant?")
	wantNotIn(t, "t2", all["t2"], "Open questions", "How long")
}

func TestLongIssueKeepsRequirementsAndCriteria(t *testing.T) {
	long := strings.Repeat("store ", maxBody/6+1)
	kept := func(t *testing.T, body string) {
		t.Helper()
		wantIn(t, "Requirements", section(body, "Requirements"), "R1 Keep plants", "The store SHALL keep plants.", "R1.1 case")
		wantIn(t, "Done when", section(body, "Done when"), "- [ ] one\n- [ ] two")
		if n := gitHub.length(body); n > maxBody {
			t.Errorf("the text has %d characters", n)
		}
	}
	guidance := published(t, func(_ *session.Session, spec *plan.Spec) { spec.Design.Decisions[0].Why = long })["t1"]
	kept(t, guidance)
	wantNotIn(t, "the issue", guidance, "\n## Guidance")
	wantIn(t, "the issue", guidance, "\n## Context", "It has no Guidance.")

	both := published(t, func(_ *session.Session, spec *plan.Spec) {
		spec.Design.Decisions[0].Why, spec.Design.Parts[0].Text = long, long
	})["t1"]
	kept(t, both)
	wantNotIn(t, "the issue", both, "\n## Guidance", "\n## Context")
	wantIn(t, "the issue", both, "It has no Guidance and no Context.", "Only the owner reads the store.")

	// Requirements are never cut: such a text is refused before the first call.
	h := newHub(t)
	s, _ := newSession(t)
	withSpec(t, s, func(_ *session.Session, spec *plan.Spec) { spec.Requirements[0].Text = long })
	if _, err := Publish(t.Context(), h, s, false); err == nil || h.calls != 0 {
		t.Errorf("got %v after %d calls", err, h.calls)
	}
}

// Jira allows less than GitHub.
func TestLongIssueInJira(t *testing.T) {
	j, s, _ := newJira(t, false)
	withSpec(t, s, func(_ *session.Session, spec *plan.Spec) {
		spec.Design.Decisions[0].Why = strings.Repeat("store ", jira.MaxText/6+1)
	})
	publishJira(t, j, s)
	sess := get(t, s)
	spec := specifiedIn(sess, plan.Hash(*sess.Plan))
	body := inJira.aloneBody(spec, sess.Plan.Tickets[2], nil, nil)
	wantIn(t, "the issue", body, "longer than Jira allows. It has no Guidance.", "R1 Keep plants")
}

func TestEvidenceInIssueIsHarmless(t *testing.T) {
	const bad = "ask @octocat, fixes #1, GH-2\n## Bad\n<!-- x -->\nhttps://github.com/o/r/issues/3"
	all := published(t, func(x *session.Session, spec *plan.Spec) {
		for hash, code := range x.DesignCode {
			code.Evidence = []session.Evidence{{ID: "E1", File: "@octocat/#1.go", Line: 1, Quote: bad, Says: bad}}
			x.DesignCode[hash] = code
		}
		for id, check := range x.Checks {
			check.Evidence[0].File, check.Evidence[0].Quote, check.Evidence[0].Says = "@octocat/#1.go", bad, bad
			x.Checks[id] = check
		}
		for i := range spec.Design.Parts {
			spec.Design.Parts[i].Text = bad + "\n- " + bad
		}
		spec.Design.Decisions[0].What, spec.Requirements[0].Name, spec.Requirements[0].Text = bad, bad, bad+" SHALL"
		spec.Requirements[0].Scenarios[0].When = []string{bad}
	})
	body := all["t1"]
	wantIn(t, "Context", section(body, "Context"), "@"+z+"octocat", "#"+z+"1")
	if found := regexp.MustCompile(`(?i)@\w|#\d|GH-\d|issues/\d`).FindString(body); found != "" {
		t.Errorf("the issue has %q:\n%s", found, body)
	}
	if strings.Count(body, "<!--") != 1 || strings.Contains(body, "\n## Bad") {
		t.Errorf("the evidence changes the form of the issue:\n%s", body)
	}
	if found := regexp.MustCompile(`(?i)@\w|#\d`).FindString(all["e1"]); found != "" {
		t.Errorf("the epic has %q", found)
	}
}

func TestPlanWithoutSpecificationIsPublishedAsBefore(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	// The specification of another plan does not count.
	update(t, s, func(x *session.Session) { x.Specs["other"] = plan.Spec{Last: 1} })
	publish(t, h, s)
	all, p := bodies(t, h, s), testPlan()
	number := func(key string) string { return fmt.Sprintf("#%d", get(t, s).Issues[key].Number) }
	waits := map[string][]string{"t1": nil, "t2": {number("t1")}, "t3": {number("t1"), number("t2")}}
	for _, ticket := range p.Tickets {
		if want := ticketBody(s.ID, ticket, waits[ticket.Key], []string{"one user"}); all[ticket.Key] != want {
			t.Errorf("%s is\n%s\nwant\n%s", ticket.Key, all[ticket.Key], want)
		}
	}
	const epic = "## Goal\n\ngoal\n\n## Milestone\n\nFirst: it runs\n\n"
	if want := epic + marker(s.ID, "e1"); all["e1"] != want {
		t.Errorf("the epic is\n%s\nwant\n%s", all["e1"], want)
	}
}

func TestEpicNamesItsRequirements(t *testing.T) {
	all := published(t, nil)
	wantIn(t, "e1", section(all["e1"], "Requirements"), "- R1 Keep plants", "- R2 Ring")
	wantNotIn(t, "e1", all["e1"], "R3")
	left := section(all["e1"], "Not in this epic")
	wantIn(t, "e1", left, "- Selling plants", "- An app")
	wantNotIn(t, "e1", left, "beside the") // only one of its tickets leaves it out
}

func TestPublishAgainWithSpecification(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	withSpec(t, s, nil)
	publish(t, h, s)
	h.writes = nil
	for range 5 { // the texts are the same each time
		if r := publish(t, h, s); len(h.writes) != 0 || len(r.Updated) != 0 {
			t.Fatalf("published again with %v", h.writes)
		}
	}

	issues := get(t, s).Issues
	mine := h.issue(issues["t2"].Number)
	mine.Body = "My words\n" + mine.Body
	before := mine.Body
	withSpec(t, s, func(_ *session.Session, spec *plan.Spec) {
		spec.Requirements[0].Text = "The store SHALL keep all plants."
	})
	r := publish(t, h, s)
	if keys(r.Updated) != "t1" || keys(r.Edited) != "t2" || len(r.Created) != 0 || mine.Body != before {
		t.Errorf("updated %q, edited %q, created %q", keys(r.Updated), keys(r.Edited), keys(r.Created))
	}
	wantIn(t, "t1", h.issue(issues["t1"].Number).Body, "keep all plants")
}

// A plan that was published without a specification gets the new texts when it has one.
func TestSpecificationUpdatesOlderIssues(t *testing.T) {
	h := newHub(t)
	s, _ := newSession(t)
	publish(t, h, s)
	withSpec(t, s, nil)
	r := publish(t, h, s)
	got := strings.Fields(keys(r.Updated))
	slices.Sort(got)
	if strings.Join(got, " ") != "e1 e2 t1 t2 t3" || len(h.issues) != 5 {
		t.Errorf("updated %v, %d issues", got, len(h.issues))
	}
}
