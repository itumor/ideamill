// Package session holds what a person said and what was settled, and keeps it in files.
package session

import (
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

	// Files of older versions have neither of these, so both can be nil.
	Approvals map[string]time.Time `json:"approvals"` // plan_sha256 -> when a person approved that plan
	Issues    map[string]Issue     `json:"issues"`    // key of an epic or a ticket -> its issue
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
	Risks       []string   `json:"risks"`
	Terms       []Term     `json:"terms"`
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
