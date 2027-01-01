// Package bench measures how good the specifications are that Ideamill makes from a fixed set of ideas, and compares
// two such measurements. Every measure is computed in Go: no model judges the work of a model.
package bench

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"regexp"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/session"
)

//go:embed cases/*.json
var caseFiles embed.FS

// Kinds of ideas.
const (
	KindReal                = "real" // an exported session; all others are invented
	KindSmallFeature        = "small-feature"
	KindBugFix              = "bug-fix"
	KindArchitectureChange  = "architecture-change"
	KindIncompleteIdea      = "incomplete-idea"
	KindContradictingWishes = "contradicting-wishes"
	KindSeveralComponents   = "several-components"
	KindRepoFeature         = "repo-feature" // it depends on what the repo has
	KindSecurity            = "security"
	KindSeveralConditions   = "several-conditions" // criteria with several conditions and results
)

// Kinds returns every kind of idea. The benchmark has at least one case for each.
func Kinds() []string {
	return []string{
		KindReal, KindSmallFeature, KindBugFix, KindArchitectureChange, KindIncompleteIdea, KindContradictingWishes,
		KindSeveralComponents, KindRepoFeature, KindSecurity, KindSeveralConditions,
	}
}

// caseName is also a safe part of the folder name of an OpenSpec change.
var caseName = regexp.MustCompile(`^[a-z0-9-]+$`)

// Case is one idea with what its specification must and must not say. It starts either from a brief or from the
// messages of the person, which then go through the interview.
type Case struct {
	Name     string               `json:"name"`
	Kind     string               `json:"kind"`              // one of Kinds
	Repo     string               `json:"repo,omitempty"`    // owner/name of the target
	Content  *session.RepoContent `json:"content,omitempty"` // what was read of Repo
	Brief    *session.Brief       `json:"brief,omitempty"`
	Messages []string             `json:"messages,omitempty"` // what the person says, one for each round

	// Each group is a list of words or phrases. A group is found in a text that has all of them, see text.has.
	Expect  [][]string `json:"expect"`             // one requirement must have the group
	Forbid  [][]string `json:"forbid"`             // no requirement may have the group
	MustAsk [][]string `json:"must_ask,omitempty"` // one question of the interview must have the group

	Answers []json.RawMessage `json:"answers"` // of the model, in order; for runs without a model
}

// Cases returns the cases of the benchmark, ordered by the names of their files.
func Cases() ([]Case, error) {
	paths, err := fs.Glob(caseFiles, "cases/*.json")
	if err != nil {
		return nil, fmt.Errorf("list the cases: %w", err)
	}
	var cases []Case
	for _, path := range paths {
		data, err := caseFiles.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read the case %s: %w", path, err)
		}
		c, err := parseCase(data)
		if err != nil {
			return nil, fmt.Errorf("read the case %s: %w", path, err)
		}
		if path != "cases/"+c.Name+".json" {
			return nil, fmt.Errorf("read the case %s: its name is %q, but the file must have the same name", path, c.Name)
		}
		cases = append(cases, c)
	}
	return cases, nil
}

func parseCase(data []byte) (Case, error) {
	var c Case
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // a misspelled "forbid" would never find anything
	if err := dec.Decode(&c); err != nil {
		return Case{}, err
	}
	return c, c.check()
}

func (c Case) check() error {
	var broken []error
	refuse := func(format string, args ...any) { broken = append(broken, fmt.Errorf(format, args...)) }
	if !caseName.MatchString(c.Name) {
		refuse("the name %q must have small letters, digits and hyphens only", c.Name)
	}
	if !slices.Contains(Kinds(), c.Kind) {
		refuse("the kind %q does not exist, use one of %s", c.Kind, strings.Join(Kinds(), ", "))
	}
	if (c.Brief == nil) == (len(c.Messages) == 0) {
		refuse("a case needs either a brief or messages")
	}
	if c.Content != nil && c.Repo == "" {
		refuse("there is content of a repo, but repo is empty")
	}
	if len(c.MustAsk) > 0 && len(c.Messages) == 0 {
		refuse("must_ask needs messages: a case that starts from a brief has no interview")
	}
	for name, groups := range map[string][][]string{"expect": c.Expect, "forbid": c.Forbid, "must_ask": c.MustAsk} {
		for _, group := range groups {
			if len(group) == 0 {
				refuse("%s has an empty group", name)
			}
			for _, word := range group {
				if strings.TrimSpace(string(textOf(word))) == "" {
					refuse("%s has a group with an empty word", name)
				}
			}
		}
	}
	return errors.Join(broken...)
}
