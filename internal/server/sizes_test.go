package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
)

func TestLargeTicketInReadinessAndRelease(t *testing.T) {
	s := sessionServer(t)
	h := withLabelHub(t, s)
	id, now := specified(t, s)
	spec := now.Spec
	spec.Sizes = map[string]string{"send": plan.SizeLarge, "store": plan.SizeSmall}
	now = answer[specReport](t, putSpec(t, s, id, now.Hash, now.SpecHash, spec), http.StatusOK)

	for _, score := range report(t, s, id).Scores {
		large := score.Key == "send"
		if ready := score.Result.Result == readiness.Ready; ready == large {
			t.Errorf("%s is %+v", score.Key, score)
		}
		if large && (len(score.Problems) != 1 || !strings.Contains(score.Problems[0].Text, "split it")) {
			t.Errorf("the findings are %+v", score.Problems)
		}
	}

	answer[session.Session](t, approveBoth(s, id, now.Hash, now.SpecHash), http.StatusOK)
	answer[publishReport](t, publish(s, id, now.Hash, "octo/shop", false), http.StatusOK)
	h.calls, h.writes = nil, nil
	wantError(t, releaseThem(t, s, id, now.Hash, "octo/shop", "store", "send"), http.StatusUnprocessableEntity)
	if len(h.calls) != 0 {
		t.Errorf("GitHub was called: %v", h.calls)
	}
	got := answer[tracker.ReleaseResult](t, releaseThem(t, s, id, now.Hash, "octo/shop", "store"), http.StatusOK)
	if len(got.Released) != 1 || got.Released[0].Key != "store" {
		t.Errorf("got %+v", got)
	}
}
