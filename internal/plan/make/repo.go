package make

import (
	_ "embed"
	"encoding/json"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/session"
)

// Sizes are bytes as JSON without the spaces between the fields, as the reader of a repo counts them.
const (
	maxRepo   = 60_000 // for the whole object
	maxIssues = 10_000 // and at most half of what facts and rules leave, so that names get a part
)

var (
	//go:embed repo.md
	repoPrompt string
	//go:embed said.md
	saidPrompt string
	//go:embed lessons.md
	lessonsPrompt string
)

// known is what every step gets of a session, beside its own data.
type known struct {
	Brief any       `json:"brief"` // a session.Brief, or a saidBrief if words of the person are known
	Repo  *repoData `json:"repo,omitempty"`

	Lessons []string `json:"lessons,omitempty"` // rules that a person accepted; their texts come from a model

	rules string // explains the parts that not every session has; only text of ours
}

// saidBrief is a brief whose decisions have the words of the person.
type saidBrief struct {
	session.Brief
	Decisions []saidDecision `json:"decisions"`
}

type saidDecision struct {
	session.Decision
	Said string `json:"said,omitempty"`
	Who  string `json:"who,omitempty"`
}

// repoData is the repo as the model gets it. All of it is data that other people wrote.
type repoData struct {
	Name      string         `json:"name"`
	Languages []string       `json:"languages"`
	LeftOut   []string       `json:"left_out"` // the names of the parts that are not complete
	Facts     []session.Fact `json:"facts"`
	Rules     *repoRules     `json:"rules,omitempty"`
	Issues    []repoIssue    `json:"issues"`
	Names     []string       `json:"names"`
}

type repoRules struct {
	File string `json:"file"`
	Text string `json:"text"`
}

type repoIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
}

// Parts that repoData.LeftOut can name; repo.md explains them.
const (
	partLanguages = "languages"
	partFacts     = "facts"
	partRules     = "rules"
	partIssues    = "issues"
	partNames     = "names"
	partReading   = "reading" // something was left out when the repo was read, and nobody knows what
)

// knownOf collects what the steps get. brief is that of the session, perhaps tidied up.
func knownOf(sess *session.Session, brief session.Brief) known {
	k := known{Brief: brief, Repo: repoOf(sess)}
	if k.Repo != nil {
		k.rules += repoPrompt
	}
	said := saidBrief{Brief: brief}
	found := false
	for _, d := range brief.Decisions {
		q := sess.Quotes[d.What]
		found = found || q != session.Quote{}
		said.Decisions = append(said.Decisions, saidDecision{d, q.Said, q.Who})
	}
	if found {
		k.Brief = said
		k.rules += saidPrompt
	}
	return k
}

// with adds the lessons as data. They come with one fixed text of ours, which is the same for all lessons.
func (k known) with(lessons []string) known {
	if len(lessons) > 0 {
		k.Lessons = lessons
		k.rules += lessonsPrompt
	}
	return k
}

// repoOf returns what was read of the present repo of the session, at most maxRepo bytes, or nil if nothing was read.
// Facts come first, then the rules, and the names get what is left.
func repoOf(sess *session.Session) *repoData {
	content, ok := sess.Repos[sess.Repo]
	if sess.Repo == "" || !ok {
		return nil
	}
	d := &repoData{
		Name: sess.Repo, Languages: []string{}, Facts: []session.Fact{}, Issues: []repoIssue{}, Names: []string{},
		LeftOut: []string{partLanguages, partFacts, partRules, partIssues, partNames, partReading}, // room for all of them
	}
	left := maxRepo - jsonSize(d)
	d.LeftOut = []string{}
	leaveOut := func(part string) {
		if !slices.Contains(d.LeftOut, part) {
			d.LeftOut = append(d.LeftOut, part)
		}
	}
	if content.LeftOut {
		leaveOut(partReading)
	}

	var complete bool
	if d.Facts, complete = fitting(content.Facts, &left); !complete {
		leaveOut(partFacts)
	}
	if file, ok := rulesOf(content.Files); ok {
		rules := repoRules{File: file.Path, Text: file.Text}
		room := left - len(`"rules":,`)
		var cut bool
		// Only very many facts leave too little room: the reader keeps these files below 50,000 bytes.
		if rules.Text, cut = cutText(rules.Text, room-jsonSize(repoRules{File: file.Path})+len(`""`)); cut || file.Cut {
			leaveOut(partRules)
		}
		if size := jsonSize(rules); size <= room {
			d.Rules = &rules
			left = room - size
		}
	}
	if d.Languages, complete = fitting(content.Languages, &left); !complete {
		leaveOut(partLanguages)
	}

	issues := []repoIssue{}
	for _, issue := range content.Issues {
		issues = append(issues, repoIssue{issue.Number, issue.Title})
	}
	share := min(maxIssues, left/2)
	left -= share
	if d.Issues, complete = fitting(issues, &share); !complete || content.MoreIssues || content.OpenIssues > len(issues) {
		leaveOut(partIssues)
	}
	left += share // what the issues did not need
	if d.Names, complete = fitting(content.Names, &left); !complete {
		leaveOut(partNames)
	}
	return d
}

// rulesOf returns AGENTS.md or else CLAUDE.md.
func rulesOf(files []session.RepoFile) (session.RepoFile, bool) {
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		for _, f := range files {
			if strings.EqualFold(f.Path, name) {
				return f, true
			}
		}
	}
	return session.RepoFile{}, false
}

// fitting returns the first entries that fit into left bytes and takes their size away from it. It reports whether
// these are all.
func fitting[T any](list []T, left *int) (kept []T, complete bool) {
	kept = []T{}
	for _, v := range list {
		size := jsonSize(v) + 1 // the comma
		if size > *left {
			return kept, false
		}
		*left -= size
		kept = append(kept, v)
	}
	return kept, true
}

// cutText keeps as much of the beginning as fits into most bytes of JSON, with the quotation marks.
func cutText(text string, most int) (kept string, cut bool) {
	kept = text
	for size := jsonSize(kept); size > most && kept != ""; size = jsonSize(kept) {
		kept = strings.ToValidUTF8(kept[:len(kept)*max(most, 0)/size], "") // the end can be half a character
	}
	return kept, len(kept) < len(text)
}

func jsonSize(v any) int {
	data, _ := json.Marshal(v) // cannot fail for texts, numbers and structs of them
	return len(data)
}
