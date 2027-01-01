package server

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/itumor/ideamill/internal/quickstart"
	"github.com/itumor/ideamill/internal/session"
)

// The chat shows the text from the first moment, also while the interview still works and after a stop in it.
func TestQuickKeepsTextFromTheStart(t *testing.T) {
	s := fakeServer(t, quickDrop)
	id := create(t, s, `{"title": "Plants"}`).ID
	g := newGate(s)
	startIt(t, s, id, "")
	<-g.started
	v := read(t, s, id)
	if v.QuickText["latest"] != quickText || len(v.Messages) != 0 {
		t.Errorf("during the interview the text is %q with %d messages", v.QuickText["latest"], len(v.Messages))
	}
	call(s, "POST", "/api/sessions/"+id+"/quick/stop", "")
	ended(t, s, id)
	if v := read(t, s, id); v.QuickText["latest"] != quickText {
		t.Errorf("after the stop the text is %q", v.QuickText["latest"])
	}
}

func TestListNamesQuickStarts(t *testing.T) {
	s := fakeServer(t, quickDrop)
	states := func() map[string]string {
		t.Helper()
		list := answer[[]map[string]json.RawMessage](t, call(s, "GET", "/api/sessions", ""), http.StatusOK)
		found := map[string]string{}
		for _, entry := range list {
			raw, ok := entry["quick_state"]
			if !ok {
				continue
			}
			var id, state string
			if err := json.Unmarshal(entry["id"], &id); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal(raw, &state); err != nil {
				t.Fatal(err)
			}
			found[id] = state
		}
		return found
	}

	create(t, s, `{"title": "By hand"}`)
	id := create(t, s, `{"title": "Plants"}`).ID
	cut := create(t, s, `{"title": "Cut off"}`).ID
	change(t, s, cut, func(v *session.Session) { v.SetQuick(quickstart.New(quickstart.Steps{})) })

	g := newGate(s)
	startIt(t, s, id, "")
	<-g.started
	if got := states(); len(got) != 2 || got[id] != session.QuickRunning || got[cut] != session.QuickStopped {
		t.Errorf("while one runs: %v", got)
	}
	call(s, "POST", "/api/sessions/"+id+"/quick/stop", "")
	ended(t, s, id)
	if got := states(); got[id] != session.QuickStopped {
		t.Errorf("after the stop: %v", got)
	}
}
