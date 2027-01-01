package settle

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestRequestHasPointNotes(t *testing.T) {
	const noted, older = "This describes visible behaviour. Should it stay?", "How long is a name?"
	sess := sample()
	sess.Plan.Tickets[0].Open = []string{}
	sess.Brief.Risks = []string{session.OpenPointMark + noted, session.OpenPointMark + older}
	sess.Revisions = map[string]session.Revision{"x": {Asked: []session.Asked{{Text: noted, Place: "list"}, {Text: older, Place: "list"}}}}
	sess.PointNotes = map[string]session.PointNote{
		session.QuestionID(noted): {Text: noted, Title: "Note on the currency", Recommended: "The note stays."},
	}
	m := &model{answers: []string{`{"answers": [
{"number": 1, "for": "small", "question": "Does the note on the currency stay?", "answer": "The note stays.", "reason": "It helps."},
{"number": 2, "for": "small", "question": "How long is a name?", "answer": "A name has 40 letters.", "reason": "It fits."}]}`}}
	if _, err := Recommend(t.Context(), m, sess, Collect(sess)); err != nil || len(m.requests) != 1 {
		t.Fatalf("%v after %d requests", err, len(m.requests))
	}
	var sent struct {
		Questions []map[string]any `json:"questions"`
	}
	if err := json.Unmarshal([]byte(m.requests[0].Prompt), &sent); err != nil || len(sent.Questions) != 2 {
		t.Fatalf("sent %+v, %v", sent, err)
	}
	if one := sent.Questions[0]; one["question"] != noted || one["title"] != "Note on the currency" || one["recommended"] != "The note stays." {
		t.Errorf("the model gets %v", one)
	}
	for _, field := range []string{"title", "recommended"} {
		if value, ok := sent.Questions[1][field]; ok {
			t.Errorf("a point without an entry has the %s %v", field, value)
		}
	}
	system := strings.Join(strings.Fields(m.requests[0].System), " ")
	for _, want := range []string{"`title`", `names the thing that it is about, also when the text says only "this"`} {
		if !strings.Contains(system, want) {
			t.Errorf("settle.md does not say %q", want)
		}
	}
}
