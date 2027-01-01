package settle

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// recommended asks about three questions in one ticket. same has same_as of each, and "" leaves the field out.
func recommended(t *testing.T, same [3]string, who ...string) (*session.Session, []Proposal) {
	t.Helper()
	sess := sample()
	sess.Plan.Tickets[0].Open = []string{"First wording?", "Second wording?", "Third wording?"}
	entries := []string{}
	for i, as := range same {
		entry := fmt.Sprintf(`"number": %d, "for": "small", "question": "Question %d?", "answer": %q, "reason": "It helps."`, i+1, i+1, reply)
		if slices.Contains(who, fmt.Sprint(i+1)) {
			entry = strings.Replace(entry, "small", "person", 1)
		}
		if as != "" {
			entry += `, "same_as": ` + as
		}
		entries = append(entries, "{"+entry+"}")
	}
	m := &model{answers: []string{`{"answers": [` + strings.Join(entries, ",") + `]}`}}
	got, err := Recommend(t.Context(), m, sess, Collect(sess))
	if err != nil || len(got) != 3 || len(m.requests) != 1 {
		t.Fatalf("got %+v, %v after %d requests", got, err, len(m.requests))
	}
	Join(sess, got)
	return sess, got
}

// wantTexts wants one entry for each text, with those that ask the same behind it.
func wantTexts(t *testing.T, sess *session.Session, want ...string) {
	t.Helper()
	got := []string{}
	for _, one := range Group(sess, Collect(sess)) {
		got = append(got, strings.Join(append([]string{one.Text}, one.same...), "|"))
	}
	if !slices.Equal(got, want) {
		t.Errorf("the questions are %q, want %q", got, want)
	}
}

func TestSameAsUnknownOrItselfChangesNothing(t *testing.T) {
	for name, same := range map[string][3]string{
		"unknown":      {"", "4", ""},
		"negative":     {"", "-1", ""},
		"itself":       {"", "2", ""},
		"a circle":     {"2", "1", ""},
		"a big circle": {"2", "3", "1"},
	} {
		t.Run(name, func(t *testing.T) {
			sess, got := recommended(t, same)
			for _, p := range got {
				if !p.Small || p.SameAs != "" {
					t.Errorf("%+v", p)
				}
			}
			wantTexts(t, sess, "First wording?", "Second wording?", "Third wording?")
			if len(sess.SameQuestions) != 0 {
				t.Errorf("groups %q", sess.SameQuestions)
			}
		})
	}
}

func TestWithoutSameAsNothingChanges(t *testing.T) {
	sess, got := recommended(t, [3]string{})
	for _, p := range got {
		if !p.Small || p.SameAs != "" || p.Answer != reply {
			t.Errorf("%+v", p)
		}
	}
	if len(sess.SameQuestions) != 0 {
		t.Errorf("groups %q", sess.SameQuestions)
	}
	wantTexts(t, sess, "First wording?", "Second wording?", "Third wording?")
	var schema struct {
		Properties struct {
			Answers struct {
				Items struct {
					Required   []string                   `json:"required"`
					Properties map[string]json.RawMessage `json:"properties"`
				} `json:"items"`
			} `json:"answers"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(settleSchema, &schema); err != nil {
		t.Fatal(err)
	}
	items := schema.Properties.Answers.Items
	if _, ok := items.Properties["same_as"]; !ok || slices.Contains(items.Required, "same_as") {
		t.Error("same_as has to be known and optional")
	}
}

func TestSameAsGroups(t *testing.T) {
	sess, _ := recommended(t, [3]string{"3", "3", ""})
	wantTexts(t, sess, "Third wording?|First wording?|Second wording?")

	// Of a chain only the link counts whose end names nothing.
	sess, _ = recommended(t, [3]string{"", "1", "2"})
	wantTexts(t, sess, "First wording?|Second wording?", "Third wording?")
}

func TestSameAsForPersonAsAWhole(t *testing.T) {
	for _, who := range []string{"1", "2"} {
		_, got := recommended(t, [3]string{"", "1", ""}, who)
		if got[0].Small || got[1].Small || !got[2].Small {
			t.Errorf("number %s is for the person: %+v", who, got)
		}
	}
	// The interview can write one of them later.
	sess, _ := recommended(t, [3]string{"", "1", ""})
	sess.Questions = []session.Question{{ID: "r1q1", Text: "Second wording?"}}
	if open := Group(sess, Collect(sess)); len(open) != 2 || !open[0].Person || open[1].Person {
		t.Errorf("open %+v", open)
	}
}
