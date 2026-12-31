package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func checkThem(s *Server, id string) *httptest.ResponseRecorder {
	return call(s, "POST", "/api/sessions/"+id+"/assumptions", `{}`)
}

// assumed is the answer of the model about one assumption, proved by the comment in line 3 of file.
func assumed(id, state, file, tickets string) string {
	proof := ""
	if file != "" {
		proof = fmt.Sprintf(`{"file": %q, "quote": "This is %s.", "says": "It is only a part"}`, file, file)
	}
	return fmt.Sprintf(`{"id": %q, "technical": true, "state": %q, "evidence": [%s], "tickets": [%s]}`, id, state, proof, tickets)
}

func assumedAll(list ...string) string {
	return `{"assumptions": [` + strings.Join(list, ",") + `], "more": []}`
}

// withAssumptions is withCode for a session that read part00.go and has these assumptions. It returns their numbers too.
func withAssumptions(t *testing.T, texts []string, answers func(ids []string) []string) (*Server, *codeHub, string, []string) {
	t.Helper()
	// The numbers follow the one of the scope, which withCode gives first.
	ids := []string{}
	for i := range texts {
		ids = append(ids, fmt.Sprintf("S%d", i+2))
	}
	s, h, id := withCode(t, answers(ids)...)
	change(t, s, id, func(v *session.Session) {
		v.Brief.Assumptions = texts
		v.Code["octo/shop"] = session.Code{
			Commit: "c1", Files: []session.CodeFile{{Path: "part00.go"}}, LeftOut: []session.CodeFile{}, Evidence: []session.Evidence{},
		}
	})
	sess := read(t, s, id)
	for i, st := range sess.Assumptions() {
		if st.ID != ids[i] {
			t.Fatalf("the assumption %q has the number %s, want %s", st.Text, st.ID, ids[i])
		}
	}
	return s, h, id, ids
}

func TestRefutedAssumptionAsksOneQuestion(t *testing.T) {
	s, _, id, ids := withAssumptions(t, []string{"part00.go is everything"}, func(ids []string) []string {
		refuted := assumedAll(assumed(ids[0], "refuted", "part00.go", ""))
		return []string{refuted, refuted, refuted}
	})
	change(t, s, id, func(v *session.Session) { v.Questions = []session.Question{{ID: "r1q1", Title: "Who"}} })
	for run := range 2 {
		got := answer[session.Session](t, checkThem(s, id), http.StatusOK)
		if got.Checks[ids[0]].State != session.CheckRefuted {
			t.Fatalf("checks %+v", got.Checks)
		}
		if len(got.Questions) != 2 || got.Questions[0].ID != "r1q1" {
			t.Fatalf("run %d: questions %+v", run+1, got.Questions)
		}
		q := got.Questions[1]
		for _, part := range []string{"part00.go", "line 3", "It is only a part", "part00.go is everything"} {
			if !strings.Contains(q.Text, part) {
				t.Errorf("the question lacks %q: %s", part, q.Text)
			}
		}
		if q.Title == "" || q.Recommended == "" || len(got.Brief.OpenPoints()) != 0 {
			t.Errorf("question %+v, risks %q", q, got.Brief.Risks)
		}
	}
	// After the person answered, the same result asks nothing again.
	change(t, s, id, func(v *session.Session) { v.Questions = []session.Question{} })
	if got := answer[session.Session](t, checkThem(s, id), http.StatusOK); len(got.Questions) != 0 {
		t.Errorf("asked again: %+v", got.Questions)
	}
}

func TestRefutedAssumptionIsOpenPointInAutonomous(t *testing.T) {
	s, _, id, _ := withAssumptions(t, []string{"part00.go is everything"}, func(ids []string) []string {
		refuted := assumedAll(assumed(ids[0], "refuted", "part00.go", ""))
		return []string{refuted, refuted}
	})
	change(t, s, id, func(v *session.Session) { v.Mode = "autonomous" })
	for range 2 {
		got := answer[session.Session](t, checkThem(s, id), http.StatusOK)
		points := got.Brief.OpenPoints()
		if len(got.Questions) != 0 || len(points) != 1 {
			t.Fatalf("questions %+v, open points %q", got.Questions, points)
		}
		if !strings.Contains(points[0], "part00.go, line 3") || !strings.Contains(points[0], "It is only a part") {
			t.Errorf("the open point is %q", points[0])
		}
	}
}

// What the person was told goes away when the code does not refute the assumption any more, and nothing else does.
func TestNoLongerRefutedTakesBackWhatWasSaid(t *testing.T) {
	for _, mode := range []string{"guided", "autonomous"} {
		for _, now := range []string{"confirmed", "unknown", "changed file"} {
			t.Run(mode+" "+now, func(t *testing.T) {
				s, _, id, ids := withAssumptions(t, []string{"There is a part", "part00.go is everything"}, func(ids []string) []string {
					refuted := assumed(ids[1], "refuted", "part00.go", "")
					first := assumedAll(assumed(ids[0], "refuted", "part00.go", ""), refuted)
					if now == "changed file" {
						return []string{first, naming(t, "part01.go"), `{"evidence": []}`}
					}
					return []string{first, assumedAll(assumed(ids[0], now, "part00.go", ""), refuted)}
				})
				change(t, s, id, func(v *session.Session) {
					v.Mode = mode
					v.Questions = []session.Question{{ID: "r1q1", Title: "Who"}}
					v.Brief.Risks = []string{"It rains", session.OpenPointMark + "Who pays?"}
				})
				told := func(got session.Session) (list []string) {
					for _, q := range got.Questions {
						list = append(list, q.ID)
					}
					for _, risk := range got.Brief.Risks {
						list = append(list, strings.Split(risk, ", ")[0])
					}
					return list
				}
				want := func(got session.Session, numbers ...string) {
					t.Helper()
					all := []string{"r1q1"}
					if mode != "autonomous" {
						for _, n := range numbers {
							all = append(all, "check-"+n)
						}
					}
					all = append(all, "It rains", "Open point: Who pays?")
					if mode == "autonomous" {
						for _, n := range numbers {
							all = append(all, "Open point: The code refutes the assumption "+n)
						}
					}
					if list := told(got); !slices.Equal(list, all) {
						t.Errorf("the person sees %q, want %q", list, all)
					}
				}
				want(answer[session.Session](t, checkThem(s, id), http.StatusOK), ids...)
				if now != "changed file" {
					want(answer[session.Session](t, checkThem(s, id), http.StatusOK), ids[1])
					return
				}
				change(t, s, id, func(v *session.Session) { v.Checks[ids[0]].Evidence[0].Hash = "of an older text" })
				want(answer[session.Session](t, collect(s, id, `{}`), http.StatusOK), ids[1])
			})
		}
	}
}

func TestChangedFileMakesAssumptionUnknown(t *testing.T) {
	s, h, id, ids := withAssumptions(t, []string{"There is a part", "There is another part"}, func(ids []string) []string {
		return []string{
			assumedAll(assumed(ids[0], "confirmed", "part00.go", `"send"`), assumed(ids[1], "confirmed", "part00.go", "")),
			naming(t, "part01.go"), `{"evidence": []}`, naming(t, "part01.go"), `{"evidence": []}`,
		}
	})
	p := goodPlan()
	p.Tickets[0].Risk = "high"
	save(t, s, id, p)
	answer[session.Session](t, checkThem(s, id), http.StatusOK)

	same := answer[session.Session](t, collect(s, id, `{}`), http.StatusOK)
	if same.Checks[ids[0]].State != session.CheckConfirmed || !slices.Contains(h.files(), "part00.go") {
		t.Fatalf("an equal file changed the checks: %+v", same.Checks)
	}

	// The hub always gives the same text, so the stored hash of one stands for an older one.
	change(t, s, id, func(v *session.Session) {
		check := v.Checks[ids[0]]
		check.Evidence[0].Hash = "of an older text"
		v.Checks[ids[0]] = check
	})
	got := answer[session.Session](t, collect(s, id, `{}`), http.StatusOK)
	if c := got.Checks[ids[0]]; c.State != session.CheckUnknown || len(c.Evidence) != 0 || !c.Critical {
		t.Errorf("the changed file leaves %+v", c)
	}
	if c := got.Checks[ids[1]]; c.State != session.CheckConfirmed {
		t.Errorf("the other assumption is %+v", c)
	}
}

func TestAssumptionsWithoutCodeAreUnknown(t *testing.T) {
	for name, edit := range map[string]func(h *codeHub, v *session.Session){
		"private":  func(h *codeHub, _ *session.Session) { h.set(func() { h.private = true }) },
		"GitLab":   func(_ *codeHub, v *session.Session) { v.Repo = "gitlab.com/octo/shop" },
		"Jira":     func(_ *codeHub, v *session.Session) { v.Repo = "jira:jira.example.com/SHOP" },
		"no repo":  func(_ *codeHub, v *session.Session) { v.Repo = "" },
		"no names": func(_ *codeHub, v *session.Session) { v.Repos = nil },
	} {
		t.Run(name, func(t *testing.T) {
			s, h, id, ids := withAssumptions(t, []string{"There is a part", "People like plants"}, func(ids []string) []string {
				market := fmt.Sprintf(`{"id": %q, "technical": false, "state": "confirmed", "evidence": [], "tickets": []}`, ids[1])
				return []string{assumedAll(assumed(ids[0], "confirmed", "part00.go", ""), market)}
			})
			change(t, s, id, func(v *session.Session) { edit(h, v) })
			got := answer[session.Session](t, checkThem(s, id), http.StatusOK)
			if len(got.Checks) != 1 || got.Checks[ids[0]].State != session.CheckUnknown || len(got.Questions) != 0 {
				t.Errorf("checks %+v, questions %+v", got.Checks, got.Questions)
			}
			if len(h.files()) != 0 {
				t.Errorf("requested %q", h.files())
			}
		})
	}
}

func TestCriticalAssumptions(t *testing.T) {
	texts := []string{"The model names it", "A requirement names it", "Nothing names it", "The model invents a ticket"}
	s, _, id, ids := withAssumptions(t, texts, func(ids []string) []string {
		return []string{assumedAll(assumed(ids[0], "unknown", "", `"send"`), assumed(ids[1], "unknown", "", `"store"`),
			assumed(ids[2], "unknown", "", ""), assumed(ids[3], "unknown", "", `"moon"`))}
	})
	p := goodPlan()
	p.Tickets[0].Risk = "high" // send
	save(t, s, id, p)
	want := func(critical ...string) {
		t.Helper()
		got := read(t, s, id)
		for _, one := range ids {
			if got.Checks[one].Critical != slices.Contains(critical, one) {
				t.Errorf("%s: %+v, want critical only for %v", one, got.Checks[one], critical)
			}
		}
	}
	answer[session.Session](t, checkThem(s, id), http.StatusOK)
	want(ids[0])

	// Requirements that are stored later raise it.
	spec := plan.Complete(p, plan.Spec{})
	for i := range spec.Requirements {
		if spec.Requirements[i].Scenarios[0].Of[0].Ticket == "store" {
			spec.Requirements[i].From, spec.Requirements[i].Critical = []int{3}, true
			break
		}
	}
	answer[specReport](t, putSpec(t, s, id, plan.Hash(p), "", spec), http.StatusOK)
	want(ids[0], ids[1])
}

func TestAssumptionsAskNobodyOrRefuse(t *testing.T) {
	hushLog(t)
	s, h, id := withCode(t)
	model := s.provider
	s.provider = nobody{t}
	if got := answer[session.Session](t, checkThem(s, id), http.StatusOK); len(got.Checks) != 0 || len(h.files()) != 0 {
		t.Errorf("without assumptions: %+v", got.Checks)
	}
	change(t, s, id, func(v *session.Session) { v.Brief.Assumptions = []string{"There is a part"} })
	wantError(t, checkThem(s, unknownID), http.StatusNotFound)
	wantError(t, call(s, "POST", "/api/sessions/"+id+"/assumptions", `{"plan_sha256": "abc"}`), http.StatusConflict)

	s.provider = model // it has no answer
	wantError(t, checkThem(s, id), http.StatusBadGateway)
	h.set(func() { h.broken = "/git/ref" })
	wantError(t, checkThem(s, id), http.StatusBadGateway)
	if got := read(t, s, id); len(got.Checks) != 0 {
		t.Errorf("a failure stored %+v", got.Checks)
	}
	change(t, s, id, func(v *session.Session) { v.Plan = nil })
	wantError(t, checkThem(s, id), http.StatusNotFound)
}

func TestDownloadShowsCheckedAssumptions(t *testing.T) {
	s, _, id, _ := withAssumptions(t, []string{"part00.go is everything"}, func(ids []string) []string {
		return []string{assumedAll(assumed(ids[0], "refuted", "part00.go", ""))}
	})
	answer[session.Session](t, checkThem(s, id), http.StatusOK)
	hash := planHash(ptr(read(t, s, id)))
	answer[specReport](t, putSpec(t, s, id, hash, "", plan.Spec{}), http.StatusOK)
	design := unpacked(t, download(s, id))["openspec/changes/ideamill-"+id+"/design.md"]
	if !strings.Contains(design, "State: refuted. Code: part00.go:3: It is only a part.") {
		t.Errorf("design.md is\n%s", design)
	}
}

func ptr[T any](v T) *T { return &v }
