// Package evidence reads the code that a plan touches and collects statements about it, each with a quote as proof.
package evidence

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	maxNamed    = 100 // files in one answer; those above the limit of the reader are listed as left out
	maxEvidence = 30
	maxQuote    = 500 // characters, so that no session holds whole files
)

var (
	//go:embed files.md
	filesPrompt string
	//go:embed evidence.md
	evidencePrompt string
)

const (
	filesSchema = `{"type": "object", "additionalProperties": false, "required": ["files"], "properties": {
"files": {"type": "array", "description": "At most 12, the most important first", "items": {
"type": "object", "additionalProperties": false, "required": ["path", "reason"], "properties": {
"path": {"type": "string", "description": "One of names, copied exactly"},
"reason": {"type": "string"}}}}}}`
	evidenceSchema = `{"type": "object", "additionalProperties": false, "required": ["evidence"], "properties": {
"evidence": {"type": "array", "items": {
"type": "object", "additionalProperties": false, "required": ["file", "quote", "says"], "properties": {
"file": {"type": "string", "description": "Path of one of files"},
"quote": {"type": "string", "description": "Copied from the text of the file, word for word"},
"says": {"type": "string"}}}}}}`
)

// ErrNoNames means that the session has no plan, or no names of files from which the model could choose.
var ErrNoNames = errors.New("the session has no plan or no names of files")

// Reader reads code. *github.Reader is one.
type Reader interface {
	ReadCode(ctx context.Context, repo string, paths []string, private bool) (github.CodeRead, error)
}

// known is what both steps get of a session.
type known struct {
	Brief session.Brief  `json:"brief"`
	Plan  plan.Plan      `json:"plan"`
	Facts []session.Fact `json:"facts"`
}

// file is a file with its text, as the model gets it.
type file struct {
	session.CodeFile
	Text string `json:"text"`
}

type namedFiles struct {
	Files []session.CodeFile `json:"files"`
}

type found struct {
	Evidence []session.Evidence `json:"evidence"`
}

// Collect lets the model choose files of the present repo of the session, reads them and lets the model say what they
// prove. allowed says that a person let the model have the code of this repo if it is private. The session does not change.
func Collect(ctx context.Context, provider llm.Provider, reader Reader, sess *session.Session, allowed bool) (session.Code, error) {
	content := sess.Repos[sess.Repo]
	if sess.Plan == nil || len(content.Names) == 0 {
		return session.Code{}, fmt.Errorf("read the code: %w", ErrNoNames)
	}
	k := known{sess.Brief, *sess.Plan, append([]session.Fact{}, content.Facts...)}

	named, err := ask(ctx, provider, filesPrompt, filesSchema, struct {
		known
		Names []string `json:"names"`
	}{k, content.Names}, checkNamed)
	if err != nil {
		return session.Code{}, fmt.Errorf("read the code: choose the files: %w", err)
	}
	reasons := map[string]string{}
	paths := []string{}
	unlisted := []session.CodeFile{}
	for _, f := range named.Files {
		if _, twice := reasons[f.Path]; twice {
			continue
		}
		reasons[f.Path] = f.Reason
		if slices.Contains(content.Names, f.Path) {
			paths = append(paths, f.Path)
		} else {
			unlisted = append(unlisted, session.CodeFile{Path: f.Path, Reason: "It is not in the list of files of the repo."})
		}
	}

	read, err := reader.ReadCode(ctx, sess.Repo, paths, allowed)
	if err != nil {
		return session.Code{}, fmt.Errorf("read the code: %w", err)
	}
	code := session.Code{
		Commit: read.Commit, Private: read.Private, Allowed: allowed,
		Files: []session.CodeFile{}, LeftOut: append(unlisted, read.LeftOut...), Evidence: []session.Evidence{},
	}
	for _, f := range read.Specs {
		code.Specs = append(code.Specs, openspec.Parse(path.Base(path.Dir(f.Path)), f.Text))
	}
	for _, f := range read.UnreadSpecs {
		code.Specs = append(code.Specs, session.Capability{
			Name: path.Base(path.Dir(f.Path)), Unread: f.Reason, Requirements: []session.ExistingRequirement{},
		})
	}
	if len(read.Files) == 0 {
		return code, nil // there is nothing to quote
	}
	files := []file{}
	texts := map[string]string{}
	for _, f := range read.Files {
		entry := session.CodeFile{Path: f.Path, Reason: reasons[f.Path]}
		code.Files = append(code.Files, entry)
		files = append(files, file{entry, f.Text})
		texts[f.Path] = f.Text
	}
	answer, err := ask(ctx, provider, evidencePrompt, evidenceSchema, struct {
		known
		Files []file `json:"files"`
	}{k, files}, func(f found) error { return checkFound(f, texts) })
	if err != nil {
		return session.Code{}, fmt.Errorf("read the code: collect evidence: %w", err)
	}
	for i, e := range answer.Evidence {
		e.ID = fmt.Sprintf("E%d", i+1)
		e.Line, e.Quote = locate(texts[e.File], e.Quote)
		code.Evidence = append(code.Evidence, e)
	}
	return code, nil
}

// ask sends our rules in System and everything that people, models and the repo said as JSON in Prompt.
func ask[T any](ctx context.Context, provider llm.Provider, rules, schema string, data any, check func(T) error) (T, error) {
	var prompt bytes.Buffer
	enc := json.NewEncoder(&prompt)
	enc.SetEscapeHTML(false) // code is full of these characters
	if err := enc.Encode(data); err != nil {
		var zero T
		return zero, fmt.Errorf("encode the data for the model: %w", err)
	}
	return llm.Ask(ctx, provider, llm.Request{System: rules, Prompt: prompt.String(), Schema: json.RawMessage(schema)}, check)
}

// checkNamed leaves names that are not in the list to Collect: they are left out, and the others are still read.
func checkNamed(n namedFiles) error {
	if n.Files == nil {
		return errors.New("files is missing: return an empty list if no file matters")
	}
	if len(n.Files) > maxNamed {
		return fmt.Errorf("there are %d files: name at most %d", len(n.Files), github.MaxCodeFiles)
	}
	for i, f := range n.Files {
		if blank(f.Path) || blank(f.Reason) {
			return fmt.Errorf("file %d needs a path and a reason", i+1)
		}
	}
	return nil
}

// checkFound returns every broken rule at once, because the model gets only one more try. The errors end in the log,
// so they repeat nothing of the code.
func checkFound(f found, texts map[string]string) error {
	if f.Evidence == nil {
		return errors.New("evidence is missing: return an empty list if the files prove nothing")
	}
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }
	if len(f.Evidence) > maxEvidence {
		refuse("there are %d statements: return at most %d", len(f.Evidence), maxEvidence)
	}
	for i, e := range f.Evidence {
		text, ok := texts[e.File]
		switch {
		case !ok:
			refuse("statement %d: its file is not one of the files that were read", i+1)
		case blank(e.Quote):
			refuse("statement %d: the quote is empty", i+1)
		case !strings.Contains(text, e.Quote):
			refuse("statement %d: the quote does not stand word for word in %q", i+1, e.File)
		case utf8.RuneCountInString(e.Quote) > maxQuote:
			refuse("statement %d: the quote has more than %d characters", i+1, maxQuote)
		}
		if blank(e.Says) {
			refuse("statement %d: says is empty", i+1)
		}
	}
	return errors.Join(broken...)
}

// locate returns the line of the first place where the quote stands, and the quote without space around it.
func locate(text, quote string) (line int, trimmed string) {
	start := strings.Index(text, quote)
	start += len(quote) - len(strings.TrimLeftFunc(quote, unicode.IsSpace))
	return strings.Count(text[:start], "\n") + 1, strings.TrimSpace(quote)
}

func blank(s string) bool { return strings.TrimSpace(s) == "" }
