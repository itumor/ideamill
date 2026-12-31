package evidence

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const shopText = "package main\n\nfunc main() {\n\topenShop()\n}\n\nfunc openShop() {}\n"

// script is a model that gives these answers and remembers the questions.
type script struct {
	answers []string
	asked   []llm.Request
}

func (s *script) Complete(_ context.Context, r llm.Request) (json.RawMessage, error) {
	s.asked = append(s.asked, r)
	if len(s.answers) == 0 {
		return nil, errors.New("no answer left")
	}
	answer := s.answers[0]
	s.answers = s.answers[1:]
	return json.RawMessage(answer), nil
}

// shelf is a reader that has only shop.go.
type shelf struct {
	asked []string
	err   error
}

func (s *shelf) ReadCode(_ context.Context, _ string, paths []string, private bool) (github.CodeRead, error) {
	s.asked = append(s.asked, paths...)
	read := github.CodeRead{Commit: "c1", Private: private}
	for _, p := range paths {
		if p == "shop.go" {
			read.Files = append(read.Files, session.RepoFile{Path: p, Text: shopText})
		} else {
			read.LeftOut = append(read.LeftOut, session.CodeFile{Path: p, Reason: "It is not a text."})
		}
	}
	return read, s.err
}

func planned() *session.Session {
	return &session.Session{
		Repo:  "octo/shop",
		Brief: session.Brief{Problem: "Nobody finds the basket"},
		Plan:  &plan.Plan{Summary: "A basket"},
		Repos: map[string]session.RepoContent{"octo/shop": {
			Names: []string{"shop.go", "logo.png"}, Facts: []session.Fact{{What: "It sells plants", File: "README.md"}},
		}},
	}
}

const (
	nameShop = `{"files": [{"path": "shop.go", "reason": "It starts the shop"}]}`
	nothing  = `{"evidence": []}`
)

func proof(t *testing.T, file, quote string) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"evidence": []map[string]string{{"file": file, "quote": quote, "says": "The shop opens"}}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEvidenceRefusesWrongQuote(t *testing.T) {
	good := proof(t, "shop.go", "\topenShop()")
	for name, bad := range map[string]string{
		"other words":           proof(t, "shop.go", "closeShop()"),
		"other space":           proof(t, "shop.go", "func  main() {"),
		"empty":                 proof(t, "shop.go", " \n"),
		"a file nobody read":    proof(t, "logo.png", "func main() {"),
		"a file that is no one": proof(t, "", "func main() {"),
	} {
		t.Run(name, func(t *testing.T) {
			model := &script{answers: []string{nameShop, bad, bad}}
			got, err := Collect(t.Context(), model, &shelf{}, planned(), false)
			if err == nil || len(got.Evidence) != 0 {
				t.Fatalf("accepted %+v", got)
			}
			if strings.Contains(err.Error(), "closeShop") {
				t.Errorf("the error, which is logged, repeats the quote: %v", err)
			}

			model = &script{answers: []string{nameShop, bad, good}}
			got, err = Collect(t.Context(), model, &shelf{}, planned(), false)
			if err != nil || len(got.Evidence) != 1 || got.Evidence[0].Quote != "openShop()" {
				t.Fatalf("after a second try: %+v, %v", got, err)
			}
			if !strings.Contains(model.asked[2].Prompt, "Your last answer was refused") {
				t.Error("the model does not learn why")
			}
		})
	}
	long := &script{answers: []string{nameShop, proof(t, "shop.go", shopText+strings.Repeat("x", 500))}}
	if _, err := Collect(t.Context(), long, &shelf{}, planned(), false); err == nil {
		t.Error("a quote longer than the file was accepted")
	}
}

func TestEvidenceNumbersAndLines(t *testing.T) {
	model := &script{answers: []string{nameShop, `{"evidence": [
		{"id": "E7", "file": "shop.go", "line": 99, "quote": "func main() {\n\topenShop()", "says": "It starts"},
		{"file": "shop.go", "quote": "\n\nfunc openShop() {}", "says": "It opens"},
		{"file": "shop.go", "quote": "package main", "says": "It is a program"}]}`}}
	got, err := Collect(t.Context(), model, &shelf{}, planned(), false)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	var lines []int
	for _, e := range got.Evidence {
		ids, lines = append(ids, e.ID), append(lines, e.Line)
	}
	if !slices.Equal(ids, []string{"E1", "E2", "E3"}) || !slices.Equal(lines, []int{3, 7, 1}) {
		t.Errorf("numbers %q, lines %d", ids, lines)
	}
	stored, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if text, _ := json.Marshal(shopText); strings.Contains(string(stored), strings.Trim(string(text), `"`)) {
		t.Error("the text of the file is in the result")
	}
}

func TestEvidenceQuestions(t *testing.T) {
	model := &script{answers: []string{`{"files": [{"path": "shop.go", "reason": "It starts the shop"},
		{"path": "secret/plan.go", "reason": "A guess"}, {"path": "logo.png", "reason": "The logo"}]}`, nothing}}
	reader := &shelf{}
	got, err := Collect(t.Context(), model, reader, planned(), false)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(reader.asked, []string{"shop.go", "logo.png"}) {
		t.Errorf("the reader was asked for %q", reader.asked)
	}
	if len(got.LeftOut) != 2 || got.LeftOut[0].Path != "secret/plan.go" || got.Files[0].Reason != "It starts the shop" {
		t.Errorf("got %+v", got)
	}
	for _, part := range []string{"Nobody finds the basket", "A basket", "It sells plants", "logo.png"} {
		if !strings.Contains(model.asked[0].Prompt, part) {
			t.Errorf("the first question lacks %q", part)
		}
	}
	if !strings.Contains(model.asked[1].Prompt, "openShop") || strings.Contains(model.asked[1].System, "openShop") {
		t.Error("the code must be in the data of the second question, and only there")
	}
}

func TestEvidenceNothingToRead(t *testing.T) {
	got, err := Collect(t.Context(), &script{answers: []string{`{"files": []}`}}, &shelf{}, planned(), false)
	if err != nil || got.Commit == "" || got.Files == nil || got.LeftOut == nil || got.Evidence == nil {
		t.Errorf("got %+v, %v", got, err)
	}
	for name, change := range map[string]func(*session.Session){
		"no plan":  func(s *session.Session) { s.Plan = nil },
		"no names": func(s *session.Session) { s.Repos = nil },
	} {
		s := planned()
		change(s)
		model := &script{}
		if _, err := Collect(t.Context(), model, &shelf{}, s, false); !errors.Is(err, ErrNoNames) || len(model.asked) != 0 {
			t.Errorf("%s: %v after %d questions", name, err, len(model.asked))
		}
	}
	broken := errors.New("GitHub is down")
	if _, err := Collect(t.Context(), &script{answers: []string{nameShop}}, &shelf{err: broken}, planned(), false); !errors.Is(err, broken) {
		t.Errorf("the error of the reader is lost: %v", err)
	}
}
