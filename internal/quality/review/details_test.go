package review

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func TestReviewGetsDetails(t *testing.T) {
	const reason = "A mail at night wakes the family."
	sess := written()
	spec := sess.Specs[plan.Hash(*sess.Plan)]
	spec.Requirements[1].From = nil
	if strings.Contains(promptFor(t, sess), `"details"`) {
		t.Error("the reviewer gets a list without an entry")
	}
	statement := sess.ConfirmedStatements()[0].ID
	sess.NoteDetails(map[string]session.Detail{"R2": {Text: spec.Requirements[1].Text, Statement: statement, Reason: reason}})
	var got struct {
		Details []struct{ ID, Statement, Reason string }
	}
	if err := json.NewDecoder(strings.NewReader(promptFor(t, sess))).Decode(&got); err != nil {
		t.Fatal(err)
	}
	if len(got.Details) != 1 || got.Details[0].ID != "R2" || got.Details[0].Statement != statement || got.Details[0].Reason != reason {
		t.Errorf("the reviewer gets %+v", got.Details)
	}
	if !strings.Contains(rules, "A wrong entry of `details`") {
		t.Error("review.md does not say that the reviewer can object")
	}

	// An objection can quote the requirement or the reason.
	for _, quote := range []string{spec.Requirements[1].Text, reason} {
		found := review(t, sess, nil, finding(func(f *session.ReviewFinding) {
			f.Quote, f.Wrong, f.Write = quote, "A person decides when mails come.", "Ask the person."
		}))
		if len(found) != 1 || found[0].Place != "R2" {
			t.Errorf("the objection with %q became %+v", quote, found)
		}
	}
}
