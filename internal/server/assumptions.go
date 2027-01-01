package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/evidence"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

const (
	modeAutonomous = "autonomous" // the mode of a session in which nothing is asked

	// What tells the person about a refuted assumption starts with these, and the number of the assumption follows.
	checkQuestion = "check-"                                                   // the ID of a question
	checkPoint    = session.OpenPointMark + "The code refutes the assumption " // an entry of Brief.Risks
)

func init() {
	register(func(s *Server) {
		s.handle("POST /api/sessions/{id}/assumptions", s.checkAssumptions)
	})
}

// checkAssumptions compares the technical assumptions of the brief with the code and answers with the session.
func (s *Server) checkAssumptions(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Hash string `json:"plan_sha256"` // of the plan that the page showed. Without it the present one counts.
	}
	if !readJSON(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	// A round changes the assumptions, and reading the code changes what is known about them.
	if !s.startRound(id) {
		writeError(w, http.StatusConflict, "Wait until the model has finished its work for this session, then check the assumptions.")
		return
	}
	defer s.endRound(id)
	extendDeadlines(w, evidenceTimeout+10*time.Second)
	sess, err := s.assumptionsStep(r.Context(), id, in.Hash)
	writeStep(w, sess, err)
}

// assumptionsStep compares the technical assumptions of the brief with the code and stores what came out. shown is the
// hash of the plan that the caller means, or "" for the present one. If no code may be read, all of them are unknown, and
// that is no error. An error of GitHub or of the model changes nothing. The caller holds the lock of startRound.
func (s *Server) assumptionsStep(caller context.Context, id, shown string) (*session.Session, error) {
	store, sess, err := s.openSession(id)
	if err != nil {
		return nil, err
	}
	repo, hash := sess.Repo, planHash(sess)
	switch {
	case sess.Plan == nil:
		return nil, errNoPlan
	case shown != "" && shown != hash:
		return nil, errPlanChanged
	case len(sess.Assumptions()) == 0:
		return sess, nil
	}
	if s.provider == nil {
		return nil, errNoProvider
	}
	var reader evidence.Reader // nil if there is no code that Ideamill can read
	if repo != "" && !issue.IsGitLab(repo) && !issue.IsJira(repo) && len(sess.Repos[repo].Names) > 0 {
		reader, err = s.openGitHub()
		if err != nil {
			log.Printf("check the assumptions: %v", err) // names the variable, never the token
			return nil, noToken(err)
		}
	}

	ctx, cancel := s.stepContext(caller, evidenceTimeout)
	defer cancel()
	checks, err := evidence.CheckAssumptions(ctx, s.provider, reader, sess, sess.Code[repo].Allowed)
	if err != nil {
		return nil, evidenceError(caller, repo, err)
	}
	sess, err = storeStep(caller, store, id, func(v *session.Session) error {
		if v.Repo != repo {
			return errOtherRepo
		}
		if planHash(v) != hash {
			return errPlanChanged
		}
		storeChecks(v, checks)
		return nil
	})
	if errors.Is(err, errOtherRepo) {
		return nil, evidenceError(caller, repo, err)
	}
	return sess, err
}

// storeChecks replaces the checks, tells the person about each assumption that is refuted now and was not before, and
// takes back what it told about one that is not refuted any more.
func storeChecks(v *session.Session, checks map[string]session.Check) {
	old := v.Checks
	v.Checks = checks
	v.RaiseCritical(*v.Plan, v.Specs[planHash(v)])
	withdraw(v)
	for _, st := range v.Assumptions() {
		if checks[st.ID].State != session.CheckRefuted {
			continue
		}
		if v.Mode == modeAutonomous {
			addOpenPoint(v, st, checks[st.ID], old[st.ID].State != session.CheckRefuted)
		} else {
			addQuestion(v, st, checks[st.ID], old[st.ID].State != session.CheckRefuted)
		}
	}
}

// withdraw takes back each question and each open point which says that the code refutes an assumption, if the checks do
// not say so any more. The plan stays as it is, also where a ticket repeats the open point.
func withdraw(v *session.Session) {
	refuted := func(id string) bool { return v.Checks[id].State == session.CheckRefuted }
	v.Questions = slices.DeleteFunc(v.Questions, func(q session.Question) bool {
		id, ours := strings.CutPrefix(q.ID, checkQuestion)
		return ours && !refuted(id)
	})
	v.Brief.Risks = slices.DeleteFunc(v.Brief.Risks, func(risk string) bool {
		rest, ours := strings.CutPrefix(risk, checkPoint)
		id, _, _ := strings.Cut(rest, ",")
		return ours && !refuted(id)
	})
}

// addQuestion asks what counts now. A question about this assumption that is still open only gets the present words.
func addQuestion(v *session.Session, st session.Statement, check session.Check, fresh bool) {
	question := session.Question{
		ID:          checkQuestion + st.ID,
		Title:       "The code refutes an assumption (" + st.ID + ")",
		Text:        fmt.Sprintf("Ideamill assumed: \"%s\" The code says something else: %s What should count?", inOneLine(st.Text), codeSays(check)),
		Recommended: "What the code says counts. Correct the assumption.",
	}
	i := slices.IndexFunc(v.Questions, func(q session.Question) bool { return q.ID == question.ID })
	if i >= 0 {
		v.Questions[i] = question
	} else if fresh {
		v.Questions = append(v.Questions, question)
	}
}

// addOpenPoint notes the same as a risk. One that is there stays word for word, because tickets can repeat it.
func addOpenPoint(v *session.Session, st session.Statement, check session.Check, fresh bool) {
	start := checkPoint + st.ID + ", "
	if !fresh || slices.ContainsFunc(v.Brief.Risks, func(risk string) bool { return strings.HasPrefix(risk, start) }) {
		return
	}
	v.Brief.Risks = append(v.Brief.Risks, start+fmt.Sprintf("\"%s\": %s What should count?", inOneLine(st.Text), codeSays(check)))
}

// codeSays names each place with what the model says about it. The quote is left out: questions and risks go to the
// model in later rounds, also after the person took back that it may have the code.
func codeSays(check session.Check) string {
	var places []string
	for _, p := range check.Evidence {
		places = append(places, fmt.Sprintf("%s, line %d: %s", p.File, p.Line, strings.TrimRight(inOneLine(p.Says), ".")))
	}
	return strings.Join(places, "; ") + "."
}

func inOneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
