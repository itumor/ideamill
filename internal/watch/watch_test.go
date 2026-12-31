package watch

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/improve"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

const shop, other = "ann/shop", "ann/other"

const day = 24 * time.Hour

// world is everything around a Watch. Its clock stands still until the test moves it.
type world struct {
	t        *testing.T
	dir      string
	now      time.Time
	sessions []*session.Session
	backlog  *improve.Backlog
	watch    *Watch
	busy     bool // a person looks by hand

	mu      sync.Mutex
	asked   int
	answer  func(n int) (string, error) // of the n-th call, counted from 1
	publish func(ctx context.Context, provider llm.Provider, p improve.Proposal, allowed func() error) (string, error)
}

func (w *world) Complete(ctx context.Context, _ llm.Request) (json.RawMessage, error) {
	w.mu.Lock()
	w.asked++
	n := w.asked
	w.mu.Unlock()
	answer, err := w.answer(n)
	return json.RawMessage(answer), errors.Join(err, ctx.Err())
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, dir: t.TempDir(), now: time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)}
	for i, repo := range []string{shop, other} {
		w.sessions = append(w.sessions, &session.Session{
			ID: fmt.Sprintf("%016x", i+1), Repo: repo, Stage: session.StagePublished, Plan: &plan.Plan{},
			Feedback: map[string]session.Feedback{},
		})
	}
	var err error
	if w.backlog, err = improve.Open(w.dir); err != nil {
		t.Fatal(err)
	}
	w.answer = func(n int) (string, error) { return w.steps(1, fmt.Sprintf("Step %d", n)), nil }
	w.publish = func(context.Context, llm.Provider, improve.Proposal, func() error) (string, error) {
		t.Error("published without the switch")
		return "", nil
	}
	w.start()
	return w
}

// start is a start of the program: only what is on the disk stays.
func (w *world) start() {
	w.t.Helper()
	var err error
	w.watch, err = Open(w.dir, Parts{
		Sessions: func() ([]*session.Session, error) { return w.sessions, nil },
		Backlog:  func() (*improve.Backlog, error) { return w.backlog, nil },
		Provider: func() llm.Provider { return w },
		Lock:     func() (func(), bool) { return func() {}, !w.busy },
		Publish: func(ctx context.Context, provider llm.Provider, p improve.Proposal, allowed func() error) (string, error) {
			return w.publish(ctx, provider, p, allowed)
		},
		Now: func() time.Time { return w.now },
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// steps is an answer with repairs of the session with that number, all from its newest feedback.
func (w *world) steps(number int, titles ...string) string {
	list := []map[string]any{}
	for _, title := range titles {
		list = append(list, map[string]any{
			"session": fmt.Sprintf("%016x", number), "kind": "repair", "title": title, "reason": "It is late.", "use": "It is on time.",
			"size": "small", "sources": []string{fmt.Sprintf("F%d", len(w.sessions[number-1].Feedback))},
		})
	}
	data, _ := json.Marshal(map[string]any{"proposals": list})
	return string(data)
}

func (w *world) save(repo string, edit func(*Settings)) {
	w.t.Helper()
	s := Defaults()
	s.On = true
	if edit != nil {
		edit(&s)
	}
	if err := w.watch.Save(repo, s); err != nil {
		w.t.Fatal(err)
	}
}

// check moves the clock, gives both products news and lets the Watch look at the clock.
func (w *world) check(later time.Duration) {
	w.t.Helper()
	w.now = w.now.Add(later)
	for _, s := range w.sessions {
		s.AddFeedback(session.Feedback{Said: w.now.String()})
	}
	w.watch.Check(w.t.Context())
}

func (w *world) want(when string, looks, calls int) {
	w.t.Helper()
	if got := len(w.log()); got != looks || w.asked != calls {
		w.t.Fatalf("%s: %d looks with %d calls, want %d with %d", when, got, w.asked, looks, calls)
	}
}

func (w *world) log() []Entry { return w.watch.State(nil).Log }

func hush(t *testing.T) {
	log.SetOutput(&bytes.Buffer{})
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
}

func TestWatchRhythm(t *testing.T) {
	w := newWorld(t)
	w.check(0)
	w.want("off by default", 0, 0)
	if r := w.watch.State([]string{shop}).Repos; len(r) != 1 || r[0].On || r[0].Publish || r[0].Next != nil {
		t.Errorf("a new repo is %+v", r)
	}

	w.save(shop, nil)
	w.check(0)
	w.want("turned on", 1, 1)
	if e := w.log()[0]; e.Repo != shop || e.Result != Done || e.Calls != 1 || len(e.Found) != 1 || e.Found[0].Title != "Step 1" || e.Ended == nil {
		t.Errorf("the log has %+v", e)
	}
	w.check(day - time.Second)
	w.want("before a day is over", 1, 1)
	w.save(shop, nil) // saving again starts nothing
	w.check(0)
	w.want("saved again", 1, 1)
	w.check(time.Second)
	w.want("after a day", 2, 2)

	w.save(shop, func(s *Settings) { s.Every = EveryWeek })
	w.check(7*day - time.Second)
	w.want("before a week is over", 2, 2)
	w.check(time.Second)
	w.want("after a week", 3, 3)

	w.busy = true
	w.check(7 * day)
	w.want("while a person looks", 3, 3)
	w.busy = false
	w.check(time.Minute)
	w.want("after the person has looked", 4, 4)
}

func TestWatchMakesUpForOneMissedTime(t *testing.T) {
	w := newWorld(t)
	w.save(shop, nil)
	w.check(0)
	w.start()
	w.check(5*day + time.Hour)
	w.want("after five missed days", 2, 2)
	w.check(0)
	w.check(day - time.Second)
	w.want("less than a day later", 2, 2)
	w.check(time.Second)
	w.want("a day later", 3, 3)
}

func TestWatchCallLimit(t *testing.T) {
	hush(t)
	w := newWorld(t)
	w.answer = func(int) (string, error) { return "{}", nil } // is refused, so the model is asked again
	w.save(shop, func(s *Settings) { s.Calls = 1 })
	w.check(0)
	w.want("the second try is over the limit", 1, 1)
	if e := w.log()[0]; e.Result != Failed || e.Calls != 1 || e.Problem == "" {
		t.Errorf("the log has %+v", e)
	}
	w.save(other, func(s *Settings) { s.Calls = 2 })
	w.check(0)
	w.want("another repo has its own limit", 2, 3)

	// The calls of a publishing count too, also after a restart, and midnight gives new ones.
	w = newWorld(t)
	tries := 0
	w.publish = func(ctx context.Context, provider llm.Provider, _ improve.Proposal, _ func() error) (string, error) {
		for {
			if _, err := provider.Complete(ctx, llm.Request{}); err != nil {
				return "", fmt.Errorf("make a plan: %w", err)
			}
			tries++
		}
	}
	w.now = w.now.Add(14 * time.Hour) // 23:00
	w.save(shop, func(s *Settings) { s.Calls, s.Publish = 4, true })
	w.check(0)
	if f := w.log()[0].Found[0]; tries != 3 || w.asked != 4 || f.Outcome != Left || f.Why == "" {
		t.Errorf("%d calls for the plan, %d in all, found %+v", tries, w.asked, f)
	}
	w.start()
	if r := w.watch.State(nil).Repos[0]; r.Used != 4 {
		t.Errorf("%d calls after a restart", r.Used)
	}
	w.now = w.now.Add(time.Hour)
	if r := w.watch.State(nil).Repos[0]; r.Used != 0 {
		t.Errorf("%d calls on a new day", r.Used)
	}
}

// A look that is due on a day without calls waits for the next day.
func TestWatchWaitsForNewCalls(t *testing.T) {
	w := newWorld(t)
	w.save(shop, func(s *Settings) { s.Calls = 1 })
	w.watch.content.Repos[0].Day, w.watch.content.Repos[0].Used = "2026-03-02", 1
	w.check(0)
	w.want("without a call left", 0, 0)
	if next := w.watch.State(nil).Repos[0].Next; next == nil || !next.Equal(time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("the next look is at %v", next)
	}
	w.check(15 * time.Hour)
	w.want("on the next day", 1, 1)
}

func TestWatchProposalLimit(t *testing.T) {
	w := newWorld(t)
	w.answer = func(n int) (string, error) {
		return w.steps(1, fmt.Sprint("a", n), fmt.Sprint("b", n), fmt.Sprint("c", n)), nil
	}
	w.save(shop, func(s *Settings) { s.Open = 2 })
	w.check(0)
	w.want("the first look", 1, 1)
	list, err := w.backlog.List()
	if err != nil || len(list) != 2 {
		t.Fatalf("%d proposals, want 2: %v", len(list), err)
	}
	w.check(day)
	w.want("without room no model is asked", 2, 1)
	if e := w.log()[0]; e.Result != Full || e.Calls != 0 {
		t.Errorf("the log has %+v", e)
	}
	if _, err := w.backlog.PutOff(list[0].ID); err != nil {
		t.Fatal(err)
	}
	w.check(day)
	w.want("with room for one", 3, 2)
	if list, _ = w.backlog.List(); len(list) != 3 {
		t.Errorf("%d proposals, want 3", len(list))
	}
}

func TestWatchStop(t *testing.T) {
	w := newWorld(t)
	w.answer = func(int) (string, error) { // the person presses the button while the model works
		if err := w.watch.Stop(); err != nil {
			t.Error(err)
		}
		return w.steps(1, "Too late"), nil
	}
	w.save(shop, func(s *Settings) { s.Publish = true })
	w.save(other, func(s *Settings) { s.Publish = true })
	w.check(0)
	w.want("the look at the second repo does not start", 1, 1)
	if e := w.log()[0]; e.Result != Stopped || len(e.Found) != 0 {
		t.Errorf("the log has %+v", e)
	}
	if list, _ := w.backlog.List(); len(list) != 0 {
		t.Errorf("stored after the stop: %+v", list)
	}
	w.start()
	w.check(30 * day)
	w.want("a month and a restart later", 1, 1)
	for _, r := range w.watch.State(nil).Repos {
		if r.On || r.Publish {
			t.Errorf("still on: %+v", r)
		}
	}
}

func TestWatchStopWhilePublishing(t *testing.T) {
	for name, stop := range map[string]func(*world){
		"stop":       func(w *world) { w.watch.Stop() },
		"switch off": func(w *world) { w.save(shop, nil) },
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			calls := 0
			w.answer = func(int) (string, error) { return w.steps(1, "One", "Two"), nil }
			w.publish = func(ctx context.Context, _ llm.Provider, _ improve.Proposal, allowed func() error) (string, error) {
				calls++
				if err := allowed(); err != nil {
					t.Errorf("before: %v", err)
				}
				stop(w)
				if ctx.Err() == nil || allowed() == nil {
					t.Error("it could still publish")
				}
				return "", ctx.Err()
			}
			w.save(shop, func(s *Settings) { s.Publish = true })
			w.check(0)
			if found := w.log()[0].Found; calls != 1 || len(found) != 2 || found[0].Outcome != Left || found[1].Outcome != "" {
				t.Errorf("%d calls, found %+v", calls, found)
			}
		})
	}
}

// Off holds at once also if the disk refuses it, and on does not.
func TestWatchBrokenDisk(t *testing.T) {
	w := newWorld(t)
	w.save(shop, nil)
	w.watch.dir = filepath.Join(w.dir, "watch", fileName) // a file, so no folder can be there
	if err := w.watch.Save(other, Settings{On: true, Every: EveryDay, Calls: 1, Open: 1}); err == nil {
		t.Error("turned on without the disk")
	}
	if err := w.watch.Stop(); err == nil {
		t.Error("the person is not told")
	}
	w.check(day)
	w.want("after the stop", 0, 0)
}

func TestWatchRestartStartsNoSecondLook(t *testing.T) {
	w := newWorld(t)
	w.save(shop, nil)
	w.check(0)
	for range 3 {
		w.start()
		w.check(time.Hour)
	}
	w.want("after three restarts", 1, 1)
	if r := w.watch.State(nil).Repos; len(r) != 1 || !r[0].On {
		t.Errorf("the settings are %+v", r)
	}
	w.check(day)
	w.want("a day later", 2, 2)
}

// The program ends without a word while the model works: the disk has to know of the look and of the call by then.
func TestWatchRestartDuringALookStartsNoSecondLook(t *testing.T) {
	w := newWorld(t)
	var atCrash []byte
	file := filepath.Join(w.dir, "watch", fileName)
	w.answer = func(int) (string, error) {
		var err error
		if atCrash, err = os.ReadFile(file); err != nil {
			t.Error(err)
		}
		return "", errors.New("killed")
	}
	hush(t)
	w.save(shop, nil)
	w.check(0)
	if err := os.WriteFile(file, atCrash, 0o600); err != nil {
		t.Fatal(err)
	}
	w.start()
	w.check(time.Hour)
	w.want("after the restart", 1, 1)
	if e := w.log()[0]; e.Result != Interrupted || e.Calls != 1 {
		t.Errorf("the log has %+v", e)
	}
	if r := w.watch.State(nil).Repos[0]; r.Used != 1 {
		t.Errorf("%d calls are counted", r.Used)
	}
}

func TestWatchSettings(t *testing.T) {
	w := newWorld(t)
	for _, s := range []Settings{
		{}, {Every: "hour", Calls: 1, Open: 1}, {Every: EveryDay, Open: 1}, {Every: EveryDay, Calls: 1},
		{Every: EveryDay, Calls: MaxCalls + 1, Open: 1}, {Every: EveryDay, Calls: 1, Open: MaxOpen + 1},
	} {
		if err := w.watch.Save(shop, s); !errors.Is(err, ErrSettings) {
			t.Errorf("%+v: %v", s, err)
		}
	}
	w.save("Ann/Shop", nil)
	if r := w.watch.State([]string{shop}).Repos; len(r) != 1 {
		t.Errorf("two spellings are two repos: %+v", r)
	}
}

// Run looks at once after new settings and ends with its context.
func TestWatchRun(t *testing.T) {
	w := newWorld(t)
	w.sessions[0].AddFeedback(session.Feedback{Said: "Late"})
	asked := make(chan bool)
	w.answer = func(int) (string, error) { asked <- true; return w.steps(1, "One"), nil }
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan bool)
	go func() { w.watch.Run(ctx); close(done) }()
	w.save(shop, nil)
	<-asked
	cancel()
	<-done
}
