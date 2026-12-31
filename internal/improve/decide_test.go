package improve

import (
	"errors"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// one returns a backlog with one proposal about the ticket, F1 and S1.
func one(t *testing.T) (*Backlog, *session.Session, Proposal) {
	t.Helper()
	b, s := open(t), plants()
	s.Feedback["F1"] = session.Feedback{Said: "Late", Understood: "The mail is late."}
	made := run(t, &model{answers: []string{says(t, repair("Send in time", mailIssue, "F1", "S1"))}}, b, s)
	if len(made) != 1 {
		t.Fatalf("made %v", made)
	}
	return b, s, made[0]
}

func stored(t *testing.T, b *Backlog) Proposal {
	t.Helper()
	list, err := b.List()
	if err != nil || len(list) != 1 {
		t.Fatalf("stored %v, %v", list, err)
	}
	return list[0]
}

func TestAcceptAfterABreak(t *testing.T) {
	b, _, p := one(t)
	broken := errors.New("broken")
	if _, err := b.Accept(p.ID, func(Proposal) (string, error) { return "", broken }); !errors.Is(err, broken) {
		t.Errorf("got %v", err)
	}
	if got := stored(t, b); got.State != StateProposed || got.Started != "" || got.Decided != nil {
		t.Errorf("an error stored %+v", got)
	}
	calls := 0
	open := func(Proposal) (string, error) { calls++; return sessionID, nil }
	first, err := b.Accept(p.ID, open)
	if err != nil || first.State != StateAccepted || first.Started != sessionID || first.Decided == nil {
		t.Fatalf("accepted %+v, %v", first, err)
	}
	second, err := b.Accept(p.ID, open)
	if err != nil || second.Started != sessionID || !second.Decided.Equal(*first.Decided) || calls != 2 {
		t.Errorf("again: %+v, %v after %d calls", second, err, calls)
	}
}

func TestWhichDecisionsFollow(t *testing.T) {
	accept := func(b *Backlog, id string) (Proposal, error) {
		return b.Accept(id, func(Proposal) (string, error) { return sessionID, nil })
	}
	reject := func(b *Backlog, id string) (Proposal, error) { return b.Reject(id, " Too dear\n") }
	for _, tc := range []struct {
		name  string
		steps []func(*Backlog, string) (Proposal, error)
		state string
		want  error // of the last step
	}{
		{"put off, then accept", []func(*Backlog, string) (Proposal, error){(*Backlog).PutOff, accept}, StateAccepted, nil},
		{"put off, then reject", []func(*Backlog, string) (Proposal, error){(*Backlog).PutOff, reject}, StateRejected, nil},
		{"put off, then take back", []func(*Backlog, string) (Proposal, error){(*Backlog).PutOff, (*Backlog).TakeBack}, StateProposed, nil},
		{"reject, then take back", []func(*Backlog, string) (Proposal, error){reject, (*Backlog).TakeBack}, StateProposed, nil},
		{"reject, then accept", []func(*Backlog, string) (Proposal, error){reject, accept}, StateRejected, ErrRejected},
		{"reject, then put off", []func(*Backlog, string) (Proposal, error){reject, (*Backlog).PutOff}, StateRejected, ErrRejected},
		{"accept, then reject", []func(*Backlog, string) (Proposal, error){accept, reject}, StateAccepted, ErrAccepted},
		{"accept, then put off", []func(*Backlog, string) (Proposal, error){accept, (*Backlog).PutOff}, StateAccepted, ErrAccepted},
		{"accept, then take back", []func(*Backlog, string) (Proposal, error){accept, (*Backlog).TakeBack}, StateAccepted, ErrAccepted},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b, _, p := one(t)
			for i, step := range tc.steps {
				var want error
				if i == len(tc.steps)-1 {
					want = tc.want
				}
				if _, err := step(b, p.ID); !errors.Is(err, want) {
					t.Fatalf("step %d: %v, want %v", i+1, err, want)
				}
			}
			got := stored(t, b)
			if got.State != tc.state || (got.Why == "Too dear") != (tc.state == StateRejected) || (got.Decided == nil) != (tc.state == StateProposed) {
				t.Errorf("stored %+v", got)
			}
		})
	}
}

func TestRejectNeedsAReason(t *testing.T) {
	b, _, p := one(t)
	for _, why := range []string{"", " \n", strings.Repeat("ä", MaxReason+1)} {
		if _, err := b.Reject(p.ID, why); !errors.Is(err, ErrNoReason) {
			t.Errorf("%.10q: %v", why, err)
		}
	}
	if got := stored(t, b); got.State != StateProposed {
		t.Errorf("stored %+v", got)
	}
}

func TestReasonReachesTheNextLook(t *testing.T) {
	b, s, p := one(t)
	if _, err := b.Reject(p.ID, "Too dear"); err != nil {
		t.Fatal(err)
	}
	s.Feedback["F2"] = session.Feedback{Said: "The list is fine"}
	m := &model{answers: []string{says(t)}}
	run(t, m, b, s)
	if old := m.question(t).Earlier; len(old) != 1 || old[0].Why != "Too dear" {
		t.Errorf("the model got the earlier proposals %+v", old)
	}
}

func TestStartHasTheTextsOfItsSources(t *testing.T) {
	_, s, p := one(t)
	start := StartOf(s, p)
	if start.Session != sessionID || start.Title != p.Title || start.Reason != p.Reason || start.Use != p.Use || len(start.Sources) != 3 {
		t.Fatalf("the start is %+v", start)
	}
	for i, want := range []string{"Send the mail", "The mail is late.", "an app"} {
		if got := start.Sources[i]; got.ID != p.Sources[i].ID || !strings.Contains(got.Text, want) {
			t.Errorf("source %d is %+v, want %q in it", i+1, got, want)
		}
	}
	s.Plan, s.Feedback, s.Statements = nil, nil, nil
	for _, sess := range []*session.Session{s, nil} {
		texts := Texts(sess, p.Sources)
		if len(texts) != 3 || texts[0].ID != mailIssue {
			t.Fatalf("lost sources: %+v", texts)
		}
		for _, source := range texts {
			if source.Text != "" {
				t.Errorf("a lost source says %q", source.Text)
			}
		}
	}
}
