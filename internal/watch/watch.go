// Package watch looks for proposals by itself, for each repo that a person turned on: every day or week, within a limit of
// calls to the model and of open proposals. It keeps the settings, the counts and a log in one file.
package watch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/itumor/ideamill/internal/improve"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
)

// How often a repo is looked at.
const (
	EveryDay  = "day"
	EveryWeek = "week"
)

// The highest limits that a person can set.
const (
	MaxCalls = 200
	MaxOpen  = 50
)

const (
	maxLog      = 200              // entries that are kept
	pause       = time.Minute      // between two checks of the clock
	lookTimeout = 15 * time.Minute // for the proposals of one look, with a second try
	dayFormat   = "2006-01-02"
)

// Results of a look.
const (
	Working     = "working"
	Done        = "done"
	Full        = "full"        // enough proposals wait already, so no model was asked
	Failed      = "failed"      // see Entry.Problem
	Stopped     = "stopped"     // a person turned it off meanwhile
	Interrupted = "interrupted" // the program ended meanwhile
)

// What became of a repair that could be published.
const (
	Published = "published"
	Left      = "left" // for a person
)

var (
	// ErrSettings means that settings are outside of the limits.
	ErrSettings = fmt.Errorf("every must be day or week, calls 1 to %d and open 1 to %d", MaxCalls, MaxOpen)
	// ErrCalls means that the calls of this day are used up.
	ErrCalls = errors.New("the limit of calls to the model for today is reached")
	// ErrOff means that a person turned the look or the publishing off.
	ErrOff = errors.New("it was turned off")
)

// Settings are what a person chose for a repo. The zero value of both switches is off.
type Settings struct {
	On      bool   `json:"on"`
	Every   string `json:"every"`   // day or week
	Calls   int    `json:"calls"`   // to the model, at most, in one day
	Open    int    `json:"open"`    // proposals without a decision, at most
	Publish bool   `json:"publish"` // ready repairs of low risk, without asking
}

// Defaults are the settings of a repo that nobody touched.
func Defaults() Settings { return Settings{Every: EveryDay, Calls: 10, Open: 5} }

func (s Settings) check() error {
	if s.Every != EveryDay && s.Every != EveryWeek || s.Calls < 1 || s.Calls > MaxCalls || s.Open < 1 || s.Open > MaxOpen {
		return ErrSettings
	}
	return nil
}

func (s Settings) period() time.Duration {
	if s.Every == EveryWeek {
		return 7 * 24 * time.Hour
	}
	return 24 * time.Hour
}

// Repo is a repo with its settings and what was used.
type Repo struct {
	Repo string `json:"repo"`
	Settings
	Last *time.Time `json:"last,omitempty"` // when the last look began
	Day  string     `json:"day,omitempty"`  // the day that Used belongs to
	Used int        `json:"used"`           // calls to the model on that day
}

// next is when the next look is due. After a break that is once, however many times were missed.
func (r *Repo) next(now time.Time) time.Time {
	if r.Last == nil {
		return now
	}
	return r.Last.Add(r.period())
}

// today forgets the count of an earlier day. A clock that goes back gives no new calls.
func (r *Repo) today(now time.Time) {
	if day := now.Format(dayFormat); day > r.Day {
		r.Day, r.Used = day, 0
	}
}

// Entry is one look in the log.
type Entry struct {
	Repo    string     `json:"repo"`
	Started time.Time  `json:"started"`
	Ended   *time.Time `json:"ended,omitempty"`
	Calls   int        `json:"calls"` // to the model
	Result  string     `json:"result"`
	Problem string     `json:"problem,omitempty"` // a sentence for the person
	Found   []Found    `json:"found"`
}

// Found is a proposal that a look has made.
type Found struct {
	Proposal string `json:"proposal"` // its id
	Title    string `json:"title"`
	Outcome  string `json:"outcome,omitempty"` // published or left; empty if publishing was not tried
	Why      string `json:"why,omitempty"`     // why it was left
	Session  string `json:"session,omitempty"` // id of the session that was opened for it
}

// NotFit is the error of Parts.Publish for a repair that a person has to decide about.
type NotFit struct{ Why string }

func (e *NotFit) Error() string { return "left for a person: " + e.Why }

// Parts are what a Watch works with.
type Parts struct {
	Sessions func() ([]*session.Session, error)
	Backlog  func() (*improve.Backlog, error)
	Provider func() llm.Provider // nil without a model

	// Lock keeps other looks out. If it returns false, one runs, and this look waits for the next check.
	Lock func() (unlock func(), free bool)

	// Publish publishes a repair if it is fit for that, and returns the id of its session if it opened one. It must ask
	// allowed right before it writes, and stop when that or ctx says so. Every call of provider counts.
	Publish func(ctx context.Context, provider llm.Provider, p improve.Proposal, allowed func() error) (sessionID string, err error)

	Now func() time.Time
}

// Watch is safe for concurrent use. Only one may work with a data folder at a time.
type Watch struct {
	parts Parts
	dir   string
	kick  chan struct{} // wakes Run after new settings
	turn  sync.Mutex    // held by Check, so that one look runs at a time

	mu      sync.Mutex // guards the rest
	content *content
	running *run // nil while nothing runs
}

// run is a look in progress.
type run struct {
	repo           string
	ctx            context.Context
	cancel         context.CancelFunc
	publishing     context.Context // ends also when only the publishing is turned off
	stopPublishing context.CancelFunc
}

// Open reads the file in the folder "watch" below dataDir. It starts nothing: that is for Run.
func Open(dataDir string, parts Parts) (*Watch, error) {
	dir := filepath.Join(dataDir, "watch")
	c, err := load(dir)
	if err != nil {
		return nil, err
	}
	// The next change writes this down.
	for i := range c.Log {
		if c.Log[i].Result == Working {
			c.Log[i].Result = Interrupted
		}
	}
	return &Watch{parts: parts, dir: dir, content: c, kick: make(chan struct{}, 1)}, nil
}

// Run starts the looks that are due until ctx ends, and returns after the last one has ended.
func (w *Watch) Run(ctx context.Context) {
	ticker := time.NewTicker(pause)
	defer ticker.Stop()
	for ctx.Err() == nil {
		w.Check(ctx)
		select {
		case <-ctx.Done():
		case <-ticker.C:
		case <-w.kick:
		}
	}
}

// Check runs every look that is due now, one after the other.
func (w *Watch) Check(ctx context.Context) {
	w.turn.Lock()
	defer w.turn.Unlock()
	w.mu.Lock()
	repos := slices.Clone(w.content.Repos)
	w.mu.Unlock()
	for _, r := range repos {
		if ctx.Err() != nil {
			return
		}
		if w.due(&r) {
			w.look(ctx, r.Repo)
		}
	}
}

// due reports whether a look at the repo may start now. Without a call left it waits for the next day.
func (w *Watch) due(r *Repo) bool {
	now := w.parts.Now()
	r.today(now)
	return r.On && !r.next(now).After(now) && r.Used < r.Calls
}

func (w *Watch) look(ctx context.Context, repo string) {
	unlock, free := w.parts.Lock()
	if !free {
		return
	}
	unlock = sync.OnceFunc(unlock)
	defer unlock()
	r, err := w.begin(ctx, repo)
	if err != nil {
		if !errors.Is(err, ErrOff) {
			log.Printf("look at %s: %v", repo, err)
		}
		return
	}
	defer r.cancel()

	made, err := w.propose(r)
	unlock() // a person can look again while repairs are published
	if err == nil {
		w.note(func(e *Entry) {
			for _, p := range made {
				e.Found = append(e.Found, Found{Proposal: p.ID, Title: p.Title})
			}
		})
		w.publish(r, made)
	}
	w.end(ctx, r, err)
}

// begin notes the look on the disk before any model is asked, so that a restart does not start it again.
func (w *Watch) begin(ctx context.Context, repo string) (*run, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	err := w.change(func(c *content) error {
		r := c.repo(repo)
		if r == nil || !w.due(r) {
			return ErrOff // meanwhile
		}
		now := w.now()
		r.Last = &now
		c.Log = append(c.Log, Entry{Repo: r.Repo, Started: now, Result: Working, Found: []Found{}})
		if more := len(c.Log) - maxLog; more > 0 {
			c.Log = slices.Delete(c.Log, 0, more)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	r := &run{repo: repo}
	r.ctx, r.cancel = context.WithCancel(ctx)
	r.publishing, r.stopPublishing = context.WithCancel(r.ctx)
	w.running = r
	return r, nil
}

func (w *Watch) propose(r *run) ([]improve.Proposal, error) {
	provider := w.parts.Provider()
	if provider == nil {
		return nil, errNoModel
	}
	all, err := w.parts.Sessions()
	if err != nil {
		return nil, err
	}
	sessions := slices.DeleteFunc(slices.Clone(all), func(s *session.Session) bool { return !strings.EqualFold(s.Repo, r.repo) })
	backlog, err := w.parts.Backlog()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(r.ctx, lookTimeout)
	defer cancel()
	return improve.ProposeWithin(ctx, counted{w, r, provider}, backlog, sessions, w.settings(r.repo).Open)
}

// publish tries to publish the repairs of this look, if a person allowed that. What fails stays for a person.
func (w *Watch) publish(r *run, made []improve.Proposal) {
	for i, p := range made {
		if p.Kind != improve.KindRepair || w.allowed(r) != nil {
			continue
		}
		id, err := w.parts.Publish(r.publishing, counted{w, r, w.parts.Provider()}, p, func() error { return w.allowed(r) })
		outcome, why := Published, ""
		if err != nil {
			outcome, why = Left, w.whyLeft(r, err)
		}
		w.note(func(e *Entry) { e.Found[i].Outcome, e.Found[i].Why, e.Found[i].Session = outcome, why, id })
	}
}

func (w *Watch) whyLeft(r *run, err error) string {
	var unfit *NotFit
	switch {
	case errors.As(err, &unfit):
		return unfit.Why
	case errors.Is(err, ErrCalls):
		return "The limit of calls to the model for today is reached."
	case w.allowed(r) != nil:
		return "It was stopped."
	}
	log.Printf("publish a repair for %s: %v", r.repo, err)
	return "It failed. The output of Ideamill says why."
}

// allowed returns nil while the switch for the publishing is on and nobody stopped this look.
func (w *Watch) allowed(r *run) error {
	if s := w.settings(r.repo); r.publishing.Err() != nil || !s.On || !s.Publish {
		return ErrOff
	}
	return nil
}

var errNoModel = errors.New("there is no model")

// end notes how the look ended. program is the context of the whole program.
func (w *Watch) end(program context.Context, r *run, err error) {
	result, problem := Done, ""
	switch {
	case program.Err() != nil:
		result = Interrupted
	case r.ctx.Err() != nil:
		result = Stopped
	case err == nil:
	case errors.Is(err, improve.ErrFull):
		result = Full
	case errors.Is(err, ErrCalls):
		result, problem = Failed, "The limit of calls to the model for today was reached before there was a usable answer."
	case errors.Is(err, errNoModel):
		result, problem = Failed, "Start Ideamill with a model: there is none."
	default:
		log.Printf("look at %s: %v", r.repo, err)
		result, problem = Failed, "No proposals could be made. The output of Ideamill says why."
	}
	w.note(func(e *Entry) {
		now := w.now()
		e.Ended, e.Result, e.Problem = &now, result, problem
	})
	w.mu.Lock()
	defer w.mu.Unlock()
	w.running = nil
}

// note changes the entry of the look that runs. It is not worth an end of the look if the disk refuses it.
func (w *Watch) note(edit func(*Entry)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	next := w.content.clone()
	edit(&next.Log[len(next.Log)-1])
	w.content = next
	if err := next.write(w.dir); err != nil {
		log.Printf("log of the looks: %v", err)
	}
}

// counted is the model of one look. A call is on the disk before it is sent, so a crash cannot hide one.
type counted struct {
	watch    *Watch
	run      *run
	provider llm.Provider
}

func (m counted) Complete(ctx context.Context, r llm.Request) (json.RawMessage, error) {
	if err := m.watch.count(m.run); err != nil {
		return nil, err
	}
	return m.provider.Complete(ctx, r)
}

func (w *Watch) count(r *run) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if r.ctx.Err() != nil {
		return ErrOff
	}
	return w.change(func(c *content) error {
		repo := c.repo(r.repo)
		repo.today(w.parts.Now())
		if repo.Used >= repo.Calls {
			return ErrCalls
		}
		repo.Used++
		c.Log[len(c.Log)-1].Calls++
		return nil
	})
}

// change lets edit change a copy, which counts once it is on the disk. The caller holds mu.
func (w *Watch) change(edit func(*content) error) error {
	next := w.content.clone()
	if err := edit(next); err != nil {
		return err
	}
	if err := next.write(w.dir); err != nil {
		return err
	}
	w.content = next
	return nil
}

func (w *Watch) settings(repo string) Settings {
	w.mu.Lock()
	defer w.mu.Unlock()
	if r := w.content.repo(repo); r != nil {
		return r.Settings
	}
	return Defaults()
}

// Save stores the settings of a repo. What it turns off ends at once, also a look that runs.
func (w *Watch) Save(repo string, s Settings) error {
	if err := s.check(); err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if r := w.running; r != nil && strings.EqualFold(r.repo, repo) {
		if !s.On {
			r.cancel()
		}
		if !s.Publish {
			r.stopPublishing()
		}
	}
	err := w.change(func(c *content) error {
		if r := c.repo(repo); r != nil {
			r.Settings = s
		} else {
			c.Repos = append(c.Repos, Repo{Repo: repo, Settings: s})
		}
		return nil
	})
	if err != nil {
		// Nothing gets turned on that is not on the disk, but off holds at once.
		next := w.content.clone()
		if r := next.repo(repo); r != nil {
			r.On, r.Publish = r.On && s.On, r.Publish && s.Publish
		}
		w.content = next
		return err
	}
	select {
	case w.kick <- struct{}{}:
	default: // Run is about to check anyway
	}
	return nil
}

// Stop ends the look that runs and turns every repo and its publishing off. That holds in this program also if the
// disk refuses it; the error then says that the next start would find the old settings.
func (w *Watch) Stop() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.running != nil {
		w.running.cancel()
	}
	next := w.content.clone()
	for i := range next.Repos {
		next.Repos[i].On, next.Repos[i].Publish = false, false
	}
	w.content = next
	return next.write(w.dir)
}

// State is what the page shows.
type State struct {
	Working bool        `json:"working"`
	Repos   []RepoState `json:"repos"`
	Log     []Entry     `json:"log"` // the newest first
}

// RepoState is a repo with the time of its next look, which is missing while it is off.
type RepoState struct {
	Repo
	Next *time.Time `json:"next,omitempty"`
}

// State returns the settings and the log. A repo of names that nobody touched has the Defaults.
func (w *Watch) State(names []string) State {
	w.mu.Lock()
	defer w.mu.Unlock()
	c, now := w.content.clone(), w.parts.Now()
	for _, name := range names {
		if c.repo(name) == nil {
			c.Repos = append(c.Repos, Repo{Repo: name, Settings: Defaults()})
		}
	}
	slices.SortFunc(c.Repos, func(a, b Repo) int { return strings.Compare(a.Repo, b.Repo) })
	slices.Reverse(c.Log)
	state := State{Working: w.running != nil, Repos: []RepoState{}, Log: append([]Entry{}, c.Log...)}
	for _, r := range c.Repos {
		r.today(now)
		one := RepoState{Repo: r}
		if r.On {
			next := r.next(now)
			if tomorrow := time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, now.Location()); r.Used >= r.Calls && next.Before(tomorrow) {
				next = tomorrow
			}
			one.Next = &next
		}
		state.Repos = append(state.Repos, one)
	}
	return state
}

// now has no monotonic part, so a time is the same after it was read from the file.
func (w *Watch) now() time.Time { return w.parts.Now().UTC().Round(0) }
