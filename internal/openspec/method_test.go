package openspec

import (
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// The example that the model gets must be a criterion that this package understands.
func TestMethodExampleBecomesRequirement(t *testing.T) {
	data, err := os.ReadFile("../plan/make/method.md")
	if err != nil {
		t.Fatal(err)
	}
	method := strings.Join(strings.Fields(string(data)), " ")
	found := regexp.MustCompile(`such as "(When ([^",]+), ([^",]+))"`).FindAllStringSubmatch(method, -1)
	if len(found) != 1 {
		t.Fatalf("method.md has %d examples of a criterion with \"When\", want 1", len(found))
	}
	example, when, then := found[0][1], found[0][2], found[0][3]

	spec := text(t, files(t, session.Brief{}, small(example)), "specs/care/spec.md")
	for _, want := range []string{statement + example, "- **WHEN** " + when, "- **THEN** " + then} {
		if !strings.Contains(spec, want+"\n") {
			t.Errorf("spec.md does not contain %q:\n%s", want, spec)
		}
	}
}
