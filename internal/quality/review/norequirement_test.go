package review

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

func TestReviewGetsNoRequirement(t *testing.T) {
	const decision, reason = "The mails are in German", "It is about the taste of the family."
	sess := written()
	sess.Brief.Decisions = []session.Decision{{What: decision}}
	sess.NumberStatements(session.NoMessage, nil)
	id := ""
	for _, st := range sess.Statements {
		if st.Kind == session.KindDecision {
			id = st.ID
		}
	}
	if strings.Contains(promptFor(t, sess), "no_requirement") {
		t.Error("the reviewer gets a list without an entry")
	}
	sess.NoteNoRequirement(map[string]session.NoRequirement{id: {Text: decision, Reason: reason}})
	var got struct {
		List []struct{ ID, Reason string } `json:"no_requirement"`
	}
	if err := json.NewDecoder(strings.NewReader(promptFor(t, sess))).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.List) != 1 || got.List[0].ID != id || got.List[0].Reason != reason {
		t.Errorf("the reviewer gets %+v", got.List)
	}
	if !strings.Contains(rules, "`no_requirement`") {
		t.Error("review.md does not say what the list is")
	}

	// An objection can quote the decision or the reason.
	for _, quote := range []string{decision, reason} {
		found := review(t, sess, nil, finding(func(f *session.ReviewFinding) {
			f.Place, f.Quote, f.Wrong, f.Write = id, quote, "It says what the program writes.", "Write a requirement for the language."
		}))
		if len(found) != 1 || found[0].Place != id || found[0].Category != quality.Specification {
			t.Errorf("the objection with %q became %+v", quote, found)
		}
	}
}
