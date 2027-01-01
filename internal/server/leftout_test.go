package server

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	makeplan "github.com/itumor/ideamill/internal/plan/make"
)

const epicWords = "Make a second epic for the tap, and mail it"

var epicLeftOut = makeplan.LeftOut{Wish: "Make a second epic for the tap", Why: "Epics cannot be changed here."}

func leftOutAnswer(t *testing.T, changes []plan.Change, left ...makeplan.LeftOut) string {
	t.Helper()
	return text(t, map[string]any{"changes": changes, "left_out": left})
}

func wantMailChange(t *testing.T, got instructionAnswer) {
	t.Helper()
	if len(got.Changes) != 1 || got.Changes[0].Key != "send" || got.Hash == "" {
		t.Errorf("proposed %+v, want the change of send", got)
	}
}

func TestInstructionLeftOut(t *testing.T) {
	s := fakeServer(t, leftOutAnswer(t, []plan.Change{renamed("send", "Mail it")}, epicLeftOut), leftOutAnswer(t, []plan.Change{}, epicLeftOut))
	id := withExport(t, s)
	got := answer[instructionAnswer](t, instruct(s, id, epicWords), http.StatusOK)
	wantMailChange(t, got)
	if !slices.Equal(got.LeftOut, []makeplan.LeftOut{epicLeftOut}) {
		t.Errorf("left out %+v", got.LeftOut)
	}
	got = answer[instructionAnswer](t, instruct(s, id, epicWords), http.StatusOK)
	if len(got.Changes) != 0 || !slices.Equal(got.LeftOut, []makeplan.LeftOut{epicLeftOut}) {
		t.Errorf("without changes: %+v", got)
	}
}

func TestInstructionLeftOutNeverNull(t *testing.T) {
	s := fakeServer(t, changesAnswer(t, renamed("send", "Mail it")), `{"changes": [], "left_out": null}`)
	id := withExport(t, s)
	w := instruct(s, id, epicWords)
	wantMailChange(t, answer[instructionAnswer](t, w, http.StatusOK))
	for _, body := range []string{w.Body.String(), instruct(s, id, epicWords).Body.String()} {
		if !strings.Contains(body, `"left_out":[]`) { // the page expects a list
			t.Errorf("body %s", body)
		}
	}
}

func TestInstructionLeftOutNotQuoted(t *testing.T) {
	other := makeplan.LeftOut{Wish: "Make a third epic", Why: "Nobody said this."}
	s := fakeServer(t, leftOutAnswer(t, []plan.Change{renamed("send", "Mail it")}, other))
	w := instruct(s, withExport(t, s), epicWords)
	wantMailChange(t, answer[instructionAnswer](t, w, http.StatusOK))
	if strings.Contains(w.Body.String(), other.Wish) {
		t.Errorf("body %s", w.Body)
	}
}
