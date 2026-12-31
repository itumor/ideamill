package tracker

import (
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

func TestLookRemembersThatTicketWasStuck(t *testing.T) {
	s := released(t)
	done := closedPull(10, 9, true)
	look := func(issue github.Issue, others []github.Issue, events ...github.Event) map[string]session.Progress {
		t.Helper()
		hub := &past{issues: append(others, issue, numbered(4, "closed", labelDone)), events: map[int][]github.Event{3: events}}
		sess, err := Look(t.Context(), hub, s)
		if err != nil {
			t.Fatal(err)
		}
		return sess.Progress
	}

	no := closedPull(9, 5, false)
	if got := look(numbered(3, "open"), []github.Issue{no}, link(no, 2))["t1"]; got.State != session.ProgressStuck || got.StuckBefore != "" {
		t.Fatalf("the first look: %+v", got)
	}
	again := []github.Event{link(no, 2), label(labelFactory, 6, person)}
	if got := look(numbered(3, "open", labelFactory), []github.Issue{no}, again...)["t1"]; got.State != session.ProgressBuilding || got.StuckBefore != session.CauseRefused {
		t.Errorf("started again: %+v", got)
	}
	for range 2 { // one more look does not forget it
		progress := look(numbered(3, "closed"), []github.Issue{no, done}, append(again, link(done, 8))...)
		if got := progress["t1"]; got.State != session.ProgressMerged || got.StuckBefore != session.CauseRefused {
			t.Errorf("merged in the end: %+v", got)
		}
		if got := progress["t2"]; got.State != session.ProgressMerged || got.StuckBefore != "" {
			t.Errorf("merged at once: %+v", got)
		}
	}
}

// A slow look can end after a later one. Its state is old, but the ticket was stuck all the same.
func TestLateLookIsNotForgotten(t *testing.T) {
	stuck := session.Progress{State: session.ProgressStuck, Cause: session.CauseGivenUp, Read: at(1)}
	merged := session.Progress{State: session.ProgressMerged, Read: at(2)}
	want := merged
	want.StuckBefore = session.CauseGivenUp
	if got := newest(merged, stuck); got != want {
		t.Errorf("the older one comes last: %+v", got)
	}
	if got := newest(stuck, merged); got != want {
		t.Errorf("the older one comes first: %+v", got)
	}
}
