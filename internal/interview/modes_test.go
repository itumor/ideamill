package interview

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

const (
	plantIdea = "A reminder to water the plants of our office"
	payPoint  = "Who pays for the chat?"
	seePoint  = "Who may see the names on the list?"
)

func questionsOf(n int) []question {
	return slices.Repeat([]question{{Title: "Who", Text: "Is it for your own team?", Recommended: "Yes, only for your own team."}}, n)
}

func guidedAnswer() answer {
	a := askAnswer()
	a.Questions = questionsOf(4)
	return a
}

func assistedAnswer() answer {
	a := askAnswer()
	a.Questions = questionsOf(2)
	a.Brief.Assumptions = []string{"The reminder comes on Monday"}
	a.Reasons = []reason{{"The reminder comes on Monday", "The week starts then", "none"}}
	return a
}

func autonomousAnswer() answer {
	a := readyAnswer()
	a.Brief.Decisions = nil
	a.Brief.Assumptions = []string{"The reminder comes on Monday", "The team uses its chat."}
	a.Reasons = []reason{
		{"The reminder comes on Monday", "The week starts then", "none"},
		{"The team uses its chat.", "Nothing new\nto open", "none"},
	}
	a.OpenPoints = []string{payPoint, seePoint}
	return a
}

func inMode(mode string) *session.Session { return &session.Session{Mode: mode} }

func TestModesSameIdea(t *testing.T) {
	for _, tc := range []struct {
		mode      string
		sent      string // the mode that the model sees
		answer    answer
		questions int
		points    int
	}{
		{"", "guided", guidedAnswer(), 4, 0},
		{"guided", "guided", guidedAnswer(), 4, 0},
		{"assisted", "assisted", assistedAnswer(), 2, 0},
		{"autonomous", "autonomous", autonomousAnswer(), 0, 2},
	} {
		t.Run("mode "+tc.mode, func(t *testing.T) {
			p := newFake(t, tc.answer)
			got := play(t, p, inMode(tc.mode), plantIdea)
			if len(got.Questions) != tc.questions || len(got.Brief.OpenPoints()) != tc.points || len(p.requests) != 1 {
				t.Errorf("%d requests, got %+v", len(p.requests), got)
			}
			var data struct {
				Mode string `json:"mode"`
			}
			if err := json.Unmarshal([]byte(p.requests[0].Prompt), &data); err != nil || data.Mode != tc.sent {
				t.Errorf("the model sees the mode %q, error %v", data.Mode, err)
			}
			if p.requests[0].System != systemPrompt {
				t.Error("the mode changed the rules")
			}
		})
	}
}

func TestAutonomousOneRound(t *testing.T) {
	p := newFake(t, autonomousAnswer())
	got := play(t, p, inMode("autonomous"), plantIdea)
	if got.Verdict != VerdictReady || len(got.Questions) != 0 || len(p.requests) != 1 {
		t.Fatalf("%d requests, got %+v", len(p.requests), got)
	}
	b := got.Brief
	if b.Problem == "" || b.Outcome == "" || len(b.InScope) == 0 || len(b.Decisions) != 0 {
		t.Errorf("the brief is not finished: %+v", b)
	}
	want := []string{"The reminder comes on Monday. Why: The week starts then", "The team uses its chat. Why: Nothing new to open"}
	if !slices.Equal(b.Assumptions, want) {
		t.Errorf("assumptions %q, want %q", b.Assumptions, want)
	}
	if points := b.OpenPoints(); !slices.Equal(points, []string{payPoint, seePoint}) {
		t.Errorf("open points %q", points)
	}

	drop := dropAnswer()
	drop.Brief = autonomousAnswer().Brief
	drop.Reasons = autonomousAnswer().Reasons
	if got := play(t, newFake(t, drop), inMode("autonomous"), plantIdea); got.Verdict != VerdictDrop || got.Brief.Problem == "" {
		t.Errorf("a drop: %+v", got)
	}
}

func TestAssumptionsKeepTheirReasons(t *testing.T) {
	sess := inMode("autonomous")
	first := autonomousAnswer()
	want := play(t, newFake(t, first), sess, plantIdea).Brief.Assumptions

	// Without the reason, with it, and with another one: the session keeps what it had.
	second := autonomousAnswer()
	second.Reasons = nil
	second.Brief.Assumptions = []string{"The reminder comes on Monday", want[1]}
	for _, mode := range []string{"autonomous", "assisted", "guided"} {
		sess.Mode = mode
		a := second
		if mode != "autonomous" {
			a.OpenPoints = nil
		}
		if got := play(t, newFake(t, a), sess, "go on"); !slices.Equal(got.Brief.Assumptions, want) {
			t.Errorf("%s: assumptions %q, want %q", mode, got.Brief.Assumptions, want)
		}
	}
}

// refused plays bad and then good, and wants that bad comes back with the reason.
func refused(t *testing.T, sess session.Session, bad, good answer, text, reason string) *Result {
	t.Helper()
	p := newFake(t, bad, good)
	got := play(t, p, &sess, text)
	if len(p.requests) != 2 {
		t.Fatalf("%d requests, want 2", len(p.requests))
	}
	if !strings.Contains(p.requests[1].Prompt, reason) {
		_, after, _ := strings.Cut(p.requests[1].Prompt, "The reason: ")
		t.Errorf("the reason lacks %q: %s", reason, after)
	}
	return got
}

func TestModeRulesRefused(t *testing.T) {
	assume := func(text, topic string) func(*answer) {
		return func(a *answer) {
			a.Brief.Assumptions = append(a.Brief.Assumptions, text)
			a.Reasons = append(a.Reasons, reason{text, "It is usual", topic})
		}
	}
	good := map[string]func() answer{"": guidedAnswer, "guided": guidedAnswer, "assisted": assistedAnswer, "autonomous": autonomousAnswer}
	for _, tc := range []struct {
		name, mode string
		spoil      func(*answer)
		reason     string
	}{
		{"5 questions", "", func(a *answer) { a.Questions = questionsOf(5) }, "at most 4"},
		{"5 questions", "guided", func(a *answer) { a.Questions = questionsOf(5) }, "at most 4"},
		{"3 questions", "assisted", func(a *answer) { a.Questions = questionsOf(3) }, "at most 2"},
		{"a question", "autonomous", func(a *answer) { a.Questions = questionsOf(1) }, "asks nothing"},
		{"ask", "autonomous", func(a *answer) { a.Verdict = VerdictAsk }, "the verdict ask is not allowed"},
		{"smaller", "autonomous", func(a *answer) { a.Verdict, a.Reason = VerdictSmaller, "Less" }, "the verdict smaller is not allowed"},
		{"drop without problem", "autonomous", func(a *answer) {
			a.Verdict, a.Reason, a.Exists, a.Brief.Problem = VerdictDrop, "No", "Nothing", ""
		}, "brief.problem is empty"},
		{"ready without scope", "autonomous", func(a *answer) { a.Brief.InScope = nil }, "brief.in_scope is empty"},

		{"no reason", "assisted", func(a *answer) { a.Reasons = nil }, "has no reason"},
		{"no reason", "autonomous", func(a *answer) { a.Reasons = a.Reasons[:1] }, "has no reason"},
		{"blank reason", "autonomous", func(a *answer) { a.Reasons[0].Why = " " }, "has no reason"},
		{"unknown topic", "autonomous", func(a *answer) { a.Reasons[0].Topic = "Money!" }, "is not one of none, money"},

		{"money by topic", "assisted", assume("The team buys the chat", "money"), "ask a question"},
		{"money by topic", "autonomous", assume("The team buys the chat", "money"), "move it to open_points"},
		{"law by topic", "autonomous", assume("Nobody has to agree", "law"), "move it to open_points"},
		{"personal data by topic", "autonomous", assume("Names are stored", "personal data"), "move it to open_points"},
		{"access by topic", "autonomous", assume("Only the team opens the list", "access"), "move it to open_points"},
		{"money by its words", "assisted", assume("The Budget is small", "none"), "ask a question"},
		{"money by its sign", "autonomous", assume("It stays below 5€", "none"), "move it to open_points"},
		{"law by its words", "autonomous", assume("The GDPR does not matter", "none"), "move it to open_points"},
		{"personal data by its words", "autonomous", assume("No personal data is kept", "none"), "move it to open_points"},
		{"access by its words", "autonomous", assume("Everyone can see the list", "none"), "move it to open_points"},

		{"open point", "guided", func(a *answer) { a.OpenPoints = []string{payPoint} }, "ask a question"},
		{"open point", "assisted", func(a *answer) { a.OpenPoints = []string{payPoint} }, "ask a question"},
		{"settled without an open point", "guided", func(a *answer) { a.Settled = []settled{{payPoint, plantIdea}} }, "is not an open point"},
	} {
		t.Run(tc.mode+" "+tc.name, func(t *testing.T) {
			bad := good[tc.mode]()
			tc.spoil(&bad)
			refused(t, *inMode(tc.mode), bad, good[tc.mode](), plantIdea, tc.reason)
			if got, err := Round(t.Context(), newFake(t, bad, bad), inMode(tc.mode), plantIdea); err == nil || got != nil {
				t.Errorf("two bad answers: got %+v, error %v", got, err)
			}
		})
	}

	t.Run("words inside of others are free", func(t *testing.T) {
		a := autonomousAnswer()
		assume("The payload has a lawn icon", "none")(&a)
		play(t, newFake(t, a), inMode("autonomous"), plantIdea)
	})
	t.Run("guided needs no reason", func(t *testing.T) {
		a := guidedAnswer()
		a.Brief.Assumptions = []string{"The budget is small"}
		if got := play(t, newFake(t, a), inMode("guided"), plantIdea); !slices.Equal(got.Brief.Assumptions, a.Brief.Assumptions) {
			t.Errorf("assumptions %q", got.Brief.Assumptions)
		}
	})
}

func TestOpenPointsNotHidden(t *testing.T) {
	for _, tc := range []struct {
		name   string
		spoil  func(*answer)
		reason string
	}{
		{"among the decisions", func(a *answer) {
			a.Brief.Decisions = []decision{decided("who pays for the chat", "", "our office")}
		}, "is also a decision"},
		{"inside of a decision", func(a *answer) {
			a.Brief.Decisions = []decision{decided("Who pays for the chat? The team", "", "our office")}
		}, "is also a decision"},
		{"among the assumptions", func(a *answer) {
			a.OpenPoints = append(a.OpenPoints, "The team uses its chat")
		}, "is also an assumption"},
		{"among the risks", func(a *answer) {
			a.Brief.Risks = []string{"open point: Which law counts?"}
		}, "write it into open_points"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := autonomousAnswer()
			tc.spoil(&bad)
			refused(t, *inMode("autonomous"), bad, autonomousAnswer(), plantIdea, tc.reason)
		})
	}

	t.Run("an old assumption about money", func(t *testing.T) {
		sess := inMode("autonomous")
		sess.Brief.Assumptions = []string{"The budget is small"} // from guided
		bad := autonomousAnswer()
		bad.Brief.Assumptions = append(bad.Brief.Assumptions, "The budget is small")
		refused(t, *sess, bad, autonomousAnswer(), plantIdea, "move it to open_points")
	})
	t.Run("a contradiction names an open point", func(t *testing.T) {
		const text = "Anna: only the team reads it. Ben: the whole house reads it."
		const point = "Does only the team read it, or the whole house?"
		good := autonomousAnswer()
		good.Contradictions = []contradiction{{"only the team reads it", "the whole house reads it", point}}
		good.OpenPoints = append(good.OpenPoints, point)
		bad := good
		bad.OpenPoints = bad.OpenPoints[:2]
		got := refused(t, *inMode("autonomous"), bad, good, text, "which is not in open_points")
		if !slices.Contains(got.Brief.OpenPoints(), point) {
			t.Errorf("open points %q", got.Brief.OpenPoints())
		}
	})
	t.Run("only Go writes the mark", func(t *testing.T) {
		a := guidedAnswer()
		a.Brief.Risks = []string{"Open point: Too late", "Advised against: open point: Open point: Too dear"}
		got := play(t, newFake(t, a), inMode("guided"), plantIdea)
		if !slices.Equal(got.Brief.Risks, []string{"Too late", "Too dear"}) {
			t.Errorf("risks %q", got.Brief.Risks)
		}
	})
	t.Run("one line each, and once", func(t *testing.T) {
		a := autonomousAnswer()
		a.OpenPoints = []string{" Open point: Who pays\nfor the chat? ", payPoint, " "}
		a.Brief.Risks = []string{payPoint, "Nobody reads it"}
		got := play(t, newFake(t, a), inMode("autonomous"), plantIdea)
		if !slices.Equal(got.Brief.Risks, []string{"Open point: " + payPoint, "Nobody reads it"}) {
			t.Errorf("risks %q", got.Brief.Risks)
		}
	})
}

func TestOpenPointsStayUntilSettled(t *testing.T) {
	sess := inMode("autonomous")
	play(t, newFake(t, autonomousAnswer()), sess, plantIdea)

	// The model forgets them, in every mode.
	for mode, a := range map[string]answer{"guided": guidedAnswer(), "assisted": assistedAnswer(), "autonomous": autonomousAnswer()} {
		sess.Mode, a.OpenPoints = mode, nil
		if got := play(t, newFake(t, a), sess, "Use a green icon"); !slices.Equal(got.Brief.OpenPoints(), []string{payPoint, seePoint}) {
			t.Fatalf("%s: open points %q", mode, got.Brief.OpenPoints())
		}
	}

	sess.Mode = "autonomous"
	const text = "The office pays for the chat."
	good := autonomousAnswer()
	good.OpenPoints = []string{seePoint}
	good.Settled = []settled{{payPoint, "The office pays"}}
	good.Brief.Decisions = []decision{decided("The office pays for the chat", "", "The office pays")}
	good.Brief.Risks = []string{"Open point: " + payPoint, "Open point: " + seePoint} // the model repeats what it got
	for _, tc := range []struct {
		name   string
		spoil  func(*answer)
		reason string
	}{
		{"invented quote", func(a *answer) { a.Settled = []settled{{payPoint, "Anna pays"}} }, "no word-for-word quote of new_message"},
		{"old quote", func(a *answer) { a.Settled = []settled{{payPoint, "Use a green icon"}} }, "no word-for-word quote of new_message"},
		{"no quote", func(a *answer) { a.Settled = []settled{{payPoint, ""}} }, "no word-for-word quote of new_message"},
		{"part of a word", func(a *answer) { a.Settled = []settled{{payPoint, "off"}} }, "no word-for-word quote of new_message"},
		{"another point", func(a *answer) { a.Settled = append(a.Settled, settled{"Who waters?", "The office"}) }, "is not an open point"},
		{"settled and open", func(a *answer) { a.OpenPoints = []string{payPoint} }, "in settled and in open_points"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := good
			tc.spoil(&bad)
			refused(t, *sess, bad, good, text, tc.reason)
		})
	}

	got := play(t, newFake(t, good), sess, text)
	if !slices.Equal(got.Brief.Risks, []string{"Open point: " + seePoint}) || len(got.Brief.Decisions) != 1 {
		t.Errorf("after the answer: %+v", got.Brief)
	}
}

// The schema is written by hand, so it could drift from the types and from the topics.
func TestSchemaFitsModes(t *testing.T) {
	var schema struct {
		Properties map[string]struct {
			Items struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					Enum []string `json:"enum"`
				} `json:"properties"`
			} `json:"items"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(answerSchema, &schema); err != nil {
		t.Fatal(err)
	}
	for name, value := range map[string]any{"reasons": reason{}, "settled": settled{}} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		want := slices.Sorted(maps.Keys(fields))
		items := schema.Properties[name].Items
		if got := slices.Sorted(maps.Keys(items.Properties)); !slices.Equal(got, want) {
			t.Errorf("%s: properties %q, want %q", name, got, want)
		}
		if got := slices.Sorted(slices.Values(items.Required)); !slices.Equal(got, want) {
			t.Errorf("%s: required %q, want %q", name, got, want)
		}
	}
	want := append([]string{topicNone}, personTopics...)
	if got := schema.Properties["reasons"].Items.Properties["topic"].Enum; !slices.Equal(got, want) {
		t.Errorf("topics %q, want %q", got, want)
	}
}
