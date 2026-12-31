// Package session holds what a person said and what was settled, and keeps it in files.
package session

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/plan"
)

// Stages of a session, in order.
const (
	StageInterview = "interview"
	StagePlanned   = "planned"
	StageApproved  = "approved"
	StagePublished = "published"
)

// Session is one idea, from the first sentence to the published tickets.
type Session struct {
	ID        string     `json:"id"`
	Title     string     `json:"title"`
	Stage     string     `json:"stage"`
	Mode      string     `json:"mode"`           // guided, assisted, autonomous
	Repo      string     `json:"repo,omitempty"` // owner/name of the target
	Archived  bool       `json:"archived,omitempty"`
	Created   time.Time  `json:"created"`
	Updated   time.Time  `json:"updated"`
	Messages  []Message  `json:"messages"`
	Questions []Question `json:"questions"` // the open ones of the newest round
	Brief     Brief      `json:"brief"`
	Plan      *plan.Plan `json:"plan,omitempty"`

	// HandEdited has the keys of the tickets that a person edited by hand since the plan was made.
	// An instruction changes such a ticket only if it names it.
	HandEdited KeySet `json:"hand_edited"`

	// Files of older versions have none of these, so each can be nil.
	Approvals map[string]time.Time   `json:"approvals"` // plan_sha256 -> when a person approved that plan
	Issues    map[string]Issue       `json:"issues"`    // key of an epic or a ticket -> its issue
	Repos     map[string]RepoContent `json:"repos"`     // owner/name -> what was read there; only the entry of Repo counts
}

// KeySet is a set of keys.
type KeySet map[string]bool

// MarshalJSON turns a missing set into an empty one, in the session too. So a session that was
// just written is equal to the one that is read back, as with Approvals and Issues. Sessions of
// older versions get their set with the next change.
func (k *KeySet) MarshalJSON() ([]byte, error) {
	if *k == nil {
		*k = KeySet{}
	}
	return json.Marshal(map[string]bool(*k))
}

// RepoContent is what Ideamill read of a repo. All of it is data that other people wrote.
type RepoContent struct {
	Read       time.Time   `json:"read"`      // when
	Languages  []string    `json:"languages"` // the most used first
	Files      []RepoFile  `json:"files"`     // the ones that were read, the most useful first
	Names      []string    `json:"names"`     // paths of files in the repo, the most useful first
	Issues     []RepoIssue `json:"issues"`    // open ones, the newest first
	OpenIssues int         `json:"open_issues"`
	MoreIssues bool        `json:"more_issues"` // there can be more open ones than OpenIssues says
	LeftOut    bool        `json:"left_out"`    // something was left out because of a limit
	Facts      []Fact      `json:"facts"`       // what the interview took from Files; every round returns all
}

// RepoFile is a file with its text.
type RepoFile struct {
	Path string `json:"path"`
	Text string `json:"text"`
	Cut  bool   `json:"cut"` // Text is only the beginning
}

// RepoIssue is an open issue of a repo.
type RepoIssue struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Text   string `json:"text"`
	Cut    bool   `json:"cut"` // Text is only the beginning
}

// Fact is something that a file of the repo says.
type Fact struct {
	What string `json:"what"`
	File string `json:"file"` // path of a file in RepoContent.Files
}

// Issue is where an epic or a ticket was published.
type Issue struct {
	Repo   string `json:"repo"`   // owner/name
	Number int    `json:"number"` // 0 while nobody knows whether the issue was created
	ID     int64  `json:"id"`     // links need it; it is not the number
	// Hash is the SHA-256 of the title and body that Ideamill wrote last. Another text on GitHub was edited by a person.
	Hash string `json:"sha256"`
	// Sending is the hash of a text that is being written. It is stored before the text is sent and
	// becomes Hash when GitHub answers. If the answer is lost, GitHub can hold either of the two.
	Sending string `json:"sending_sha256,omitempty"`
}

// Message is one thing that was said.
type Message struct {
	Role string    `json:"role"` // person or ideamill
	Text string    `json:"text"`
	At   time.Time `json:"at"`
}

// Question is one open question to the person.
type Question struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Text        string `json:"text"`
	Recommended string `json:"recommended"` // worded so that "yes" accepts it
}

// OpenPointMark starts an entry of Brief.Risks that is an open point: something that only a
// person can decide and that nobody has decided yet. Only the interview writes it. The page
// knows it too.
const OpenPointMark = "Open point: "

// Brief is what is settled so far. Every round returns the whole brief.
type Brief struct {
	Problem     string     `json:"problem"`
	Users       string     `json:"users"`
	Outcome     string     `json:"outcome"` // how somebody sees that it worked
	InScope     []string   `json:"in_scope"`
	OutOfScope  []string   `json:"out_of_scope"`
	Constraints []string   `json:"constraints"`
	Decisions   []Decision `json:"decisions"`
	Assumptions []string   `json:"assumptions"` // filled in by Ideamill, not said by the person
	Risks       []string   `json:"risks"`       // the open points too, see OpenPoints
	Terms       []Term     `json:"terms"`
}

// OpenPoints returns the open points among the risks, without the mark.
func (b Brief) OpenPoints() []string {
	points := []string{}
	for _, risk := range b.Risks {
		if point, ok := strings.CutPrefix(risk, OpenPointMark); ok {
			points = append(points, point)
		}
	}
	return points
}

// Decision is something that was decided, with the reason.
type Decision struct {
	What string `json:"what"`
	Why  string `json:"why"`
}

// Term is a word with the meaning it has in this session.
type Term struct {
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
}
