package loop

import (
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func TestOpenPointKeepsTitleAndRecommendation(t *testing.T) {
	for _, mode := range []string{"autonomous", "guided"} {
		s := good()
		s.Mode = mode
		got, _ := run(t, s, 3, plainly(t, findingOf(asking(askedMails)), plainTitle, plainAnswer))
		if mode == "guided" {
			if len(got.Questions) != 1 || len(got.PointNotes) != 0 {
				t.Errorf("%s: questions %+v, notes %+v", mode, got.Questions, got.PointNotes)
			}
			continue
		}
		if len(got.OpenPoints) != 1 || got.OpenPoints[0] != askedMails {
			t.Errorf("%s: open points %q", mode, got.OpenPoints)
		}
		note := got.PointNotes[session.QuestionID(askedMails)]
		if note.Text != askedMails || note.Title != plainTitle || note.Recommended != plainAnswer {
			t.Errorf("%s: notes %+v", mode, got.PointNotes)
		}
	}
}

func TestImprovePromptWantsQuestionByItself(t *testing.T) {
	text := strings.Join(strings.Fields(rules), " ")
	for _, want := range []string{"can be understood by itself", "names the thing", `never begins with a word such as "this"`, "Numbers of tasks such as 2.1 do not stand in it"} {
		if !strings.Contains(text, want) {
			t.Errorf("improve.md does not say %q", want)
		}
	}
}
