package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// stepCase is one step that can be called with a context or through its route.
type stepCase struct {
	name  string
	setup func(t *testing.T) (s *Server, id string) // ready for the step, with the answers of the model
	run   func(ctx context.Context, s *Server, id, hash string) (*session.Session, error)
	route func(s *Server, id, hash string) *httptest.ResponseRecorder
	part  func(v session.Session) any // some of what the step stores

	refusals []stepRefusal
}

// stepRefusal is what the route answers in one situation.
type stepRefusal struct {
	name     string
	change   func(t *testing.T, s *Server, id string)
	status   int
	sentence string
}

const (
	waitFirst    = "Wait until the model has finished its work for this session, then "
	startModel   = "Start Ideamill with a model: set --llm to claude, to anthropic or openai with a model in --model, or to fake with a file in --model."
	noSession    = "Choose a session from the list: this one does not exist."
	noPlanYet    = "Make the plan first: this session has none."
	noSpecYet    = "Store the requirements first: this plan has none."
	badToken     = "Check IDEAMILL_GITHUB_TOKEN and start Ideamill again: it does not hold a usable token."
	codeNotRead  = "Try again, or look at the output of Ideamill: the code could not be read, or the model gave no usable answer."
	nothingSaved = " Nothing was stored."
)

func busy(sentence string) stepRefusal {
	return stepRefusal{"busy", func(t *testing.T, s *Server, id string) {
		if !s.startRound(id) {
			t.Fatal("the session is not free")
		}
	}, http.StatusConflict, sentence}
}

func withoutModel(sentence string) stepRefusal {
	return stepRefusal{"no model", func(_ *testing.T, s *Server, _ string) { s.provider = nil }, http.StatusServiceUnavailable, sentence}
}

func brokenModel(sentence string) stepRefusal {
	return stepRefusal{"the model fails", func(t *testing.T, s *Server, _ string) { s.provider = fakeServer(t).provider }, http.StatusBadGateway, sentence}
}

func wrongToken(sentence string) stepRefusal {
	return stepRefusal{"no usable token", func(t *testing.T, _ *Server, _ string) { t.Setenv(github.TokenVariable, "two words") }, http.StatusServiceUnavailable, sentence}
}

func edited(name string, edit func(*session.Session), status int, sentence string) stepRefusal {
	return stepRefusal{name, func(t *testing.T, s *Server, id string) { change(t, s, id, edit) }, status, sentence}
}

func dropPlan(v *session.Session)  { v.Plan = nil }
func dropSpecs(v *session.Session) { v.Specs = nil }

func stepCases() []stepCase {
	return []stepCase{
		{
			name: "interview",
			setup: func(t *testing.T) (*Server, string) {
				s := fakeServer(t, askRound)
				return s, create(t, s, `{"title": "Plants"}`).ID
			},
			run: func(ctx context.Context, s *Server, id, _ string) (*session.Session, error) {
				return s.interviewStep(ctx, id, "Reminders")
			},
			route: func(s *Server, id, _ string) *httptest.ResponseRecorder { return say(s, id, "Reminders") },
			part: func(v session.Session) any {
				said := []string{}
				for _, m := range v.Messages {
					said = append(said, m.Role+": "+m.Text)
				}
				return []any{said, v.Questions, v.Brief}
			},
			refusals: []stepRefusal{
				busy("Wait for the answer to the last message, then send this one again."),
				withoutModel(startModel),
				brokenModel("Try again, or look at the output of Ideamill: the model gave no usable answer."),
			},
		},
		{
			name: "repo",
			setup: func(t *testing.T) (*Server, string) {
				s := fakeServer(t)
				withGitHub(t, s)
				return s, create(t, s, `{"title": "Basket"}`).ID
			},
			run: func(ctx context.Context, s *Server, id, _ string) (*session.Session, error) {
				return s.repoStep(ctx, id, "octo/shop")
			},
			route: func(s *Server, id, _ string) *httptest.ResponseRecorder { return pick(s, id, "octo/shop") },
			part:  func(v session.Session) any { return []any{v.Repo, v.Repos[v.Repo].Files, v.Repos[v.Repo].Languages} },
			refusals: []stepRefusal{
				wrongToken(badToken),
				{"GitHub fails", func(t *testing.T, s *Server, _ string) {
					g := withGitHub(t, s)
					g.set(func() { g.down = http.StatusInternalServerError })
				}, http.StatusBadGateway, "Try again, or look at the output of Ideamill: the repo could not be read."},
			},
		},
		{
			name: "evidence",
			setup: func(t *testing.T) (*Server, string) {
				s, _, id := withCode(t, naming(t, "part00.go"), proofOfPart00)
				return s, id
			},
			run: func(ctx context.Context, s *Server, id, _ string) (*session.Session, error) {
				return s.evidenceStep(ctx, id, "", nil)
			},
			route: func(s *Server, id, _ string) *httptest.ResponseRecorder { return collect(s, id, `{}`) },
			part: func(v session.Session) any {
				code := v.Code["octo/shop"]
				return []any{code.Commit, code.Files, code.Evidence}
			},
			refusals: []stepRefusal{
				busy(waitFirst + "read the code."),
				edited("no plan", dropPlan, http.StatusNotFound, noPlanYet),
				edited("no names", func(v *session.Session) { v.Repos = nil }, http.StatusConflict, "Read the repo first: Ideamill knows no names of files of it."),
				edited("on GitLab", func(v *session.Session) { v.Repo = "gitlab.com/octo/shop" }, http.StatusConflict, "Go on without the code: Ideamill reads it only from a repo on GitHub."),
				withoutModel(startModel),
				wrongToken(badToken),
				brokenModel(codeNotRead),
			},
		},
		{
			name: "assumptions",
			setup: func(t *testing.T) (*Server, string) {
				s, _, id, _ := withAssumptions(t, []string{"part00.go is everything"}, func(ids []string) []string {
					return []string{assumedAll(assumed(ids[0], "refuted", "part00.go", ""))}
				})
				return s, id
			},
			run: func(ctx context.Context, s *Server, id, hash string) (*session.Session, error) {
				return s.assumptionsStep(ctx, id, hash)
			},
			route: func(s *Server, id, _ string) *httptest.ResponseRecorder { return checkThem(s, id) },
			part:  func(v session.Session) any { return []any{v.Checks, v.Questions} },
			refusals: []stepRefusal{
				busy(waitFirst + "check the assumptions."),
				edited("no plan", dropPlan, http.StatusNotFound, noPlanYet),
				withoutModel(startModel),
				wrongToken(badToken),
				brokenModel(codeNotRead),
			},
		},
		{
			name: "plan",
			setup: func(t *testing.T) (*Server, string) {
				s := fakeServer(t, planAnswers(t)...)
				return s, scoped(t, s)
			},
			run: func(ctx context.Context, s *Server, id, _ string) (*session.Session, error) {
				return s.planStep(ctx, id)
			},
			route: func(s *Server, id, _ string) *httptest.ResponseRecorder { return makeIt(s, id) },
			part:  func(v session.Session) any { return []any{v.Plan, v.Stage} },
			refusals: []stepRefusal{
				busy(waitFirst + "make the plan."),
				edited("no scope", func(v *session.Session) { v.Brief.InScope = nil }, http.StatusConflict, "Go on with the interview first: the brief has no scope yet."),
				withoutModel(startModel),
				brokenModel("Try again, or look at the output of Ideamill: the model gave no usable plan."),
			},
		},
		{
			name: "spec",
			setup: func(t *testing.T) (*Server, string) {
				s := fakeServer(t, wording(t, criteriaOf(goodPlan())...))
				id, _ := planned(t, s)
				return s, id
			},
			run: func(ctx context.Context, s *Server, id, hash string) (*session.Session, error) {
				sess, failure, err := s.specStep(ctx, id, hash)
				return sess, errors.Join(failure, err)
			},
			route: writeIt,
			part:  func(v session.Session) any { return v.Specs },
			refusals: []stepRefusal{
				busy(waitFirst + "write the specification."),
				edited("no plan", dropPlan, http.StatusNotFound, noPlanYet),
			},
		},
		{
			name: "design",
			setup: func(t *testing.T) (*Server, string) {
				s := fakeServer(t, smallDesign(t, "A timer sends mails."))
				id, _ := proven(t, s)
				return s, id
			},
			run: func(ctx context.Context, s *Server, id, hash string) (*session.Session, error) {
				sess, failure, err := s.designStep(ctx, id, hash)
				return sess, errors.Join(failure, err)
			},
			route: designIt,
			part:  func(v session.Session) any { return []any{v.Specs, v.DesignCode} },
			refusals: []stepRefusal{
				busy(waitFirst + "write the design."),
				edited("no plan", dropPlan, http.StatusNotFound, noPlanYet),
				edited("no requirements", dropSpecs, http.StatusNotFound, noSpecYet),
			},
		},
		{
			name: "review",
			setup: func(t *testing.T) (*Server, string) {
				s := fakeServer(t, foundAll(t, found(always, never)))
				id, _ := contradicting(t, s)
				return s, id
			},
			run: func(ctx context.Context, s *Server, id, hash string) (*session.Session, error) {
				return s.reviewStep(ctx, id, hash)
			},
			route: reviewIt,
			part:  func(v session.Session) any { return v.Reviews },
			refusals: []stepRefusal{
				busy(waitFirst + "review the specification."),
				edited("no plan", dropPlan, http.StatusNotFound, noPlanYet),
				edited("no requirements", dropSpecs, http.StatusNotFound, noSpecYet),
				withoutModel("Start Ideamill with a model, then write the specification again: there is none now that could review it." + nothingSaved),
				brokenModel("Write the specification again, or look at the output of Ideamill: the model gave no usable review." + nothingSaved),
			},
		},
		{
			name: "improve",
			setup: func(t *testing.T) (*Server, string) {
				s, id, _ := perfectWith(t, func(s *Server, id string) []string {
					return []string{flaws(t, 4), betterText(t, s, id, better), flaws(t, 0)}
				})
				return s, id
			},
			run: func(ctx context.Context, s *Server, id, hash string) (*session.Session, error) {
				sess, _, err := s.improveStep(ctx, id, hash, nil)
				return sess, err
			},
			route: improveIt,
			part: func(v session.Session) any {
				latest, _ := v.LatestRevision()
				return []any{v.Specs, v.Reviews, latest.Stop, latest.Rounds, latest.Calls}
			},
			refusals: []stepRefusal{
				busy(waitFirst + "improve the specification."),
				edited("no plan", dropPlan, http.StatusNotFound, noPlanYet),
				edited("no requirements", dropSpecs, http.StatusNotFound, noSpecYet),
				{"bad number of rounds", func(_ *testing.T, s *Server, _ string) { s.cfg.SpecRounds = "x" }, http.StatusInternalServerError, "Correct the number in --spec-rounds and start Ideamill again."},
				withoutModel("Start Ideamill with a model, then improve the specification again: there is none now." + nothingSaved),
				brokenModel("Improve the specification again, or look at the output of Ideamill: the model gave no usable review." + nothingSaved),
			},
		},
	}
}

func hashOf(t *testing.T, s *Server, id string) string {
	t.Helper()
	v := read(t, s, id)
	return planHash(&v)
}

func TestStepStoresSameAsRoute(t *testing.T) {
	for _, c := range stepCases() {
		t.Run(c.name, func(t *testing.T) {
			s, id := c.setup(t)
			before := text(t, c.part(read(t, s, id)))
			if w := c.route(s, id, hashOf(t, s, id)); w.Code != http.StatusOK {
				t.Fatalf("status %d: %s", w.Code, w.Body)
			}
			want := text(t, c.part(read(t, s, id)))
			if want == before {
				t.Fatal("the route stored nothing, so this test shows nothing")
			}

			s, id = c.setup(t)
			hash := hashOf(t, s, id)
			if !s.startRound(id) { // the caller holds the lock, and the step does not ask for it
				t.Fatal("the session is not free")
			}
			defer s.endRound(id)
			returned, err := c.run(t.Context(), s, id, hash)
			if err != nil {
				t.Fatal(err)
			}
			if got := text(t, c.part(read(t, s, id))); got != want {
				t.Errorf("the step stored %s\nthe route %s", got, want)
			}
			if got := text(t, c.part(*returned)); got != want {
				t.Errorf("the step returned %s\nthe route stored %s", got, want)
			}
		})
	}
}

// answersAndEnds is a model that answers although the context ends during the call.
type answersAndEnds struct {
	llm.Provider
	end context.CancelFunc
}

func (p answersAndEnds) Complete(ctx context.Context, r llm.Request) (json.RawMessage, error) {
	p.end()
	return p.Provider.Complete(context.WithoutCancel(ctx), r)
}

func TestStepCancelled(t *testing.T) {
	hushLog(t)
	for _, c := range stepCases() {
		t.Run(c.name, func(t *testing.T) {
			if c.name == "improve" {
				cancelImproving(t)
				return
			}
			// run starts the step after prepare, which gets what ends its context, and checks that it leaves nothing behind.
			run := func(name string, prepare func(s *Server, cancel context.CancelFunc)) {
				s, id := c.setup(t)
				hash, before := hashOf(t, s, id), text(t, ptr(read(t, s, id)))
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				prepare(s, cancel)
				done := make(chan error, 1)
				go func() {
					_, err := c.run(ctx, s, id, hash)
					done <- err
				}()
				select {
				case err := <-done:
					if !errors.Is(err, context.Canceled) {
						t.Errorf("%s: error %v", name, err)
					}
				case <-time.After(10 * time.Second):
					t.Fatalf("%s: the step does not end", name)
				}
				if after := text(t, ptr(read(t, s, id))); after != before {
					t.Errorf("%s: stored %s\nbefore %s", name, after, before)
				}
			}
			if c.name == "repo" { // no model works here, but GitHub
				run("while GitHub works", func(s *Server, cancel context.CancelFunc) {
					server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
						cancel()
						<-r.Context().Done()
					}))
					t.Cleanup(server.Close)
					s.openGitHub = func() (*github.Reader, error) { return github.NewReaderFromEnv(github.WithBaseURL(server.URL)) }
				})
				return
			}
			run("while the model works", func(s *Server, cancel context.CancelFunc) {
				model := slow{s.provider, nil, make(chan struct{}, 1)}
				s.provider = model
				go func() {
					select {
					case <-model.waiting:
						cancel()
					case <-t.Context().Done():
					}
				}()
			})
			run("just before the answer", func(s *Server, cancel context.CancelFunc) {
				s.provider = answersAndEnds{s.provider, cancel}
			})
		})
	}
}

// cancelImproving ends a run in its second improvement, which leaves the first one.
func cancelImproving(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		return []string{flaws(t, 4), betterText(t, s, id, better), flaws(t, 3)}
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	rounds, calls := 0, 0
	sess, out, err := s.improveStep(ctx, id, hash, func(round, call int) {
		rounds, calls = round, call
		if call == 4 {
			cancel()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.Stop != session.StopPerson || !out.Changed || out.Rounds != 2 || out.Calls != 4 {
		t.Errorf("it ended with %q after %d rounds and %d calls, changed %t", out.Stop, out.Rounds, out.Calls, out.Changed)
	}
	if rounds != 2 || calls != 4 {
		t.Errorf("the progress says %d rounds and %d calls", rounds, calls)
	}
	if got := getSpec(t, s, id).Spec.Requirements[0].Text; got != better || sess.Specs[hash].Requirements[0].Text != better {
		t.Errorf("stored %q, want the best revision", got)
	}
}

// Choosing a project calls nobody, so only the look before the write can notice the end.
func TestStepCancelledChoosesNoProject(t *testing.T) {
	s := fakeServer(t)
	id := create(t, s, `{"title": "Basket"}`).ID
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := s.repoStep(ctx, id, "gitlab.com/octo/shop"); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	if got := read(t, s, id).Repo; got != "" {
		t.Errorf("the repo is %q", got)
	}
	if _, err := s.repoStep(t.Context(), id, "gitlab.com/octo/shop"); err != nil || read(t, s, id).Repo != "gitlab.com/octo/shop" {
		t.Errorf("without the end: error %v", err)
	}
}

// A refusal to read the code of a private repo is stored too, so it needs the same look.
func TestStepCancelledStoresNoRefusal(t *testing.T) {
	s, h, id := withCode(t)
	h.set(func() { h.private = true })
	store, err := s.sessions()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := refuseCode(ctx, store, id, "octo/shop"); !errors.Is(err, context.Canceled) {
		t.Errorf("error %v", err)
	}
	if got := read(t, s, id).Code; len(got) != 0 {
		t.Errorf("stored %+v", got)
	}
}

func TestStepRouteAnswersAsBefore(t *testing.T) {
	hushLog(t)
	for _, c := range stepCases() {
		t.Run(c.name, func(t *testing.T) {
			s, id := c.setup(t)
			hash := hashOf(t, s, id)
			wantSays(t, "unknown session", c.route(s, unknownID, "abc"), http.StatusNotFound, noSession)
			if w := c.route(s, id, hash); w.Code != http.StatusOK {
				t.Errorf("status %d: %s", w.Code, w.Body)
			}
			if !s.startRound(id) {
				t.Error("the session is not free after the call")
			}
			for _, refusal := range c.refusals {
				t.Run(strings.ReplaceAll(refusal.name, " ", "-"), func(t *testing.T) {
					s, id := c.setup(t)
					hash := hashOf(t, s, id)
					refusal.change(t, s, id)
					wantSays(t, refusal.name, c.route(s, id, hash), refusal.status, refusal.sentence)
				})
			}
		})
	}
}

func wantSays(t *testing.T, name string, w *httptest.ResponseRecorder, status int, sentence string) {
	t.Helper()
	if got := answer[map[string]string](t, w, status)["error"]; got != sentence {
		t.Errorf("%s: the answer is %q, want %q", name, got, sentence)
	}
}
