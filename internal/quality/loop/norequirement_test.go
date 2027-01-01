package loop

import (
	"strings"
	"testing"
)

func TestRulesForbidWrongSource(t *testing.T) {
	if !strings.Contains(strings.Join(strings.Fields(rules), " "), "Never name a statement as the source of a requirement that says something else") {
		t.Error("improve.md does not forbid a wrong source")
	}
}
