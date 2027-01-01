package loop

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

const (
	plainTitle  = "Who can read the mails"
	plainAnswer = "Only I can read them."
	askedMails  = "Who may see the mails?"
)

// plainly is a review with one finding that has these plain words.
func plainly(t *testing.T, f session.ReviewFinding, title, answer string) map[string]any {
	t.Helper()
	data, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	one := map[string]any{}
	if err := json.Unmarshal(data, &one); err != nil {
		t.Fatal(err)
	}
	one["plain_title"], one["plain_answer"] = title, answer
	return map[string]any{"findings": []any{one}}
}

func findingOf(review map[string]any) session.ReviewFinding {
	return review["findings"].([]session.ReviewFinding)[0]
}

// aboutBrief is a finding that only the brief could correct and that asks nothing.
func aboutBrief() session.ReviewFinding {
	return session.ReviewFinding{Category: quality.Intent, Severity: quality.Major, Place: "Brief", Quote: "No plant dies in a month",
		Wrong: "S3 has no start for its month.", Write: "Add a date to S3."}
}

// saved is stored with the plain words, as the server stores them.
func saved(s *session.Session, got *Result) *session.Session {
	s = stored(s, got)
	s.PlainQuestions = got.Plain
	return s
}

// says answers all open questions.
func says(s *session.Session, text string) {
	s.Questions = nil
	s.Messages = append(s.Messages, session.Message{Role: "person", Text: text, At: time.Now().Add(time.Minute)})
}

func TestPlainQuestionHidesFinding(t *testing.T) {
	for name, f := range map[string]session.ReviewFinding{"asks": findingOf(asking(askedMails)), "about the brief": aboutBrief()} {
		got, _ := run(t, good(), 3, plainly(t, f, plainTitle, plainAnswer))
		if len(got.Questions) != 1 {
			t.Errorf("%s: questions %+v", name, got.Questions)
			continue
		}
		q := got.Questions[0]
		if q.Title != plainTitle || q.Recommended != plainAnswer || q.Text == "" || f.Asks != "" && q.Text != f.Asks {
			t.Errorf("%s: question %+v", name, q)
		}
		all := strings.Join([]string{q.Title, q.Text, q.Recommended}, "\n")
		if strings.Contains(all, f.Wrong) || strings.Contains(all, f.Write) {
			t.Errorf("%s: the question shows words for the specification: %s", name, all)
		}
		if kept := findingOf(map[string]any{"findings": got.Review.Findings}); kept.Wrong != f.Wrong || kept.Write != f.Write {
			t.Errorf("%s: the finding became %+v", name, kept)
		}
	}
}

// A review that is stored already keeps its plain words for the run that puts its questions.
func TestStoredPlainWordsAreUsed(t *testing.T) {
	s, f := good(), findingOf(asking(askedMails))
	hash := plan.Hash(*s.Plan)
	s.Reviews = map[string]session.Review{plan.HashSpec(s.Specs[hash]): {Plan: hash, Findings: []session.ReviewFinding{f}}}
	s.PlainQuestions = map[string]session.PlainQuestion{f.Key(): {Title: plainTitle, Recommended: plainAnswer}}
	got, _ := run(t, s, 3)
	if len(got.Questions) != 1 || got.Questions[0].Title != plainTitle || got.Questions[0].Recommended != plainAnswer {
		t.Errorf("questions %+v", got.Questions)
	}
}

func TestQuestionWithoutPlainWordsStays(t *testing.T) {
	f, brief := findingOf(asking(askedMails)), aboutBrief()
	for name, test := range map[string]struct {
		review            map[string]any
		title, text, says string
	}{
		"none":            {asking(askedMails), f.Wrong, f.Asks, f.Write},
		"only a title":    {plainly(t, f, plainTitle, " "), f.Wrong, f.Asks, f.Write},
		"only an answer":  {plainly(t, f, "", plainAnswer), f.Wrong, f.Asks, f.Write},
		"about the brief": {map[string]any{"findings": []session.ReviewFinding{brief}}, "The brief, at Brief", brief.Wrong + " What should count?", brief.Write},
	} {
		got, _ := run(t, good(), 3, test.review)
		if len(got.Questions) != 1 {
			t.Errorf("%s: questions %+v", name, got.Questions)
			continue
		}
		if q := got.Questions[0]; q.Title != test.title || q.Text != test.text || q.Recommended != test.says {
			t.Errorf("%s: question %+v", name, q)
		}
	}
}

func TestAnsweredFindingKeepsWrite(t *testing.T) {
	s, f := good(), findingOf(asking(askedMails))
	first, _ := run(t, s, 3, plainly(t, f, plainTitle, plainAnswer))
	s = saved(s, first)
	says(s, plainTitle+": "+plainAnswer)

	// The other findings bring the score below the threshold, so that there is a round.
	review := plainly(t, f, plainTitle, plainAnswer)
	for _, other := range lost(3)["findings"].([]session.ReviewFinding) {
		review["findings"] = append(review["findings"].([]any), other)
	}
	got, model := run(t, s, 3, review, named(s, "For the owner"), lost(0))
	if got.Revision.Rounds != 1 || len(got.Questions) != 0 || got.Spec.Requirements[0].Name != "For the owner" {
		t.Errorf("%d rounds, questions %+v", got.Revision.Rounds, got.Questions)
	}
	var q question
	if err := json.NewDecoder(strings.NewReader(model.prompts[1])).Decode(&q); err != nil {
		t.Fatal(err)
	}
	for _, one := range q.Findings {
		if one.Asks == "" {
			continue
		}
		if one.Asks != f.Asks || one.Place != f.Place || one.Evidence != f.Quote || one.Wrong != f.Wrong || one.Write != f.Write {
			t.Errorf("the model gets %+v", one)
		}
		return
	}
	t.Errorf("the model does not get the finding: %+v", q.Findings)
}

func TestPlainQuestionAskedOnce(t *testing.T) {
	for name, f := range map[string]session.ReviewFinding{"asks": findingOf(asking(askedMails)), "about the brief": aboutBrief()} {
		s := good()
		first, _ := run(t, s, 3, plainly(t, f, plainTitle, plainAnswer))
		if len(first.Questions) != 1 {
			t.Errorf("%s: questions %+v", name, first.Questions)
			continue
		}
		s = saved(s, first)
		says(s, plainAnswer)

		again := f
		again.Wrong = "The readers are not named."
		if again.Asks != "" {
			again.Asks = "Which people can look at the mails?"
		}
		second, _ := run(t, s, 0, plainly(t, again, "The readers of a mail", "Nobody else."))
		if len(second.Questions) != 0 || second.Revision.Open != 0 {
			t.Errorf("%s: asked again: %+v", name, second.Questions)
		}
	}
}

func TestImprovePromptWantsPlainWords(t *testing.T) {
	text := strings.Join(strings.Fields(rules), " ")
	for _, want := range []string{
		"plain words", "language in which the person wrote their idea", "R14", "S45", "no keys of tickets", "no SHALL", `"Add a requirement"`,
		"`write` only as far as that answer agrees",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("improve.md does not say %q", want)
		}
	}
}
