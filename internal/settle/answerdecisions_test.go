package settle

import (
	"slices"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

func byPerson(one Open, answer string) []Answer {
	return []Answer{{one, session.Settled{Question: one.Text, Answer: answer, By: session.ByPerson}}}
}

func decisions(sess *session.Session) []session.Statement {
	return slices.DeleteFunc(sess.LiveStatements(), func(st session.Statement) bool { return st.Kind != session.KindDecision })
}

func TestCorrectedAnswerKeepsNumber(t *testing.T) {
	sess := sample()
	sess.Brief.Decisions = []session.Decision{{What: "The list is for one team"}}
	sess.NumberStatements(session.NoMessage, nil)
	one := Collect(sess)[0]
	Close(sess, byPerson(one, reply))
	before := decisions(sess)
	if len(before) != 2 || before[1].Text != reply || !before[1].Confirmed {
		t.Fatalf("decisions %+v", before)
	}

	Close(sess, byPerson(one, better))
	after := decisions(sess)
	if len(after) != 2 || after[1].ID != before[1].ID || after[1].Text != better || after[0] != before[0] {
		t.Errorf("decisions %+v, before %+v", after, before)
	}
	if _, old := sess.Quotes[reply]; old || sess.Quotes[better].Said != better {
		t.Errorf("quotes %+v", sess.Quotes)
	}

	// The same when the person worded it anew in the interview meanwhile.
	const said = "The page refuses numbers above 99"
	sess.Brief.Decisions[1].What = said
	sess.NumberStatements(0, []session.Replacement{{Old: better, New: said}})
	Close(sess, byPerson(one, reply))
	if last := decisions(sess); len(last) != 2 || last[1].ID != before[1].ID || last[1].Text != reply {
		t.Errorf("decisions %+v", last)
	}
}

func TestCorrectedAnswerOfIdeamillBecomesDecision(t *testing.T) {
	sess, answers := corrected(t)
	if got := decisions(sess); len(got) != 0 {
		t.Errorf("an answer of Ideamill is a decision: %+v", got)
	}
	Close(sess, answers)
	if got := decisions(sess); len(got) != 1 || got[0].Text != better {
		t.Errorf("decisions %+v", got)
	}
}
