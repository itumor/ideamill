// Package plan holds the plan that is made from a brief: milestones, epics and tickets.
package plan

// Plan is the whole proposal that a person approves.
type Plan struct {
	Summary    string      `json:"summary"`
	Milestones []Milestone `json:"milestones"` // the long plan, in order
	Epics      []Epic      `json:"epics"`
	Tickets    []Ticket    `json:"tickets"`
}

// Milestone is one step of the long plan.
type Milestone struct {
	Key   string `json:"key"`
	Title string `json:"title"`
	Goal  string `json:"goal"`
}

// Epic groups tickets that reach one goal together.
type Epic struct {
	Key       string `json:"key"`
	Title     string `json:"title"`
	Goal      string `json:"goal"`
	Milestone string `json:"milestone"` // key of the milestone
}

// Ticket is one piece of work that can be built and merged alone.
type Ticket struct {
	Key        string   `json:"key"`  // small letters, digits, hyphens; unique in the plan
	Epic       string   `json:"epic"` // key of the epic
	Title      string   `json:"title"`
	Goal       string   `json:"goal"` // what works afterwards, seen by the user
	Build      []string `json:"build"`
	Acceptance []string `json:"acceptance"` // each can be checked with yes or no
	Tests      []string `json:"tests"`
	NotIn      []string `json:"not_in"`
	After      []string `json:"after"`  // keys of tickets that must be merged first
	Risk       string   `json:"risk"`   // low, medium, high
	Open       []string `json:"open"`   // questions nobody answered; such a ticket is never ready
	Covers     []string `json:"covers"` // items of brief.in_scope, word for word
}
