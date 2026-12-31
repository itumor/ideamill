package evidence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

// library is a reader with these texts. It remembers the files of each reading.
type library struct {
	texts map[string]string
	limit int // files in one reading, 0 for all
	errs  []error
	asked [][]string
}

func (l *library) ReadCode(_ context.Context, _ string, paths []string, _ bool) (github.CodeRead, error) {
	l.asked = append(l.asked, slices.Clone(paths))
	if len(l.errs) >= len(l.asked) && l.errs[len(l.asked)-1] != nil {
		return github.CodeRead{}, l.errs[len(l.asked)-1]
	}
	read := github.CodeRead{Commit: "c1"}
	for _, p := range paths {
		if text, ok := l.texts[p]; ok && (l.limit == 0 || len(read.Files) < l.limit) {
			read.Files = append(read.Files, session.RepoFile{Path: p, Text: text})
		} else {
			read.LeftOut = append(read.LeftOut, session.CodeFile{Path: p, Reason: "Left out."})
		}
	}
	return read, nil
}

// assuming returns a session with these assumptions, S1 and so on, for which shop.go was read.
func assuming(texts ...string) *session.Session {
	s := planned()
	s.Brief = session.Brief{Assumptions: texts}
	s.NumberStatements(session.NoMessage, nil)
	s.Code = map[string]session.Code{"octo/shop": {Commit: "c1", Files: []session.CodeFile{{Path: "shop.go"}}}}
	return s
}

func shop() *library { return &library{texts: map[string]string{"shop.go": shopText}} }

func says(id, state string, evidence ...session.Evidence) verdict {
	return verdict{ID: id, Technical: true, State: state, Evidence: evidence}
}

func answered(t *testing.T, more []string, list ...verdict) string {
	t.Helper()
	data, err := json.Marshal(verdicts{append([]verdict{}, list...), more})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func quoting(file, quote string) session.Evidence {
	return session.Evidence{File: file, Quote: quote, Says: "The shop opens"}
}

func TestConfirmedWithoutEvidenceIsUnknown(t *testing.T) {
	for name, tt := range map[string]struct {
		evidence []session.Evidence
		holds    bool
	}{
		"no evidence":        {nil, false},
		"other words":        {[]session.Evidence{quoting("shop.go", "closeShop()")}, false},
		"other space":        {[]session.Evidence{quoting("shop.go", "func  main() {")}, false},
		"empty quote":        {[]session.Evidence{quoting("shop.go", " \n")}, false},
		"a file nobody read": {[]session.Evidence{quoting("logo.png", "func main() {")}, false},
		"says nothing":       {[]session.Evidence{{File: "shop.go", Quote: "func main() {"}}, false},
		"word for word":      {[]session.Evidence{quoting("shop.go", "closeShop()"), quoting("shop.go", "\topenShop()")}, true},
	} {
		for _, state := range []string{session.CheckConfirmed, session.CheckRefuted} {
			t.Run(name+" "+state, func(t *testing.T) {
				model := &script{answers: []string{answered(t, nil, says("S1", state, tt.evidence...))}}
				got, err := CheckAssumptions(t.Context(), model, shop(), assuming("The shop opens"), false)
				if err != nil {
					t.Fatal(err)
				}
				check, ok := got["S1"]
				if !ok || len(model.asked) != 1 {
					t.Fatalf("got %+v after %d questions", got, len(model.asked))
				}
				if !tt.holds {
					if check.State != session.CheckUnknown || check.Evidence == nil || len(check.Evidence) != 0 {
						t.Errorf("got %+v", check)
					}
					return
				}
				if check.State != state || len(check.Evidence) != 1 {
					t.Fatalf("got %+v", check)
				}
				if p := check.Evidence[0]; p.Repo != "octo/shop" || p.File != "shop.go" || p.Line != 4 || p.Quote != "openShop()" || p.Hash != hashOf(shopText) {
					t.Errorf("the proof is %+v", p)
				}
			})
		}
	}
}

func TestAssumptionsAskForSixMoreFilesOnce(t *testing.T) {
	sess, reader := assuming("The shop has parts"), shop()
	names, wanted := []string{"shop.go"}, []string{"shop.go", "../secret"} // one that was read, and one that is no name
	for i := range 8 {
		name := fmt.Sprintf("part%d.go", i)
		names, wanted = append(names, name), append(wanted, name, name)
		reader.texts[name] = "package shop // " + name
	}
	sess.Repos["octo/shop"] = session.RepoContent{Names: names}
	model := &script{answers: []string{
		answered(t, wanted, says("S1", session.CheckUnknown)),
		answered(t, wanted, says("S1", session.CheckConfirmed, quoting("part5.go", "// part5.go"))),
	}}
	got, err := CheckAssumptions(t.Context(), model, reader, sess, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(reader.asked) != 2 || !slices.Equal(reader.asked[0], []string{"shop.go"}) || !slices.Equal(reader.asked[1], names[1:7]) {
		t.Errorf("read %q", reader.asked)
	}
	if len(model.asked) != 2 || !strings.Contains(model.asked[1].Prompt, "openShop") || !strings.Contains(model.asked[1].Prompt, "package shop // part5.go") {
		t.Errorf("asked %d times, or the second question lacks a file", len(model.asked))
	}
	if strings.Contains(model.asked[0].System, "openShop") {
		t.Error("the code is in the rules")
	}
	if got["S1"].State != session.CheckConfirmed {
		t.Errorf("got %+v", got)
	}
}

func TestAssumptionsThatAreForgottenOrNotTechnical(t *testing.T) {
	market := says("S2", session.CheckConfirmed)
	market.Technical = false
	model := &script{answers: []string{answered(t, nil, market, says("S9", session.CheckConfirmed))}}
	got, err := CheckAssumptions(t.Context(), model, shop(), assuming("It is a program", "People like plants"), false)
	if err != nil || len(got) != 1 || got["S1"].State != session.CheckUnknown {
		t.Errorf("got %+v, %v", got, err)
	}

	silent := &script{}
	if got, err := CheckAssumptions(t.Context(), silent, shop(), assuming(), false); err != nil || got == nil || len(got) != 0 || len(silent.asked) != 0 {
		t.Errorf("without assumptions: %+v, %v after %d questions", got, err, len(silent.asked))
	}
}

func TestAssumptionsOfPrivateCode(t *testing.T) {
	confirmed := func() string {
		return answered(t, []string{"logo.png"}, says("S1", session.CheckConfirmed, quoting("shop.go", "func main() {")))
	}
	for name, errs := range map[string][]error{
		"at the first reading":  {github.ErrPrivateCode},
		"at the second reading": {nil, github.ErrPrivateCode},
	} {
		model, reader := &script{answers: []string{confirmed()}}, shop()
		reader.errs = errs
		got, err := CheckAssumptions(t.Context(), model, reader, assuming("It is a program"), false)
		if err != nil || len(got) != 1 || got["S1"].State != session.CheckUnknown || len(model.asked) != 1 {
			t.Errorf("%s: %+v, %v", name, got, err)
		}
		if errs[0] != nil && (strings.Contains(model.asked[0].Prompt, "openShop") || strings.Contains(model.asked[0].Prompt, "logo.png")) {
			t.Error("the model got something of the private repo")
		}
	}
	down := errors.New("GitHub is down")
	if _, err := CheckAssumptions(t.Context(), &script{}, &library{errs: []error{down}}, assuming("It is a program"), false); !errors.Is(err, down) {
		t.Errorf("the error of the reader is lost: %v", err)
	}
}

// The files of earlier proofs are read even if the files of the code fill the first reading.
func TestAssumptionsReadProofsBeyondOneReading(t *testing.T) {
	prepare := func() (*session.Session, *library) {
		sess, reader := assuming("The shop has parts"), shop()
		reader.limit = 1
		reader.texts["part1.go"], reader.texts["part2.go"] = "// part1.go", "// part2.go"
		sess.Repos["octo/shop"] = session.RepoContent{Names: []string{"shop.go", "part1.go", "part2.go"}}
		sess.Checks = map[string]session.Check{"S1": {State: session.CheckRefuted, Evidence: []session.Proof{
			{Repo: "octo/shop", File: "gone.go"}, {Repo: "octo/shop", File: "part1.go"}, {Repo: "octo/shop", File: "part2.go"},
		}}}
		return sess, reader
	}
	sess, reader := prepare()
	model := &script{answers: []string{answered(t, nil, says("S1", session.CheckRefuted, quoting("part2.go", "// part2.go")))}}
	got, err := CheckAssumptions(t.Context(), model, reader, sess, false)
	if err != nil || got["S1"].State != session.CheckRefuted || len(model.asked) != 1 {
		t.Errorf("got %+v, %v after %d questions, read %q", got, err, len(model.asked), reader.asked)
	}

	// The repo becomes private between two readings: the model gets nothing of the first one either.
	sess, reader = prepare()
	reader.errs = []error{nil, github.ErrPrivateCode}
	model = &script{answers: []string{answered(t, nil, says("S1", session.CheckRefuted, quoting("shop.go", "openShop()")))}}
	got, err = CheckAssumptions(t.Context(), model, reader, sess, false)
	if err != nil || got["S1"].State != session.CheckUnknown {
		t.Errorf("private: got %+v, %v", got, err)
	}
	if len(model.asked) != 1 || strings.Contains(model.asked[0].Prompt, "openShop") {
		t.Error("the model got code of the private repo")
	}
}

func TestProofHashes(t *testing.T) {
	sess := assuming("It is a program")
	reader := &library{texts: map[string]string{"a.go": "a", "b.go": "b", "c.go": "c"}, limit: 1}
	if got, err := ProofHashes(t.Context(), reader, sess, false); err != nil || len(got) != 0 || len(reader.asked) != 0 {
		t.Errorf("without checks: %v, %v, read %q", got, err, reader.asked)
	}
	proof := func(repo, file string) session.Proof { return session.Proof{Repo: repo, File: file} }
	sess.Checks = map[string]session.Check{"S1": {Evidence: []session.Proof{
		proof("octo/shop", "a.go"), proof("octo/shop", "b.go"), proof("octo/shop", "c.go"), proof("octo/shop", "gone.go"), proof("octo/other", "d.go"),
	}}}
	got, err := ProofHashes(t.Context(), reader, sess, false)
	if err != nil || len(got) != 3 || got["c.go"] != hashOf("c") {
		t.Errorf("got %v, %v", got, err)
	}
}
