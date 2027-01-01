package bench

import (
	"slices"
	"testing"
)

func TestEveryKindHasACase(t *testing.T) {
	cases := allCases(t)
	for _, kind := range Kinds() {
		if !slices.ContainsFunc(cases, func(c Case) bool { return c.Kind == kind }) {
			t.Errorf("there is no case of the kind %s", kind)
		}
	}
	for _, name := range []string{"open-ideas", "stop-alerts"} {
		if !slices.ContainsFunc(cases, func(c Case) bool { return c.Name == name && c.Kind == KindReal }) {
			t.Errorf("the real export %s is missing", name)
		}
	}
}

func TestEveryCaseSaysWhatIsExpected(t *testing.T) {
	for _, c := range allCases(t) {
		if len(c.Expect) == 0 || len(c.Forbid) == 0 || len(c.Messages) > 0 && len(c.MustAsk) == 0 {
			t.Errorf("%s has nothing in expect, forbid or must_ask", c.Name)
		}
	}
}

func TestUnknownKindIsRefused(t *testing.T) {
	if _, err := parseCase([]byte(`{"name":"a","kind":"bugfix","brief":{}}`)); err == nil {
		t.Error("a misspelled kind was accepted")
	}
}
