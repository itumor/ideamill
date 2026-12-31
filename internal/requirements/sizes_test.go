package requirements

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/plan"
)

// replyWith is reply with this JSON in sizes.
func replyWith(t *testing.T, sizes string, list ...plan.Requirement) string {
	t.Helper()
	return strings.TrimSuffix(reply(t, list...), "}") + `, "sizes": ` + sizes + "}"
}

func TestSizesComeWithTheRequirements(t *testing.T) {
	sess := sessionWith(named)
	m := &model{answers: []string{replyWith(t, `[{"ticket": "remind", "size": "large"}, {"ticket": "other", "size": "small"}]`, requirement("Names", named))}}
	first := write(t, m, sess)
	if len(m.prompts) != 1 || len(first.Sizes) != 1 || first.Sizes["remind"] != plan.SizeLarge {
		t.Fatalf("asked %d times, sizes %v", len(m.prompts), first.Sizes)
	}
	// A run that asks for another criterion brings the size up to date, and the stored one is not touched.
	sess.Plan.Tickets[0].Acceptance = []string{named, placed}
	store(sess, plan.MoveSpec(*sess.Plan, first))
	stored := sess.Specs[plan.Hash(*sess.Plan)]
	m = &model{answers: []string{replyWith(t, `[{"ticket": "remind", "size": "small"}]`, requirement("Places", placed))}}
	if second := write(t, m, sess); len(m.prompts) != 1 || second.Sizes["remind"] != plan.SizeSmall || stored.Sizes["remind"] != plan.SizeLarge {
		t.Errorf("asked %d times, sizes %v, stored %v", len(m.prompts), second.Sizes, stored.Sizes)
	}
	for _, form := range []string{schema, changeSchema} {
		if !json.Valid([]byte(form)) || !strings.Contains(form, `"required": ["requirements", "sizes"]`) {
			t.Error("the schema does not ask for sizes")
		}
	}
}

func TestAnswerWithoutSizesIsAccepted(t *testing.T) {
	for _, sizes := range []string{"", "null", "[]", `"no"`, `{"remind": "large"}`, `[7, {"ticket": "remind", "size": "huge"}, {"ticket": 1}]`} {
		text := reply(t, requirement("Names", named))
		if sizes != "" {
			text = replyWith(t, sizes, requirement("Names", named))
		}
		m := &model{answers: []string{text}}
		spec := write(t, m, sessionWith(named))
		if _, s := scenarioOf(t, spec, named); len(m.prompts) != 1 || s.Plain || len(spec.Sizes) != 0 {
			t.Errorf("sizes %s: asked %d times, got %v", sizes, len(m.prompts), spec.Sizes)
		}
	}
}
