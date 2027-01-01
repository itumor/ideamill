package server

import (
	"net/http"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// plainFlaw is accessFlaw with plain words.
func plainFlaw(t *testing.T, title, recommended string) string {
	t.Helper()
	more := strings.TrimPrefix(text(t, map[string]string{"plain_title": title, "plain_answer": recommended}), "{")
	return strings.TrimSuffix(accessFlaw(t), "}]}") + "," + more + "]}"
}

func TestAcceptedPlainAnswerCorrectsFinding(t *testing.T) {
	const title, recommended = "Who can open the list", "Only I can open it."
	const corrected = "The system SHALL list the plants for send to administrators only."
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		ready := text(t, map[string]any{"say": "Good.", "against": "A list may be enough.", "verdict": "ready", "questions": []any{}, "brief": read(t, s, id).Brief})
		// After the answer the gap is still there, with others that bring the score below the threshold.
		second := strings.TrimSuffix(plainFlaw(t, title, recommended), "]}") + "," + strings.TrimPrefix(flaws(t, 4), `{"findings":[`)
		return []string{plainFlaw(t, title, recommended), ready, second, betterText(t, s, id, corrected), flaws(t, 0)}
	})
	heard := &listening{Provider: s.provider}
	s.provider = heard

	if got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK); got.Asked != 1 {
		t.Fatalf("answer %+v", got)
	}
	v := read(t, s, id)
	if len(v.Questions) != 1 || v.Questions[0].Title != title || v.Questions[0].Recommended != recommended || len(v.PlainQuestions) != 1 {
		t.Fatalf("questions %+v, stored %+v", v.Questions, v.PlainQuestions)
	}

	// The page sends the recommendation in this form.
	said := "Yes to all:\n- " + v.Questions[0].Title + ": " + v.Questions[0].Recommended
	answer[session.Session](t, say(s, id, said), http.StatusOK)
	stored := false
	for _, m := range read(t, s, id).Messages {
		stored = stored || m.Role == "person" && m.Text == said
	}
	if !stored {
		t.Error("the plain answer is no message of the person")
	}

	got := answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if got.Rounds != 1 || got.Asked != 0 || !got.Changed || getSpec(t, s, id).Spec.Requirements[0].Text != corrected {
		t.Errorf("answer %+v", got)
	}
	if len(heard.prompts) != 5 {
		t.Fatalf("%d calls of the model, want 5", len(heard.prompts))
	}
	for _, want := range []string{recommended, `"asks":"` + accessQuestion + `"`, `"write":"Only administrators have access."`} {
		if !strings.Contains(heard.prompts[3], want) {
			t.Errorf("the improvement does not get %q", want)
		}
	}
}

// A review on its own stores the plain words too, so that improving can use them later.
func TestReviewStoresPlainWords(t *testing.T) {
	s, id, hash := perfect(t, plainFlaw(t, "Who can open the list", "Only I can open it."))
	answer[qualityReport](t, call(s, "POST", "/api/sessions/"+id+"/review", `{"plan_sha256": "`+hash+`"}`), http.StatusOK)
	if v := read(t, s, id); len(v.PlainQuestions) != 1 {
		t.Errorf("stored %+v", v.PlainQuestions)
	}
	s.provider = nobody{t}
	answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)
	if v := read(t, s, id); len(v.Questions) != 1 || v.Questions[0].Recommended != "Only I can open it." {
		t.Errorf("questions %+v", v.Questions)
	}
}
