package settle

import (
	"testing"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

func TestCollectAllHasWhatTheInterviewAsked(t *testing.T) {
	sess := sample()
	sess.Questions = []session.Question{{ID: "q1", Text: "Who pays?", Recommended: "The office pays."}, {ID: "q2", Text: " "}}
	sess.Brief.Risks = []string{"It can rain", session.OpenPointMark + "Is it legal?", session.OpenPointMark + question}
	if got := Collect(sess); len(got) != 1 {
		t.Errorf("Collect returns %+v", got)
	}
	got := CollectAll(sess)
	if len(got) != 3 {
		t.Fatalf("CollectAll returns %+v", got)
	}
	if got[0].Text != question || got[1].Recommended() != "The office pays." || !got[1].Person || got[2].Text != "Is it legal?" || !got[2].Person {
		t.Errorf("CollectAll returns %+v", got)
	}
}

func TestRecommendedWithNumberIsNone(t *testing.T) {
	if got := (Open{recommended: "Take R2 out."}).Recommended(); got != "" {
		t.Errorf("%q can stand in no ticket", got)
	}
}

func TestPlain(t *testing.T) {
	sess := sample()
	sess.Messages = []session.Message{{Role: "person", Text: "Our machine is an R9"}}
	sess.Statements = map[string]session.Statement{"S24": {ID: "S24", Text: "Everybody reads"}}
	sess.Specs = map[string]plan.Spec{plan.Hash(*sess.Plan): {Last: 7, Requirements: []plan.Requirement{{ID: "R2", Name: "Show the plants"}}}}
	sess.Feedback = map[string]session.Feedback{"F2": {}}
	for text, want := range map[string]string{
		"Pressing F1 opens the help":                     "Pressing F1 opens the help",
		"Pressing F2 renames the file":                   "Pressing F2 renames the file",
		"Does the feedback F2 count?":                    "Does the feedback count?",
		"Do cars take E10 fuel?":                         "Do cars take E10 fuel?",
		"Is the R134 gas allowed (R134)?":                "Is the R134 gas allowed (R134)?",
		"Can a support ticket list files?":               "Can a support ticket list files?",
		"Is the  assumption S24 right?":                  "Is the assumption right?",
		"The list has pages (S24, R2).":                  "The list has pages.",
		"Does R2 hold for guests?":                       "Does “Show the plants” hold for guests?",
		"Does S24 hold, and R2?":                         "Does “Everybody reads” hold, and “Show the plants”?",
		"Is R7 needed?":                                  "Is a requirement needed?",
		"The machine R9 works":                           "The machine R9 works",
		"The files are in an S3 bucket":                  "The files are in an S3 bucket",
		`Does the ticket "list" wait for ticket 'mail'?`: "Does the ticket “Show list” wait for ticket “Show mail”?",
		"Does `mail` come first?":                        "Does “Show mail” come first?",
		"Who reads the mail?":                            "Who reads the mail?",
		"Is a ticket needed for the event?":              "Is a ticket needed for the event?",
	} {
		if got := Plain(sess, text); got != want {
			t.Errorf("Plain(%q) = %q, want %q", text, got, want)
		}
	}
}

// An answer goes word for word into the tickets, so only what can be nothing but a key is replaced.
func TestPlainAnswer(t *testing.T) {
	sess := sample()
	sess.Plan.Tickets[0].Key = "show-list"
	sess.Statements = map[string]session.Statement{"S3": {ID: "S3", Text: "Everybody reads"}}
	title := "“" + sess.Plan.Tickets[0].Title + "”"
	for text, want := range map[string]string{
		"The phone is an S3.":                  "The phone is an S3.",
		"A support ticket mail has a number.":  "A support ticket mail has a number.",
		"The command is `mail`.":               "The command is `mail`.",
		"The ticket show-list has the button.": "The ticket " + title + " has the button.",
	} {
		if got := PlainAnswer(sess, text); got != want {
			t.Errorf("PlainAnswer(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestForPersonKnowsAccess(t *testing.T) {
	for text, want := range map[string]bool{
		"Who may open the page?": true, "Are guests allowed to edit a plant?": true, "What does it cost?": true, "Wer darf die Liste ändern?": true,
		"How is the list sorted?": false, question: false,
	} {
		if got := ForPerson(text); got != want {
			t.Errorf("ForPerson(%q) = %v", text, got)
		}
	}
}
