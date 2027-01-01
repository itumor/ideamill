package bench

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/demo"
	"github.com/itumor/ideamill/internal/design"
	"github.com/itumor/ideamill/internal/evidence"
	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	makeplan "github.com/itumor/ideamill/internal/plan/make"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/quality/loop"
	"github.com/itumor/ideamill/internal/quality/review"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/requirements"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/trace"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	// targetScore is written down here, so that a lower threshold in the rubric does not lower the target.
	targetScore = 90
	// wayRounds is how many improvements a case may take, as many as the server allows by default.
	wayRounds = 3
)

// extras is what a case of the benchmark lacks for the whole way. It stands in way/<case>.json, because the benchmark
// stops after the requirements and refuses fields and answers that it does not use.
type extras struct {
	Proposal map[string][]session.ProposalEntry `json:"proposal"` // what the brief does not say, such as the success criteria
	Sources  map[string][]int                   `json:"sources"`  // name of a recorded requirement -> numbers of its statements
	Files    repoFiles                          `json:"files"`    // of the repo, by path

	// What the model answers in each step, in order. Improve is asked only if the gate is closed.
	Evidence    []json.RawMessage `json:"evidence"`
	Assumptions []json.RawMessage `json:"assumptions"`
	Design      []json.RawMessage `json:"design"`
	Review      []json.RawMessage `json:"review"` // also those after an improvement
	Improve     []json.RawMessage `json:"improve"`
}

func extrasOf(t *testing.T, name string) extras {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("way", name+".json"))
	if err != nil {
		t.Fatalf("each case needs its answers for the rest of the way: %v", err)
	}
	var x extras
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&x); err != nil {
		t.Fatalf("read way/%s.json: %v", name, err)
	}
	return x
}

// stopsAtGate reports whether the specification of the case must not get through while its questions are open.
func stopsAtGate(c Case) bool {
	return c.Kind == KindIncompleteIdea || c.Kind == KindContradictingWishes
}

func goodCases(t *testing.T) []Case {
	t.Helper()
	return slices.DeleteFunc(allCases(t), stopsAtGate)
}

// walked is a case at the end of the way.
type walked struct {
	wanted []plan.Criterion // what the recorded plan promises, whatever became of it on the way
	rubric *quality.Rubric

	sess      *session.Session
	questions []session.Question // of the first round of the interview
	stop      string             // why improving ended
	rounds    int                // improvements that were tried
	files     []openspec.File
	filesErr  error
	issues    map[string]string // key of a ticket -> the text of its issue

	hub    *demo.GitHub
	client *github.Client
	handle tracker.Session
}

// walk takes the case the whole way, as the server does step by step. With skip the person leaves the questions of the
// first round open and goes on all the same. A case that stops at the gate is not published.
func walk(t *testing.T, c Case, skip bool) *walked {
	t.Helper()
	ctx, x := t.Context(), extrasOf(t, c.Name)
	must := func(step string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %s: %v", c.Name, step, err)
		}
	}
	rubric := embeddedRubric(t)
	w := &walked{wanted: criteriaIn(t, c), rubric: &rubric, issues: map[string]string{}}
	store, err := session.NewStore(t.TempDir())
	must("open the store", err)
	sess, err := store.Create(c.Name, "guided", c.Repo)
	must("create the session", err)
	w.sess, w.handle = sess, tracker.Session{Store: store, ID: sess.ID}

	if c.Repo != "" {
		content := session.RepoContent{Names: slices.Sorted(maps.Keys(x.Files)), Facts: []session.Fact{}}
		if c.Content != nil {
			content = *c.Content
		}
		sess.Repos[c.Repo] = content
	}
	recordedCase := &recorded{answers: withSources(t, c, x.Sources)}

	// Interview or brief.
	if c.Brief != nil {
		sess.Brief = *c.Brief
		sess.NumberStatements(session.NoMessage, nil)
	}
	for i, text := range c.Messages {
		round, err := interview.Round(ctx, recordedCase, sess, text)
		must("interview", err)
		message := len(sess.Messages)
		sess.Messages = append(sess.Messages, round.Messages...)
		sess.Questions, sess.Brief = round.Questions, round.Brief
		sess.NumberStatements(message, round.Replaced)
		sess.Quotes, sess.Proposal = round.Quotes, round.Proposal
		if i == 0 {
			w.questions = round.Questions
		}
	}
	if skip {
		sess.Questions = slices.Clone(w.questions)
	}
	for part, entries := range x.Proposal {
		sess.Proposal[part] = entries
	}

	// Plan.
	made, err := makeplan.PlanFor(ctx, recordedCase, sess)
	must("plan", err)
	sess.Plan, sess.Stage = &made.Plan, session.StagePlanned
	hash := plan.Hash(made.Plan)

	// Reading: the code, and what it says about the assumptions.
	read, checked := &recorded{answers: x.Evidence}, &recorded{answers: x.Assumptions}
	var reader evidence.Reader
	if c.Repo != "" {
		reader = x.Files
		code, err := evidence.Collect(ctx, read, x.Files, sess, false)
		must("read the code", err)
		sess.Code[c.Repo] = code
	}
	sess.Checks, err = evidence.CheckAssumptions(ctx, checked, reader, sess, false)
	must("check the assumptions", err)

	// Requirements and design.
	spec, err := requirements.Write(ctx, recordedCase, sess)
	must("requirements", err)
	sess.Specs[hash] = spec
	designed := &recorded{answers: x.Design}
	written, code, err := design.Write(ctx, designed, sess)
	must("design", err)
	spec.Design = &written
	sess.Specs[hash], sess.DesignCode[hash] = spec, code
	sess.LastScenarios = plan.LastScenarios(sess.LastScenarios, spec)
	sess.RaiseCritical(made.Plan, spec)

	// Review and improvement.
	reviewer, improver := &recorded{answers: x.Review}, &recorded{answers: x.Improve}
	found, err := review.Review(ctx, reviewer, sess, quality.Check(quality.Input{Session: sess}, *w.rubric, nil).Findings)
	must("review", err)
	sess.Reviews[plan.HashSpec(spec)] = session.Review{Plan: hash, Findings: found}
	better, err := loop.Run(ctx, sess, loop.Settings{Writer: improver, Reviewer: reviewer, Rubric: *w.rubric, Rounds: wayRounds})
	must("improvement", err)
	must("improvement", better.Problem)
	w.stop, w.rounds = better.Revision.Stop, better.Revision.Rounds
	takeBest(sess, better)

	for step, left := range map[string]*recorded{
		"the case": recordedCase, "evidence": read, "assumptions": checked, "design": designed, "review": reviewer, "improve": improver,
	} {
		if len(left.answers) > 0 {
			t.Errorf("%s: %d recorded answers of %s are left over", c.Name, len(left.answers), step)
		}
	}

	w.writeFiles()
	if !skip {
		w.publish(t, c.Repo)
	}
	return w
}

// takeBest puts the best revision into the session, as the server stores it.
func takeBest(sess *session.Session, better *loop.Result) {
	hash := plan.Hash(better.Plan)
	sess.Plan, sess.Specs[hash] = &better.Plan, better.Spec
	if better.HasCode {
		sess.DesignCode[hash] = better.Code
	}
	if better.Review != nil {
		sess.Reviews[plan.HashSpec(better.Spec)] = *better.Review
	}
	sess.LastScenarios = plan.LastScenarios(sess.LastScenarios, better.Spec)
	sess.RaiseCritical(better.Plan, better.Spec)
	sess.Questions = append(sess.Questions, better.Questions...)
}

func (w *walked) spec() plan.Spec { return w.sess.Specs[plan.Hash(*w.sess.Plan)] }

func (w *walked) writeFiles() {
	s, hash := w.sess, plan.Hash(*w.sess.Plan)
	w.files, w.filesErr = openspec.SpecFilesWithDesignAndExisting(s.ID, s.Brief, *s.Plan, plan.Complete(*s.Plan, w.spec()), s.Statements,
		s.Proposal, s.Checks, s.DesignCode[hash], s.Code[s.Repo].Specs)
}

// publish approves the plan and writes its issues to a GitHub in memory. That one knows only demo.Repo, so the repo of
// the case stands for it there. An idea without a repo is published to demo.Repo itself.
func (w *walked) publish(t *testing.T, repo string) {
	t.Helper()
	w.hub = demo.NewGitHub()
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if below, ok := strings.CutPrefix(r.URL.Path, "/repos/"+repo); ok && repo != "" {
			r.URL.Path, r.URL.RawPath = "/repos/"+demo.Repo+below, ""
		}
		w.hub.ServeHTTP(rw, r)
	}))
	t.Cleanup(server.Close)
	var err error
	if w.client, err = github.New("made-up", github.WithBaseURL(server.URL), github.WithWritePause(0)); err != nil {
		t.Fatal(err)
	}
	if repo == "" {
		w.sess.Repo = demo.Repo
	}
	w.sess.Stage = session.StageApproved
	w.sess.Approvals[plan.Hash(*w.sess.Plan)] = time.Now().UTC()
	w.save(t)
	if _, err := tracker.Publish(t.Context(), w.client, w.handle, false); err != nil {
		t.Fatal(err)
	}
	if w.sess, err = w.handle.Store.Get(w.handle.ID); err != nil {
		t.Fatal(err)
	}
	texts := map[int]string{}
	for _, issue := range w.hub.Issues() {
		texts[issue.Number] = issue.Body
	}
	for _, ticket := range w.sess.Plan.Tickets {
		w.issues[ticket.Key] = texts[w.sess.Issues[ticket.Key].Number]
	}
	if repo == "" {
		w.sess.Repo = "" // the idea is judged as it was before it got a place
	}
}

func (w *walked) save(t *testing.T) {
	t.Helper()
	if _, err := w.handle.Store.Update(w.handle.ID, func(v *session.Session) error { *v = *w.sess; return nil }); err != nil {
		t.Fatal(err)
	}
}

func (w *walked) score() quality.Report {
	present, _ := w.sess.PresentReview()
	return quality.Check(quality.Input{Session: w.sess}, *w.rubric, review.ForQuality(present))
}

// failed returns the names of the mandatory checks that fail.
func (w *walked) failed() []string {
	var names []string
	for _, check := range quality.MandatoryChecks(w.sess, w.rubric) {
		if !check.OK {
			names = append(names, check.Name)
		}
	}
	return names
}

// misses returns every target of a good case that the end of the way does not meet, as sentences. A criterion that got
// lost is named with its words.
func (w *walked) misses() []string {
	var misses []string
	miss := func(format string, args ...any) { misses = append(misses, fmt.Sprintf(format, args...)) }

	for _, c := range w.wanted {
		if where := w.lostAt(c); where != "" {
			miss("the criterion %q of the ticket %q got lost: %s", c.Text, c.Ticket, where)
		}
	}

	links := trace.Of(w.sess)
	for _, r := range w.spec().Requirements {
		if !slices.ContainsFunc(links.Links, func(l trace.Link) bool { return l.Requirement == r.ID }) {
			miss("the trace does not have %s", r.ID)
		}
	}
	for _, l := range links.Links {
		if l.Requirement != "" && (l.Ticket == "" || l.Test == "") {
			miss("%s %s leads to the ticket %q and the test %q, and needs both", l.Requirement, l.Scenario, l.Ticket, l.Test)
		}
	}
	if links.Covered != links.Needed {
		miss("only %d of %d confirmed statements lead to a ticket and a test", links.Covered, links.Needed)
	}
	for _, gap := range links.Gaps {
		miss("the trace has a gap: %s", gap.Text)
	}
	if w.filesErr != nil {
		miss("the OpenSpec files are not valid: %v", w.filesErr)
	}
	if report := w.score(); report.Score < targetScore {
		miss("the score is %d, and at least %d are needed: %+v", report.Score, targetScore, report.Findings)
	}
	for _, check := range quality.MandatoryChecks(w.sess, w.rubric) {
		for _, reason := range check.Reasons {
			miss("the gate is closed by the check %q at %s: %s", check.Name, reason.Place, reason.Text)
		}
	}
	return misses
}

// lostAt returns the first place on the way where the criterion is missing, or "".
func (w *walked) lostAt(c plan.Criterion) string {
	if !slices.ContainsFunc(w.sess.Plan.Tickets, func(t plan.Ticket) bool { return t.Key == c.Ticket && slices.Contains(t.Acceptance, c.Text) }) {
		return "the ticket does not have it"
	}
	r, s, ok := w.carrierOf(c)
	if !ok {
		return "no scenario that the model wrote carries it"
	}
	if !w.inFiles(r, s) {
		return "the OpenSpec files do not have " + s.ID
	}
	if body := w.issues[c.Ticket]; !strings.Contains(string(textOf(body)), string(textOf(c.Text))) || !strings.Contains(body, s.ID+" ") {
		return "the issue of the ticket does not have it with " + s.ID
	}
	return ""
}

// carrierOf returns the requirement and the scenario that carry the criterion. Plain ones do not count: Go wrote them.
func (w *walked) carrierOf(c plan.Criterion) (plan.Requirement, plan.Scenario, bool) {
	for _, r := range w.spec().Requirements {
		for _, s := range r.Scenarios {
			if !s.Plain && slices.Contains(s.Of, c) {
				return r, s, true
			}
		}
	}
	return plan.Requirement{}, plan.Scenario{}, false
}

// inFiles reports whether the spec.md of the epic has the requirement by its number with every result of the scenario,
// and traceability.md the number of the scenario.
func (w *walked) inFiles(r plan.Requirement, s plan.Scenario) bool {
	specified, listed := false, false
	for _, f := range w.files {
		switch {
		case strings.HasSuffix(f.Name, "/specs/"+r.Folder()+"/spec.md"):
			for _, section := range strings.Split(f.Text, "\n### Requirement:")[1:] {
				text := string(textOf(strings.ReplaceAll(section, "&lt;", "<")))
				specified = specified || strings.Contains(section, "<!-- "+r.ID+" -->") &&
					!slices.ContainsFunc(s.Then, func(step string) bool { return !strings.Contains(text, string(textOf(step))) })
			}
		case strings.HasSuffix(f.Name, "/traceability.md"):
			listed = strings.Contains(f.Text, "| "+s.ID+" ")
		}
	}
	return specified && listed
}

// criteriaIn returns the criteria of the tickets in the recorded answers of the case. They are read there and not from the
// plan that was made, because that one cannot tell what it lost.
func criteriaIn(t *testing.T, c Case) []plan.Criterion {
	t.Helper()
	var all []plan.Criterion
	for _, answer := range c.Answers {
		var a struct{ Tickets []plan.Ticket }
		if err := json.Unmarshal(answer, &a); err != nil {
			t.Fatal(err)
		}
		for _, ticket := range a.Tickets {
			for _, text := range ticket.Acceptance {
				all = append(all, plan.Criterion{Ticket: ticket.Key, Text: text})
			}
		}
	}
	if len(all) == 0 {
		t.Fatalf("%s has no criterion", c.Name)
	}
	return all
}

// withSources returns the answers of the case, in which each requirement names its statements. The cases that start from a
// brief leave them out. Each name has to belong to a requirement, so that a misspelled one is noticed.
func withSources(t *testing.T, c Case, sources map[string][]int) []json.RawMessage {
	t.Helper()
	unused := maps.Clone(sources)
	answers := changed(t, c.Answers, func(r map[string]any) bool {
		name, _ := r["name"].(string)
		if from, ok := sources[name]; ok {
			r["from"] = from
			delete(unused, name)
		}
		return true
	})
	if len(unused) > 0 {
		t.Fatalf("way/%s.json has sources for requirements that do not exist: %v", c.Name, unused)
	}
	return answers
}

// changed lets change edit each requirement in the answers. One for which it returns false goes away.
func changed(t *testing.T, answers []json.RawMessage, change func(requirement map[string]any) bool) []json.RawMessage {
	t.Helper()
	out := slices.Clone(answers)
	for i, answer := range out {
		var a map[string]any
		if err := json.Unmarshal(answer, &a); err != nil {
			t.Fatal(err)
		}
		list, ok := a["requirements"].([]any)
		if !ok {
			continue
		}
		a["requirements"] = slices.DeleteFunc(list, func(one any) bool { return !change(one.(map[string]any)) })
		data, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = data
	}
	return out
}

// without returns the case as if the model had forgotten the criterion when it made the plan: the ticket does not have
// it, and so no scenario does.
func without(t *testing.T, c Case, lost plan.Criterion) Case {
	t.Helper()
	isLost := func(one any) bool {
		of := one.(map[string]any)
		return of["ticket"] == lost.Ticket && of["text"] == lost.Text
	}
	c.Answers = changed(t, c.Answers, func(r map[string]any) bool {
		scenarios := slices.DeleteFunc(r["scenarios"].([]any), func(one any) bool {
			s := one.(map[string]any)
			of := slices.DeleteFunc(s["of"].([]any), isLost)
			s["of"] = of
			return len(of) == 0
		})
		r["scenarios"] = scenarios
		return len(scenarios) > 0
	})
	for i, answer := range c.Answers {
		var a map[string]any
		if err := json.Unmarshal(answer, &a); err != nil {
			t.Fatal(err)
		}
		tickets, _ := a["tickets"].([]any)
		for _, one := range tickets {
			ticket := one.(map[string]any)
			if ticket["key"] == lost.Ticket {
				ticket["acceptance"] = slices.DeleteFunc(ticket["acceptance"].([]any), func(text any) bool { return text == lost.Text })
			}
		}
		data, err := json.Marshal(a)
		if err != nil {
			t.Fatal(err)
		}
		c.Answers[i] = data
	}
	return c
}

// named returns the criteria that the sentences of misses call lost.
func named(w *walked, misses []string) []plan.Criterion {
	var lost []plan.Criterion
	for _, c := range w.wanted {
		start := fmt.Sprintf("the criterion %q of the ticket %q got lost", c.Text, c.Ticket)
		if slices.ContainsFunc(misses, func(miss string) bool { return strings.HasPrefix(miss, start) }) {
			lost = append(lost, c)
		}
	}
	return lost
}

// R33: each good case reaches the gate with every criterion kept, every requirement traced and at least 90 points.
func TestWayMeetsTheTargets(t *testing.T) {
	improved := 0
	for _, c := range goodCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			w := walk(t, c, false)
			for _, miss := range w.misses() {
				t.Error(miss)
			}
			if w.stop != session.StopPassed {
				t.Errorf("improving ended with %q, want %q", w.stop, session.StopPassed)
			}
			improved += w.rounds
			t.Logf("%d criteria, %d requirements, score %d, %d improvements", len(w.wanted), len(w.spec().Requirements), w.score().Score, w.rounds)
		})
	}
	if improved == 0 {
		t.Error("no case needed an improvement, so nothing shows that this step keeps the criteria")
	}
}

func TestWayNamesALostCriterion(t *testing.T) {
	for _, c := range goodCases(t) {
		t.Run(c.Name, func(t *testing.T) {
			whole := walk(t, c, false)
			if misses := whole.misses(); len(misses) > 0 {
				t.Fatalf("the case is not good: %q", misses)
			}

			// Lost in the plan: everything after it goes well, so only the comparison with the recorded plan can tell.
			// The requirement and the ticket have more criteria, so that both are still there.
			lost, ok := spareCriterion(whole)
			if !ok {
				t.Fatal("no criterion can be left out without its requirement")
			}
			w := walk(t, without(t, c, lost), false)
			w.wanted = whole.wanted
			if got := named(w, w.misses()); !slices.Equal(got, []plan.Criterion{lost}) {
				t.Errorf("lost in the plan: %q are named, want only %q", got, lost.Text)
			}

			for _, lost := range whole.wanted {
				r, s, _ := whole.carrierOf(lost)
				for place, lose := range map[string]func(w *walked){
					"requirements": func(w *walked) { w.sess.Specs = withoutCarrier(w, lost); w.writeFiles() },
					"files":        func(w *walked) { w.files = withoutRequirement(t, w.files, r.ID) },
					"issues": func(w *walked) {
						w.issues = maps.Clone(w.issues)
						w.issues[lost.Ticket] = strings.ReplaceAll(w.issues[lost.Ticket], s.ID+" ", "")
					},
				} {
					w := *whole
					sess := *whole.sess
					w.sess = &sess
					lose(&w)
					if got := named(&w, w.misses()); !slices.Contains(got, lost) {
						t.Errorf("lost in the %s: %q is not named", place, lost.Text)
					}
				}
			}
		})
	}
}

// spareCriterion returns a criterion that is not the only one of its requirement, in a ticket with more than two that no
// improvement changed: the recorded improvement returns whole tickets, so it fits only the whole plan.
func spareCriterion(w *walked) (plan.Criterion, bool) {
	for _, c := range w.wanted {
		r, _, _ := w.carrierOf(c)
		of := 0
		for _, s := range r.Scenarios {
			of += len(s.Of)
		}
		inTicket := 0
		for _, other := range w.wanted {
			if other.Ticket == c.Ticket {
				inTicket++
			}
		}
		same := slices.ContainsFunc(w.sess.Plan.Tickets, func(t plan.Ticket) bool { return t.Key == c.Ticket && len(t.Acceptance) == inTicket })
		if of > 1 && inTicket > 2 && same {
			return c, true
		}
	}
	return plan.Criterion{}, false
}

// withoutCarrier returns the specifications of the session, in which no scenario names the criterion.
func withoutCarrier(w *walked, lost plan.Criterion) map[string]plan.Spec {
	spec := w.spec()
	spec.Requirements = slices.Clone(spec.Requirements)
	for i := range spec.Requirements {
		scenarios := slices.Clone(spec.Requirements[i].Scenarios)
		for j := range scenarios {
			scenarios[j].Of = slices.DeleteFunc(slices.Clone(scenarios[j].Of), func(c plan.Criterion) bool { return c == lost })
		}
		spec.Requirements[i].Scenarios = scenarios
	}
	return map[string]plan.Spec{plan.Hash(*w.sess.Plan): spec}
}

// checkStops runs the case twice. While the questions of the first round are open the gate is closed and repeats them;
// after the answers the same plan gets through, so the questions alone stopped it.
func checkStops(t *testing.T, kind string) {
	t.Helper()
	i := slices.IndexFunc(allCases(t), func(c Case) bool { return c.Kind == kind })
	if i < 0 {
		t.Fatalf("there is no case of the kind %s", kind)
	}
	c := allCases(t)[i]

	w := walk(t, c, true)
	if len(w.questions) == 0 {
		t.Fatal("the first round asks nothing")
	}
	if !slices.Contains(w.failed(), quality.MustOpen) || w.stop != session.StopQuestions {
		t.Errorf("the checks %q fail and improving ended with %q: want the check %q and %q", w.failed(), w.stop, quality.MustOpen, session.StopQuestions)
	}
	var asked []text
	for _, reason := range quality.Ready(w.sess, w.rubric) {
		if reason.Place == "Interview" {
			asked = append(asked, textOf(reason.Text))
		}
	}
	for _, q := range w.questions {
		if !slices.ContainsFunc(asked, func(one text) bool { return strings.Contains(string(one), string(textOf(q.Text))) }) {
			t.Errorf("the gate does not show the question %q to the person", q.Text)
		}
	}
	if _, missing := sorted(c.MustAsk, asked); len(c.MustAsk) == 0 || len(missing) > 0 {
		t.Errorf("the gate has no question about %q", missing)
	}

	answered := walk(t, c, false)
	if reasons := quality.Ready(answered.sess, answered.rubric); len(reasons) > 0 {
		t.Errorf("after the answers the gate is still closed: %+v", reasons)
	}
}

func TestWayStopsIncompleteIdea(t *testing.T) { checkStops(t, KindIncompleteIdea) }

func TestWayStopsContradictingWishes(t *testing.T) { checkStops(t, KindContradictingWishes) }

func TestWayRefusesHighScoreWithFailedCheck(t *testing.T) {
	w := walk(t, namedCase(t, "double-booking"), false)
	good := w.sess.Specs

	// One critical scenario loses its test. That costs few points.
	spec := w.spec()
	spec.Requirements = slices.Clone(spec.Requirements)
	i := slices.IndexFunc(spec.Requirements, func(r plan.Requirement) bool { return r.Critical })
	if i < 0 {
		t.Fatal("the case has no critical requirement")
	}
	spec.Requirements[i].Scenarios = slices.Clone(spec.Requirements[i].Scenarios)
	spec.Requirements[i].Scenarios[0].Test = ""
	w.sess.Specs = map[string]plan.Spec{plan.Hash(*w.sess.Plan): spec}

	if report := w.score(); report.Score < targetScore {
		t.Fatalf("the score is %d, and the test needs at least %d", report.Score, targetScore)
	}
	if got := w.failed(); !slices.Equal(got, []string{quality.MustScenarios}) {
		t.Errorf("the checks %q fail, want only %q", got, quality.MustScenarios)
	}
	before := len(w.hub.Writes())
	if err := w.release(t); !errors.Is(err, errClosed) {
		t.Errorf("the release ended with %v, want that the gate refuses it", err)
	}
	if got := len(w.hub.Writes()); got != before {
		t.Errorf("a refused release wrote %d times to GitHub", got-before)
	}

	w.sess.Specs = good
	if err := w.release(t); err != nil {
		t.Errorf("with the test the release is refused: %v", err)
	}
	if len(w.hub.Writes()) == before {
		t.Error("the release gave no ticket to the factory")
	}
}

var errClosed = errors.New("the gate is closed")

// release gives all tickets to the factory if the gate lets them.
func (w *walked) release(t *testing.T) error {
	t.Helper()
	w.save(t)
	request := tracker.ReleaseRequest{
		Hash: plan.Hash(*w.sess.Plan), Repo: w.sess.Repo, Ready: map[string]bool{},
		Check: func(sess *session.Session) error {
			if reasons := quality.Ready(sess, w.rubric); len(reasons) > 0 {
				return fmt.Errorf("%w: %+v", errClosed, reasons)
			}
			return nil
		},
	}
	for _, ticket := range w.sess.Plan.Tickets {
		request.Keys = append(request.Keys, ticket.Key)
		request.Ready[ticket.Key] = readiness.CheckSized(ticket, w.sess.Plan.Tickets, w.spec()).Result == readiness.Ready
	}
	_, err := tracker.Release(t.Context(), w.client, w.handle, request)
	return err
}

// The exports of 2026-12-31 left criteria out. Run with -v to read each of them with its requirement and its number.
func TestWayRealCasesKeepEveryCriterion(t *testing.T) {
	count := 0
	for _, c := range goodCases(t) {
		if c.Kind != KindReal {
			continue
		}
		w := walk(t, c, false)
		for _, criterion := range w.wanted {
			if where := w.lostAt(criterion); where != "" {
				t.Errorf("%s: %q got lost: %s", c.Name, criterion.Text, where)
				continue
			}
			r, s, _ := w.carrierOf(criterion)
			if r.ID == "" || !strings.HasPrefix(s.ID, r.ID+".") {
				t.Errorf("%s: %q has the number %q in the requirement %q", c.Name, criterion.Text, s.ID, r.ID)
			}
			count++
			t.Logf("%s: %s %q, %s: %s", c.Name, r.ID, r.Name, s.ID, criterion.Text)
		}
	}
	if count != 25 {
		t.Errorf("%d criteria have a number and stand in the files, want 25", count)
	}
}
