package evidence

import (
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	maxMore   = 6 // files that the model can ask for, once
	maxProofs = 3 // for one assumption
)

//go:embed assumptions.md
var assumptionsPrompt string

const assumptionsSchema = `{"type": "object", "additionalProperties": false, "required": ["assumptions", "more"], "properties": {
"assumptions": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["id", "technical", "state", "evidence", "tickets"], "properties": {
"id": {"type": "string", "description": "The id of one of assumptions"},
"technical": {"type": "boolean"},
"state": {"type": "string", "enum": ["confirmed", "refuted", "unknown"]},
"evidence": {"type": "array", "description": "Empty if the state is unknown", "items": {
"type": "object", "additionalProperties": false, "required": ["file", "quote", "says"], "properties": {
"file": {"type": "string", "description": "Path of one of files"},
"quote": {"type": "string", "description": "Copied from the text of the file, word for word"},
"says": {"type": "string"}}}},
"tickets": {"type": "array", "description": "Keys of the tickets that rest on it", "items": {"type": "string"}}}}},
"more": {"type": "array", "description": "At most 6 of names, copied exactly", "items": {"type": "string"}}}}`

type assumption struct {
	ID   string `json:"id"`
	Text string `json:"text"`
}

type verdict struct {
	ID        string             `json:"id"`
	Technical bool               `json:"technical"`
	State     string             `json:"state"`
	Evidence  []session.Evidence `json:"evidence"`
	Tickets   []string           `json:"tickets"`
}

type verdicts struct {
	Assumptions []verdict `json:"assumptions"`
	More        []string  `json:"more"`
}

// CheckAssumptions lets the model compare the assumptions of the brief with the code that was read for the plan, and
// returns a check for each technical one, by the number of its statement. The files are read again, and the model can
// ask once for a few more. A state without a word-for-word quote is unknown. reader is nil if no code may be read; then,
// and if the repo is private without allowed, the model only says which assumptions are technical, and all of those are
// unknown. The session does not change.
func CheckAssumptions(ctx context.Context, provider llm.Provider, reader Reader, sess *session.Session, allowed bool) (map[string]session.Check, error) {
	live := sess.Assumptions()
	if len(live) == 0 {
		return map[string]session.Check{}, nil
	}
	if sess.Plan == nil {
		return nil, fmt.Errorf("check the assumptions: %w", ErrNoNames)
	}
	content := sess.Repos[sess.Repo]
	question := struct {
		known
		Assumptions []assumption `json:"assumptions"`
		Files       []file       `json:"files"`
		Names       []string     `json:"names"`
	}{
		known: known{sess.Brief, *sess.Plan, append([]session.Fact{}, content.Facts...)},
		Files: []file{}, Names: []string{},
	}
	for _, st := range live {
		question.Assumptions = append(question.Assumptions, assumption{st.ID, st.Text})
	}
	texts := map[string]string{}
	// read adds files to the question and reports whether code may be read.
	read := func(paths []string) (bool, error) {
		code, err := reader.ReadCode(ctx, sess.Repo, paths, allowed)
		if errors.Is(err, github.ErrPrivateCode) {
			clear(texts)
			question.Files = []file{} // also what an earlier reading gave
			return false, nil
		}
		if err != nil {
			return false, fmt.Errorf("check the assumptions: %w", err)
		}
		for _, f := range code.Files {
			texts[f.Path] = f.Text
			question.Files = append(question.Files, file{session.CodeFile{Path: f.Path}, f.Text})
		}
		return true, nil
	}

	wasRead := func(path string) bool { _, ok := texts[path]; return ok }
	if reader != nil && len(content.Names) > 0 {
		var paths []string
		for _, f := range sess.Code[sess.Repo].Files {
			paths = append(paths, f.Path)
		}
		may, err := read(paths)
		if err != nil {
			return nil, err
		}
		// Those that proved something the last time are read too, so that a second run finds it again. One reading has
		// limits, so they get readings of their own, until one brings nothing: the files that are left are not there.
		left := slices.DeleteFunc(proofFiles(sess), wasRead)
		for may && len(left) > 0 {
			before := len(texts)
			if may, err = read(left); err != nil {
				return nil, err
			}
			if len(texts) == before {
				break
			}
			left = slices.DeleteFunc(left, wasRead)
		}
		if may {
			question.Names = content.Names
		}
	}
	answer, err := ask(ctx, provider, assumptionsPrompt, assumptionsSchema, question, checkVerdicts)
	if err != nil {
		return nil, fmt.Errorf("check the assumptions: %w", err)
	}

	var more []string
	for _, path := range answer.More {
		if len(more) < maxMore && slices.Contains(question.Names, path) && !wasRead(path) && !slices.Contains(more, path) {
			more = append(more, path)
		}
	}
	if len(more) > 0 {
		before := len(question.Files)
		if _, err := read(more); err != nil {
			return nil, err
		}
		if len(question.Files) > before {
			question.Names = []string{} // nobody can ask again
			if answer, err = ask(ctx, provider, assumptionsPrompt, assumptionsSchema, question, checkVerdicts); err != nil {
				return nil, fmt.Errorf("check the assumptions with more files: %w", err)
			}
		}
	}
	return judge(sess, live, answer.Assumptions, texts), nil
}

// checkVerdicts wants only the form. A state without proof is no error: judge makes it unknown.
func checkVerdicts(v verdicts) error {
	if v.Assumptions == nil {
		return errors.New("assumptions is missing: return an entry for each assumption")
	}
	return nil
}

// judge returns the checks that hold against texts, the files that were read.
func judge(sess *session.Session, live []session.Statement, answers []verdict, texts map[string]string) map[string]session.Check {
	high := map[string]bool{}
	for _, t := range sess.Plan.Tickets {
		high[t.Key] = t.Risk == "high"
	}
	checks := map[string]session.Check{}
	for _, st := range live {
		check := session.Check{State: session.CheckUnknown, Evidence: []session.Proof{}}
		i := slices.IndexFunc(answers, func(v verdict) bool { return v.ID == st.ID })
		if i < 0 { // the model forgot it, so nobody knows
			checks[st.ID] = check
			continue
		}
		v := answers[i]
		if !v.Technical {
			continue
		}
		check.Critical = slices.ContainsFunc(v.Tickets, func(key string) bool { return high[key] })
		if v.State == session.CheckConfirmed || v.State == session.CheckRefuted {
			check.Evidence = proofs(sess.Repo, v.Evidence, texts)
			if len(check.Evidence) > 0 {
				check.State = v.State
			}
		}
		checks[st.ID] = check
	}
	return checks
}

// proofs returns the evidence whose quote stands word for word in a file that was read.
func proofs(repo string, evidence []session.Evidence, texts map[string]string) []session.Proof {
	good := []session.Proof{}
	for _, e := range evidence {
		text, ok := texts[e.File]
		if !ok || blank(e.Quote) || blank(e.Says) || utf8.RuneCountInString(e.Quote) > maxQuote || !strings.Contains(text, e.Quote) {
			continue
		}
		if len(good) == maxProofs {
			break
		}
		line, quote := locate(text, e.Quote)
		good = append(good, session.Proof{
			Repo: repo, File: e.File, Line: line, Quote: quote, Says: strings.TrimSpace(e.Says), Hash: hashOf(text),
		})
	}
	return good
}

// ProofHashes reads the files on which the checks of the session rest and returns the SHA-256 of their present texts by
// path. A file that is gone or cannot be read as code any more is missing. Without such files it reads nothing.
func ProofHashes(ctx context.Context, reader Reader, sess *session.Session, allowed bool) (map[string]string, error) {
	hashes := map[string]string{}
	left := proofFiles(sess)
	for len(left) > 0 {
		read, err := reader.ReadCode(ctx, sess.Repo, left, allowed)
		if err != nil {
			return nil, fmt.Errorf("read the files of the assumptions: %w", err)
		}
		for _, f := range read.Files {
			hashes[f.Path] = hashOf(f.Text)
		}
		if len(read.Files) == 0 {
			break // the others are not there
		}
		// One reading has limits, so what it left out gets another one.
		left = slices.DeleteFunc(left, func(path string) bool { _, ok := hashes[path]; return ok })
	}
	return hashes, nil
}

// proofFiles returns the files of the present repo on which the checks rest, each once and in order.
func proofFiles(sess *session.Session) []string {
	var paths []string
	for _, check := range sess.Checks {
		for _, p := range check.Evidence {
			if p.Repo == sess.Repo {
				paths = append(paths, p.File)
			}
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths)
}

func hashOf(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
