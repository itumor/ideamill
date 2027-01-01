package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

const (
	publishBase = 5 * time.Minute // for what is read, and for a wait that the tracker asks for
	// The client pauses one second between two writes, and each needs time for its answer.
	publishWrite = 3 * time.Second
)

var errOtherRepo = errors.New("the session has another repo")

func init() {
	register(func(s *Server) {
		s.openPublisher = func() (*github.Client, error) {
			if s.cfg.GitHubURL != "" {
				return github.New(standInToken, standInOptions(s.cfg)...)
			}
			return github.NewFromEnv()
		}
		s.handle("POST /api/sessions/{id}/publish", s.publishPlan)
	})
}

// standInToken goes to the stand-in for GitHub in place of the token of the person, which must not leave for it.
const standInToken = "made-up-token"

// standInOptions lead a client to the stand-in of Config.GitHubURL. It has no limit for writes, so there is no pause.
func standInOptions(cfg Config) []github.Option {
	return []github.Option{github.WithBaseURL(cfg.GitHubURL), github.WithWritePause(0)}
}

// checkStandIn accepts only plain http to a loopback IP. A name could lead to another machine.
func checkStandIn(address string) error {
	if address == "" {
		return nil
	}
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "http" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.Trim(u.Path, "/") != "" {
		return errStandIn
	}
	if ip, err := netip.ParseAddr(u.Hostname()); err != nil || !ip.Unmap().IsLoopback() {
		return errStandIn
	}
	return nil
}

var errStandIn = errors.New("the address of the stand-in for GitHub must look like http://127.0.0.1:8481")

// publishReport is what was done, or what a dry run would do, and who can read it.
type publishReport struct {
	tracker.Result
	Repo   string `json:"repo"`
	Public bool   `json:"public"` // everybody can read the issues

	Warning string `json:"warning,omitempty"` // why no factory gets these tickets yet
}

// publishPlan publishes the plan with the hash and to the repo that the page showed. Nothing
// goes to the tracker before the session was found to have both, and an approval of that plan.
func (s *Server) publishPlan(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DryRun *bool  `json:"dry_run"`
		Hash   string `json:"plan_sha256"`
		Repo   string `json:"repo"`
	}
	if !readJSON(w, r, &in) {
		return
	}
	if in.DryRun == nil { // a forgotten field must not write
		writeError(w, http.StatusBadRequest, "Send dry_run: true shows what would be created, false creates it.")
		return
	}
	if in.Hash == "" {
		writeError(w, http.StatusBadRequest, "Send the plan_sha256 of the plan that you looked at.")
		return
	}
	store, err := s.sessions()
	if err != nil {
		writeSessionError(w, err)
		return
	}
	id := r.PathValue("id")
	if _, busy := s.publishing.LoadOrStore(id, true); busy {
		writePublishError(w, in.Repo, tracker.ErrBusy)
		return
	}
	defer s.publishing.Delete(id)

	sess, err := store.Get(id)
	if err == nil {
		err = mayPublish(sess, in.Hash, in.Repo)
	}
	if err != nil {
		writePublishError(w, in.Repo, err)
		return
	}
	if problem := s.otherServer(in.Repo); problem != "" {
		writeError(w, http.StatusConflict, problem)
		return
	}
	client, err := s.openTracker(in.Repo)
	if err != nil {
		log.Printf("publish: %v", err) // names the variable, never the token
		writeError(w, http.StatusServiceUnavailable, placeOf(in.Repo).noClient())
		return
	}

	limit := publishLimit(*sess.Plan)
	extendDeadlines(w, limit+10*time.Second)
	ctx, cancel := context.WithTimeout(r.Context(), limit)
	defer cancel()
	defer context.AfterFunc(s.life, cancel)()
	report, err := publishExactly(ctx, client, store, id, in.Hash, in.Repo, *in.DryRun, nil)
	report.Warning = s.publishWarning(sess)
	if err != nil {
		if r.Context().Err() == nil {
			log.Printf("session %s: %v", id, err)
		}
		writePublishError(w, in.Repo, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

// publishExactly publishes the approved plan with that hash to that repo and nothing else. allowed may be nil; its error
// stops the call before anything is written.
func publishExactly(ctx context.Context, client publishClient, store *session.Store, id, hash, repo string, dryRun bool, allowed func() error) (publishReport, error) {
	report := publishReport{Repo: repo}
	var err error
	if report.Public, err = client.IsPublic(ctx, repo); err != nil {
		return report, err
	}
	still := func() error {
		if allowed != nil {
			if err := allowed(); err != nil {
				return err
			}
		}
		sess, err := store.Get(id)
		if err != nil {
			return err
		}
		return mayPublish(sess, hash, repo)
	}
	report.Result, err = tracker.Publish(ctx, checkedClient{client, still}, tracker.Session{Store: store, ID: id}, dryRun)
	return report, err
}

// publishClient is what the server needs of a tracker.
type publishClient interface {
	tracker.Client
	IsPublic(ctx context.Context, repo string) (bool, error)
}

// checkedClient looks at the session again at the first call of tracker.Publish, which has read
// the session by then. So Publish cannot work with a plan or a repo that the person did not see.
type checkedClient struct {
	tracker.Client
	check func() error
}

func (c checkedClient) Viewer(ctx context.Context) (issue.User, error) {
	if err := c.check(); err != nil {
		return issue.User{}, err
	}
	return c.Client.Viewer(ctx)
}

// mayPublish refuses everything but the approved plan with that hash and the repo of the session.
func mayPublish(v *session.Session, hash, repo string) error {
	switch {
	case v.Plan == nil:
		return fmt.Errorf("%w: there is no plan", tracker.ErrNotApproved)
	case planHash(v) != hash:
		return errPlanChanged
	case !approved(v):
		return tracker.ErrNotApproved
	case v.Repo == "" || v.Repo != repo:
		return errOtherRepo
	}
	for _, issue := range v.Issues {
		if !strings.EqualFold(issue.Repo, v.Repo) {
			return tracker.ErrOtherRepo
		}
	}
	return nil
}

// publishLimit leaves time for every write that the plan can need: labels, issues and links.
func publishLimit(p plan.Plan) time.Duration {
	writes := 2 + len(p.Epics) + 2*len(p.Tickets) // each ticket is an issue and a sub-issue
	for _, t := range p.Tickets {
		writes += len(t.After)
	}
	return publishBase + time.Duration(writes)*publishWrite
}

func writePublishError(w http.ResponseWriter, repo string, err error) {
	at := placeOf(repo)
	var failed *issue.Error
	var missing *issue.FieldsError
	called := errors.As(err, &failed)
	status, sentence := http.StatusBadGateway, "Try again, or look at the output of Ideamill: publishing stopped. What is on "+at.name+" already is not created twice."
	switch {
	case errors.Is(err, errPlanChanged):
		writePlanError(w, err)
		return
	case errors.Is(err, session.ErrNotFound), errors.Is(err, session.ErrBadID):
		writeSessionError(w, err)
		return
	case errors.As(err, &missing):
		status, sentence = http.StatusUnprocessableEntity, "Ask who runs "+repo+" to change its fields, because Ideamill cannot fill them: "+
			strings.Join(missing.Fields, "; ")+". Nothing was written."
	case errors.Is(err, tracker.ErrNotApproved):
		status, sentence = http.StatusConflict, "Approve the plan first: nothing is published without an approval of exactly this plan."
	case errors.Is(err, tracker.ErrBusy):
		status, sentence = http.StatusConflict, "Wait until it is finished: this session is being published already."
	case errors.Is(err, errOtherRepo):
		status, sentence = http.StatusConflict, "Pick the repo of the session and look again at what will be created: the session has no repo or another one."
	case errors.Is(err, tracker.ErrOtherRepo):
		status, sentence = http.StatusConflict, "Pick the repo again that this session was published to: its issues are in another one."
	case errors.Is(err, tracker.ErrChanged):
		status, sentence = http.StatusConflict, "Look at the plan and the repo, approve the plan and publish again: they were changed while the issues were written."
	case isNoRepo(err):
		status, sentence = http.StatusNotFound, "Check the name, and that the token in "+at.variable+" may read the repo: "+at.name+" shows no repo "+repo+"."
	case errors.Is(err, issue.ErrToken):
		sentence = "Check " + at.variable + " and start Ideamill again: " + at.name + " does not accept the token."
	case errors.Is(err, context.DeadlineExceeded):
		status, sentence = http.StatusGatewayTimeout, "Go on: "+at.name+" took too long. What is there already is not created twice."
	case errors.Is(err, issue.ErrLimit):
		status, sentence = http.StatusServiceUnavailable, "Go on later: "+at.name+" allows no more calls now. What is there already is not created twice."
	case called && (failed.Status == http.StatusForbidden || failed.Status == http.StatusNotFound):
		sentence = at.refused(repo)
	case called && failed.Status == http.StatusGone && !at.jira:
		sentence = "Turn on the issues of " + repo + " in its settings on GitHub: they are turned off."
	}
	writeError(w, status, sentence)
}
