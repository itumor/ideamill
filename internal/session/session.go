// Package session holds what a person said and what was settled, and keeps it in files.
package session

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strconv"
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

	// Statements has the entries of the brief by their ID, also those that are gone. The Store
	// compares it with the brief at each write, see NumberStatements.
	Statements map[string]Statement `json:"statements"`

	Plan *plan.Plan `json:"plan,omitempty"`

	// HandEdited has the keys of the tickets that a person edited by hand since the plan was made.
	// An instruction changes such a ticket only if it names it.
	HandEdited KeySet `json:"hand_edited"`

	// Lessons has the ids of the rules of the package lessons that the plan was made with. Editing the plan or changing it
	// by an instruction keeps them.
	Lessons KeySet `json:"lessons"`

	// Files of older versions have none of these, so each can be nil.
	Approvals map[string]time.Time   `json:"approvals"` // plan_sha256 -> when a person approved that plan
	Issues    map[string]Issue       `json:"issues"`    // key of an epic or a ticket -> its issue
	Repos     map[string]RepoContent `json:"repos"`     // owner/name -> what was read there, or the names of what Ideamill wrote into a new one; only the entry of Repo counts

	// Quotes has the words of the person on which a decision rests, by Decision.What. A decision of an
	// older version has none. The map is never nil once a session was created, written or read.
	Quotes map[string]Quote `json:"quotes"`

	// Doubles has what a person chose for tickets that look like an old issue, by the key of the ticket.
	// Only choices that still hold are written, see MarshalJSON.
	Doubles map[string]Double `json:"doubles,omitempty"`

	// Specifications has the pull request that brings the OpenSpec files into a repo, by owner/name.
	// Like Quotes the map is never nil once a session was created, written or read.
	Specifications map[string]Specification `json:"specifications"`

	// NewRepos has the repo that Ideamill was told to create and that is not finished yet, by owner/name: one at
	// most. When it is finished, it becomes Repo and leaves the map. Like Quotes the map is never nil.
	NewRepos map[string]NewRepo `json:"new_repos"`

	// Progress has what became of the issues when Ideamill looked last, by the key of the epic or the
	// ticket. Like Quotes the map is never nil once a session was created, written or read.
	Progress map[string]Progress `json:"progress"`

	// Code has what was found in the code of a repo for the plan, by owner/name; only the entry of Repo
	// counts. Like Quotes the map is never nil once a session was created, written or read.
	Code map[string]Code `json:"code"`

	// Specs has the requirements of the plan, by its plan_sha256; only the entry of the present plan
	// counts. Like Quotes the map is never nil once a session was created, written or read.
	Specs map[string]plan.Spec `json:"specs"`

	// LastScenarios has the highest number that a scenario of a requirement ever had, by the number of
	// the requirement, so that none is given again: 2 for R1 after R1.2, also when R1.2 is gone. Like
	// Quotes the map is never nil once a session was created, written or read.
	LastScenarios map[string]int `json:"last_scenarios"`

	// Feedback has what a person said about the published result, by its number: F1, F2 and so on. Like
	// Quotes the map is never nil once a session was created, written or read.
	Feedback map[string]Feedback `json:"feedback"`

	// Proposal has what a specification needs beside the brief, by the part, which is one of ProposalParts.
	// Like Quotes the map is never nil once a session was created, written or read.
	Proposal map[string][]ProposalEntry `json:"proposal"`

	// Start has the proposal of the backlog that this session began with, by the id of the proposal: one at most,
	// and none in a session that a person began. Like Quotes the map is never nil once a session was created,
	// written or read.
	Start map[string]Start `json:"start"`

	// DesignCode has the code that the design of a plan was written with, by the plan_sha256 of Specs. It is kept
	// because Code gives new numbers at each reading. Like Quotes the map is never nil once a session was created,
	// written or read.
	DesignCode map[string]DesignCode `json:"design_code"`

	// Checks has what the code says about the technical assumptions, by the number of the statement: S1. An entry
	// leaves with its statement, also when that is reworded, and becomes unknown when Repo changes. Like Quotes the
	// map is never nil once a session was created, written or read.
	Checks map[string]Check `json:"checks"`

	// TakenOut has the requirements that a person or an improvement took out of the specification, by their number, which
	// is never given again. Like Quotes the map is never nil once a session was created, written or read.
	TakenOut map[string]TakenOut `json:"taken_out"`

	// Reviews has what the independent reviewer found, by the spec_sha256 of the specification that it looked at. Only
	// the one of PresentReview counts. Like Quotes the map is never nil once a session was created, written or read.
	Reviews map[string]Review `json:"reviews"`

	// Revisions has the best specification of each run of improving, by its spec_sha256; the newest 20 stay. Like Quotes
	// the map is never nil once a session was created, written or read.
	Revisions map[string]Revision `json:"revisions"`

	// Reports has how good the specification was before and after each run of improving, by Report.Key; the newest 40 stay.
	// Like Quotes the map is never nil once a session was created, written or read.
	Reports map[string]Report `json:"reports"`

	// DesignEdits has the texts that a person gave an entry of the technical design, by the entry, see NoteDesign. An entry
	// of the design with other words is not theirs. Like Quotes the map is never nil once a session was created, written or read.
	DesignEdits map[string][]string `json:"design_edits"`

	// Quick has the newest run that goes from one message to a finished specification by itself, see LatestQuick: one at
	// most. Like Quotes the map is never nil once a session was created, written or read.
	Quick map[string]Quick `json:"quick"`

	// QuickInputs has what the run in Quick needs to go on, see LatestQuickInput: one at most. Like Quotes the map is
	// never nil once a session was created, written or read.
	QuickInputs map[string]QuickInput `json:"quick_inputs"`

	// NoRequirement has the decisions that are not about what the program does, by the number of the statement: S1. An entry
	// belongs to the text that the statement had, see WithoutRequirement. Like Quotes the map is never nil once a session was
	// created, written or read.
	NoRequirement map[string]NoRequirement `json:"no_requirement"`

	// QuickText has what the person typed for the run in Quick, as the chat shows it, see SetQuickText: one at most. Like
	// Quotes the map is never nil once a session was created, written or read.
	QuickText map[string]string `json:"quick_text"`

	// Settled has the answers to open questions of the plan and of improving, by the ID that package settle gives a question.
	// Like Quotes the map is never nil once a session was created, written or read.
	Settled map[string]Settled `json:"settled"`

	// QuickChanges has the messages with which a person went on in the chat, by their number: 1, 2 and so on, see QuickChange.
	// Like Quotes the map is never nil once a session was created, written or read.
	QuickChanges map[string]QuickChange `json:"quick_changes"`

	// PlainQuestions has the words in which a finding of Reviews is put to the person, by the Key of the finding. An entry
	// leaves when no review has that finding any more. Like Quotes the map is never nil once a session was created, written
	// or read.
	PlainQuestions map[string]PlainQuestion `json:"plain_questions"`

	// Recommendations has what the model recommends for the open questions of the plan and of improving, by the ID that
	// package settle gives a question. An entry leaves when its question is not open any more. Like Quotes the map is never
	// nil once a session was created, written or read.
	Recommendations map[string]Recommendation `json:"recommendations"`

	// SameQuestions has the open questions that ask the same in different words: the texts of each group, by the ID that
	// package settle gives the first one, which stands for the group. A question is in one group at most, see
	// JoinQuestions. Like Quotes the map is never nil once a session was created, written or read.
	SameQuestions map[string][]string `json:"same_questions"`

	// PointNotes has what an open point of the brief that improving asked about is about, and the first recommendation, by the ID
	// that package settle gives its text. An entry leaves with its point, and a point can have none. Like Quotes the map is never
	// nil once a session was created, written or read.
	PointNotes map[string]PointNote `json:"point_notes"`

	// Refused has one sentence about what Go refused of the improvements of a run, by the spec_sha256 of its entry in
	// Revisions. A run of which nothing was refused has none, and an entry leaves with its revision. Like Quotes the map is
	// never nil once a session was created, written or read.
	Refused map[string]string `json:"refused"`

	// Details has the requirements without a source that are only a careful detail, by their number: R1. An entry belongs to
	// the text that the requirement had, see CarefulDetails. Like Quotes the map is never nil once a session was created,
	// written or read.
	Details map[string]Detail `json:"details"`

	// CreatedRepos has what Ideamill put into each repo that it created for this session, by owner/name, so that nobody is
	// asked to read a repo in which nothing else stands, see RepoIsNew. Like Quotes the map is never nil once a session was
	// created, written or read.
	CreatedRepos map[string]CreatedRepo `json:"created_repos"`

	// Followed has the number that took the place of another one, by the old one: S40 -> S72, when an assumption became a
	// decision that says the same. The requirements keep the old number, see FollowSpec. Like Quotes the map is never nil once a
	// session was created, written or read.
	Followed map[string]string `json:"followed"`

	// AnswerDecisions has the decision of the brief that an answer of the person became, by the ID of the question as in
	// Settled. An entry stays when the person rewords the decision or takes it back, so the decision does not come back, see
	// DecideAnswer. Like Quotes the map is never nil once a session was created, written or read.
	AnswerDecisions map[string]AnswerDecision `json:"answer_decisions"`

	// SmallChoices has the small questions that Ideamill settled by itself, by the ID that package settle gives a question: the
	// text of the assumption that its answer became. It is a choice and nothing that can be true or false, see SmallChoice.
	// Like Quotes the map is never nil once a session was created, written or read.
	SmallChoices map[string]string `json:"small_choices"`

	// Accepted has what the person accepted on the card of a Quick start and the newest run writes into the plan, see
	// LatestAccepted: one at most, and none if that run began with a message. Like Quotes the map is never nil once a session
	// was created, written or read.
	Accepted map[string]Accepted `json:"accepted"`
}

// TakenOut is why a requirement was taken out, and the criteria that it carried then. An improvement names the one that
// stays as the reason.
type TakenOut struct {
	Reason   string           `json:"reason"`
	Criteria []plan.Criterion `json:"criteria"`
}

// DesignCode is what the technical design of a plan rests on.
type DesignCode struct {
	Plan     string     `json:"plan_sha256"` // the plan that the design was written for, or that a person last edited it for
	Repo     string     `json:"repo"`        // owner/name; empty if no code was there
	Commit   string     `json:"commit"`
	Evidence []Evidence `json:"evidence"`
}

// Start is an accepted proposal as it was when its session was opened. Its texts come from a model and from other
// people, and none of them are words of the person in this session.
type Start struct {
	Session string        `json:"session"` // id of the session that the proposal is about
	Kind    string        `json:"kind"`    // repair, finish, improve, new
	Title   string        `json:"title"`
	Reason  string        `json:"reason"`
	Use     string        `json:"use"`  // what a person has from it afterwards
	Size    string        `json:"size"` // small, medium, large
	Sources []StartSource `json:"sources"`
}

// StartSource is a source of the proposal with what it said.
type StartSource struct {
	Kind string `json:"kind"` // issue, feedback, brief
	ID   string `json:"id"`   // owner/name#12, F1, S1; it belongs to Start.Session
	Text string `json:"text"` // empty if that session has lost the source
}

// StartedFrom returns the proposal that the session began with and its id, if there is one.
func (s *Session) StartedFrom() (id string, start Start, ok bool) {
	for id, start := range s.Start {
		return id, start, true
	}
	return "", Start{}, false
}

// Feedback is what a person said about the result, beside what the model made of it. The model never changes their words.
type Feedback struct {
	Ticket     string    `json:"ticket"`     // key of the ticket that it is about, empty for the whole
	Said       string    `json:"said"`       // word for word
	At         time.Time `json:"at"`         // when it was said
	Understood string    `json:"understood"` // what the model made of it, and of the answer if there is one

	// Question is what the model asked back because the words were unclear. It asks once at most.
	Question string     `json:"question,omitempty"`
	Answer   string     `json:"answer,omitempty"`   // word for word; empty while the question is open
	Answered *time.Time `json:"answered,omitempty"` // when the answer was said
}

// AddFeedback stores f under the next number and returns that number.
func (s *Session) AddFeedback(f Feedback) string {
	highest := 0
	for id := range s.Feedback {
		if n, err := strconv.Atoi(strings.TrimPrefix(id, "F")); err == nil {
			highest = max(highest, n)
		}
	}
	if s.Feedback == nil {
		s.Feedback = map[string]Feedback{}
	}
	id := "F" + strconv.Itoa(highest+1)
	s.Feedback[id] = f
	return id
}

// Code is what Ideamill read of the code of a repo, all of it at one commit. The texts of the files are not stored.
type Code struct {
	Commit   string     `json:"commit"`   // empty while nothing was read
	Private  bool       `json:"private"`  // what GitHub said last
	Allowed  bool       `json:"allowed"`  // a person said that the model may get the code of this private repo
	Files    []CodeFile `json:"files"`    // the ones that were read
	LeftOut  []CodeFile `json:"left_out"` // the ones that the model named and that were not read
	Evidence []Evidence `json:"evidence"`

	// Specs is what openspec/specs/ of the repo says at the same commit, also the names of those that were not read.
	// It is missing if there is nothing.
	Specs []Capability `json:"specs,omitempty"`
}

// Capability is one openspec/specs/<name>/spec.md of the repo.
type Capability struct {
	Name         string                `json:"name"`             // of the folder
	Unread       string                `json:"unread,omitempty"` // why the file was not read; nobody knows what stands in it then
	Purpose      string                `json:"purpose"`
	Requirements []ExistingRequirement `json:"requirements"`
}

// ExistingRequirement is a requirement that the repo has already.
type ExistingRequirement struct {
	Name      string             `json:"name"` // exactly as it stands there
	Text      string             `json:"text"` // without comments, but with those in code
	Scenarios []ExistingScenario `json:"scenarios"`
}

// ExistingScenario has its steps, or Text if they are not GIVEN, WHEN and THEN in this order.
type ExistingScenario struct {
	Name  string   `json:"name"`
	Given []string `json:"given"`
	When  []string `json:"when"`
	Then  []string `json:"then"`
	Text  string   `json:"text,omitempty"` // everything below the name
}

// CodeFile is a file that the model named.
type CodeFile struct {
	Path   string `json:"path"`
	Reason string `json:"reason"` // why it matters for the plan, or why it was left out
}

// Evidence is a statement about the code with the words of the code that prove it.
type Evidence struct {
	ID    string `json:"id"`    // E1, E2 and so on, given by Go
	File  string `json:"file"`  // path of one of Code.Files
	Line  int    `json:"line"`  // where the quote starts, counted from 1 by Go
	Quote string `json:"quote"` // word for word
	Says  string `json:"says"`
}

// NewRepo returns the repo that is not finished yet with its name, if there is one.
func (s *Session) NewRepo() (name string, repo NewRepo, ok bool) {
	for name, repo := range s.NewRepos {
		return name, repo, true
	}
	return "", NewRepo{}, false
}

// NewRepo is what a person confirmed for a new repo, and how far Ideamill got with it.
type NewRepo struct {
	Private bool   `json:"private"`           // only people with access can read it
	License string `json:"license,omitempty"` // the key of a licence on GitHub, such as mit; empty for none

	// ID is the one of the repo on GitHub. It is 0 from before the repo is created until GitHub answers. If the
	// answer is lost, nobody knows whether the repo was created, and its description tells whose it is.
	ID int64 `json:"id"`

	Base    string `json:"base_commit,omitempty"`    // the first commit, which GitHub made
	Commit  string `json:"commit,omitempty"`         // the one with the files that is surely on the default branch
	Sending string `json:"sending_commit,omitempty"` // one that is being put there; stored before the branch is written
}

// CreatedRepo is what Ideamill wrote into a repo that it created. It has no text of a file.
type CreatedRepo struct {
	Commit string   `json:"commit"`        // the one with the files
	Paths  []string `json:"paths"`         // all files at that commit, also the licence that GitHub wrote
	Readme string   `json:"readme_sha256"` // of the text of README.md
}

// NewCreatedRepo keeps of the README only its hash.
func NewCreatedRepo(commit string, paths []string, readme string) CreatedRepo {
	return CreatedRepo{Commit: commit, Paths: paths, Readme: hashText(readme)}
}

func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// RepoIsNew reports whether Ideamill created the present repo and nothing of somebody else is known in it: no other
// commit, no other file and no other README. There is nothing to read in such a repo, so it counts like none.
//
// A session of an older version has no entry in CreatedRepos, and a finished creation left no other trace in it: then the
// repo has to be read. It still knows its work only if the creation is unfinished and NewRepos has the commit that was
// seen on the default branch. Then the repo is new as long as nothing was read there. The id alone proves nothing: a
// creation also stops because somebody else wrote into the repo.
func (s *Session) RepoIsNew() bool {
	if s.Repo == "" {
		return false
	}
	var created CreatedRepo
	known := false
	for name, one := range s.CreatedRepos {
		if strings.EqualFold(name, s.Repo) {
			created, known = one, true
		}
	}
	if !known {
		for name, one := range s.NewRepos {
			known = known || strings.EqualFold(name, s.Repo) && one.ID != 0 && one.Commit != ""
		}
	}
	if !known {
		return false
	}
	// A person can write the name in other letters, so more than one entry can be about this repo.
	for name, code := range s.Code {
		if strings.EqualFold(name, s.Repo) && code.Commit != "" && code.Commit != created.Commit {
			return false
		}
	}
	for name, content := range s.Repos {
		if strings.EqualFold(name, s.Repo) && !created.wrote(content) {
			return false
		}
	}
	return true
}

// wrote reports whether all that was read of a repo comes from Ideamill. Without an entry nothing does.
func (c CreatedRepo) wrote(content RepoContent) bool {
	if c.Commit == "" {
		return false
	}
	for _, name := range content.Names {
		if !slices.Contains(c.Paths, name) {
			return false
		}
	}
	for _, file := range content.Files { // of these the text is known too, and a part of it proves nothing
		if file.Path != "README.md" || file.Cut || hashText(file.Text) != c.Readme {
			return false
		}
	}
	return true
}

// States of a published ticket.
const (
	ProgressWaiting  = "waiting"  // nobody builds it yet
	ProgressBuilding = "building" // a factory has it
	ProgressReview   = "review"   // its pull request is open
	ProgressMerged   = "merged"
	ProgressStuck    = "stuck" // a person has to look, see Progress.Cause
)

// Why a ticket is stuck.
const (
	CauseGone    = "gone"     // its issue is no longer in the repo
	CauseClosed  = "closed"   // its issue was closed without a merge
	CauseRefused = "refused"  // its pull request was closed without a merge
	CauseGivenUp = "given_up" // the factory took its label away and left a comment
)

// Progress is what became of an issue. Reason and Author are texts of other people.
type Progress struct {
	State  string    `json:"state"`
	Cause  string    `json:"cause,omitempty"`  // only of a stuck one
	Pull   int       `json:"pull,omitempty"`   // number of the pull request, 0 without one
	Reason string    `json:"reason,omitempty"` // the newest comment of the factory
	Author string    `json:"author,omitempty"` // who wrote the reason
	Read   time.Time `json:"read"`             // when Ideamill looked

	// StuckBefore is the cause for which the ticket was stuck at an earlier look, the newest one. So a ticket that was
	// merged in the end is known as one that came back.
	StuckBefore string `json:"stuck_before,omitempty"`
}

// Specification is the pull request with the OpenSpec files of a session, and what Ideamill wrote on its branch.
type Specification struct {
	Number int    `json:"number"` // of the pull request; 0 while nobody knows whether it was opened
	Commit string `json:"commit"` // the last one that Ideamill surely put on the branch
	// Sending is a commit that is being put on the branch. It is stored before the branch is written and
	// becomes Commit when GitHub answers. If the answer is lost, the branch can be at either of the two.
	Sending string `json:"sending_commit,omitempty"`
}

// What can be done with a ticket that looks like an old issue. Without a choice it is created.
const (
	ChoiceCreate = "create" // create the ticket as if there were no old issue
	ChoiceLeave  = "leave"  // create nothing; tickets that wait for it wait for the old issue
	ChoiceLink   = "link"   // create the ticket and name the old issue in it
)

// Double is what a person chose for a ticket that looks like an old issue.
type Double struct {
	Repo   string `json:"repo"`          // owner/name of the old issue
	Number int    `json:"number"`        // of the old issue
	Ticket string `json:"ticket_sha256"` // TicketHash of the ticket that the person saw
	Choice string `json:"choice"`        // create, leave or link
}

// TicketHash identifies the title and the goal of a ticket, which are what is compared with old issues.
func TicketHash(t plan.Ticket) string {
	return hashText(t.Title + "\x00" + t.Goal)
}

// Double returns the choice for a ticket if it still holds: for this repo, title and goal.
func (s *Session) Double(t plan.Ticket) (Double, bool) {
	d, ok := s.Doubles[t.Key]
	return d, ok && strings.EqualFold(d.Repo, s.Repo) && d.Ticket == TicketHash(t)
}

// MarshalJSON drops the choices that do not hold any more, in the session too. So one that has
// lapsed does not come back, and the page needs no rule of its own. It turns missing quotes,
// specifications, new repos, progress, code, specs, feedback, proposal, start, design code, checks, requirements that were taken out, reviews, revisions, reports, edits of the design, runs, their inputs, their texts, decisions without a requirement, settled questions, messages that went on with a chat, plain questions, recommendations, questions that ask the same, notes of open points, refused improvements, careful details, created repos, followed numbers, decisions from answers, small choices and accepted decisions into empty maps, in the session too.
func (s *Session) MarshalJSON() ([]byte, error) {
	holding := map[string]Double{}
	if s.Plan != nil {
		for _, t := range s.Plan.Tickets {
			if d, ok := s.Double(t); ok {
				holding[t.Key] = d
			}
		}
	}
	s.Doubles = holding
	if s.Quotes == nil {
		s.Quotes = map[string]Quote{}
	}
	if s.Specifications == nil {
		s.Specifications = map[string]Specification{}
	}
	if s.NewRepos == nil {
		s.NewRepos = map[string]NewRepo{}
	}
	if s.Progress == nil {
		s.Progress = map[string]Progress{}
	}
	if s.Code == nil {
		s.Code = map[string]Code{}
	}
	if s.Specs == nil {
		s.Specs = map[string]plan.Spec{}
	}
	if s.LastScenarios == nil {
		s.LastScenarios = map[string]int{}
	}
	if s.Feedback == nil {
		s.Feedback = map[string]Feedback{}
	}
	if s.Proposal == nil {
		s.Proposal = map[string][]ProposalEntry{}
	}
	if s.Start == nil {
		s.Start = map[string]Start{}
	}
	if s.DesignCode == nil {
		s.DesignCode = map[string]DesignCode{}
	}
	if s.Checks == nil {
		s.Checks = map[string]Check{}
	}
	if s.TakenOut == nil {
		s.TakenOut = map[string]TakenOut{}
	}
	if s.Reviews == nil {
		s.Reviews = map[string]Review{}
	}
	if s.Revisions == nil {
		s.Revisions = map[string]Revision{}
	}
	if s.Reports == nil {
		s.Reports = map[string]Report{}
	}
	if s.DesignEdits == nil {
		s.DesignEdits = map[string][]string{}
	}
	if s.Quick == nil {
		s.Quick = map[string]Quick{}
	}
	if s.QuickInputs == nil {
		s.QuickInputs = map[string]QuickInput{}
	}
	if s.NoRequirement == nil {
		s.NoRequirement = map[string]NoRequirement{}
	}
	if s.QuickText == nil {
		s.QuickText = map[string]string{}
	}
	if s.Settled == nil {
		s.Settled = map[string]Settled{}
	}
	if s.QuickChanges == nil {
		s.QuickChanges = map[string]QuickChange{}
	}
	if s.PlainQuestions == nil {
		s.PlainQuestions = map[string]PlainQuestion{}
	}
	if s.Recommendations == nil {
		s.Recommendations = map[string]Recommendation{}
	}
	if s.SameQuestions == nil {
		s.SameQuestions = map[string][]string{}
	}
	if s.PointNotes == nil {
		s.PointNotes = map[string]PointNote{}
	}
	if s.Refused == nil {
		s.Refused = map[string]string{}
	}
	if s.Details == nil {
		s.Details = map[string]Detail{}
	}
	if s.CreatedRepos == nil {
		s.CreatedRepos = map[string]CreatedRepo{}
	}
	if s.Followed == nil {
		s.Followed = map[string]string{}
	}
	if s.AnswerDecisions == nil {
		s.AnswerDecisions = map[string]AnswerDecision{}
	}
	if s.SmallChoices == nil {
		s.SmallChoices = map[string]string{}
	}
	if s.Accepted == nil {
		s.Accepted = map[string]Accepted{}
	}
	type plain Session // without this method
	return json.Marshal((*plain)(s))
}

// UnmarshalJSON turns missing choices, quotes, specifications, new repos, progress, code, specs, feedback, proposal, start, design code, checks, requirements that were taken out, reviews, revisions, reports, edits of the design, runs, their inputs, their texts, decisions without a requirement, settled questions, messages that went on with a chat, plain questions, recommendations, questions that ask the same, notes of open points, refused improvements, careful details, created repos, followed numbers, decisions from answers, small choices and accepted decisions into empty maps, as MarshalJSON does.
func (s *Session) UnmarshalJSON(data []byte) error {
	type plain Session
	if err := json.Unmarshal(data, (*plain)(s)); err != nil {
		return err
	}
	if s.Doubles == nil {
		s.Doubles = map[string]Double{}
	}
	if s.Quotes == nil {
		s.Quotes = map[string]Quote{}
	}
	if s.Specifications == nil {
		s.Specifications = map[string]Specification{}
	}
	if s.NewRepos == nil {
		s.NewRepos = map[string]NewRepo{}
	}
	if s.Progress == nil {
		s.Progress = map[string]Progress{}
	}
	if s.Code == nil {
		s.Code = map[string]Code{}
	}
	if s.Specs == nil {
		s.Specs = map[string]plan.Spec{}
	}
	if s.LastScenarios == nil {
		s.LastScenarios = map[string]int{}
	}
	if s.Feedback == nil {
		s.Feedback = map[string]Feedback{}
	}
	if s.Proposal == nil {
		s.Proposal = map[string][]ProposalEntry{}
	}
	if s.Start == nil {
		s.Start = map[string]Start{}
	}
	if s.DesignCode == nil {
		s.DesignCode = map[string]DesignCode{}
	}
	if s.Checks == nil {
		s.Checks = map[string]Check{}
	}
	if s.TakenOut == nil {
		s.TakenOut = map[string]TakenOut{}
	}
	if s.Reviews == nil {
		s.Reviews = map[string]Review{}
	}
	if s.Revisions == nil {
		s.Revisions = map[string]Revision{}
	}
	if s.Reports == nil {
		s.Reports = map[string]Report{}
	}
	if s.DesignEdits == nil {
		s.DesignEdits = map[string][]string{}
	}
	if s.Quick == nil {
		s.Quick = map[string]Quick{}
	}
	if s.QuickInputs == nil {
		s.QuickInputs = map[string]QuickInput{}
	}
	if s.NoRequirement == nil {
		s.NoRequirement = map[string]NoRequirement{}
	}
	if s.QuickText == nil {
		s.QuickText = map[string]string{}
	}
	if s.Settled == nil {
		s.Settled = map[string]Settled{}
	}
	if s.QuickChanges == nil {
		s.QuickChanges = map[string]QuickChange{}
	}
	if s.PlainQuestions == nil {
		s.PlainQuestions = map[string]PlainQuestion{}
	}
	if s.Recommendations == nil {
		s.Recommendations = map[string]Recommendation{}
	}
	if s.SameQuestions == nil {
		s.SameQuestions = map[string][]string{}
	}
	if s.PointNotes == nil {
		s.PointNotes = map[string]PointNote{}
	}
	if s.Refused == nil {
		s.Refused = map[string]string{}
	}
	if s.Details == nil {
		s.Details = map[string]Detail{}
	}
	if s.CreatedRepos == nil {
		s.CreatedRepos = map[string]CreatedRepo{}
	}
	if s.Followed == nil {
		s.Followed = map[string]string{}
	}
	if s.AnswerDecisions == nil {
		s.AnswerDecisions = map[string]AnswerDecision{}
	}
	if s.SmallChoices == nil {
		s.SmallChoices = map[string]string{}
	}
	if s.Accepted == nil {
		s.Accepted = map[string]Accepted{}
	}
	return nil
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
// person can decide and that nobody has decided yet. Only the interview, the check of the assumptions and improving a specification write it. The page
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

// Quote is what the person said for a decision.
type Quote struct {
	Said string `json:"said"` // word for word
	Who  string `json:"who"`  // who said it; empty if nobody was named
}

// Term is a word with the meaning it has in this session.
type Term struct {
	Name    string `json:"name"`
	Meaning string `json:"meaning"`
}
