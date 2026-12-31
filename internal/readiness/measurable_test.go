package readiness

import "testing"

func TestMeasurable(t *testing.T) {
	for _, bad := range []string{
		"it is better than before",
		"It is fast",
		"The new page is much faster",
		"- 1. It is better than before",
		"It is \"better\" than before",
		"It works well, for example better",
		"It may be better then",
		"better",
		"",
	} {
		if NotMeasurable(bad) == "" {
			t.Errorf("%q is accepted", bad)
		}
	}
	for _, good := range []string{
		"No plant dies in a month",
		"The page is faster: it opens within 2 seconds",
		"Everything is better by Friday",
		"The team is happy with it in May",
		"A new colleague finds the list without help",
		"The list has a simple state such as watered or dry",
	} {
		if why := NotMeasurable(good); why != "" {
			t.Errorf("%q is refused: %s", good, why)
		}
	}
	// The points of a ticket stay as they are.
	if why := vague("The list is better than before"); why != "" {
		t.Errorf("a criterion of a ticket loses points: %s", why)
	}
}
