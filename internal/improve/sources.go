package improve

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/session"
)

const (
	maxPrompt = 60_000 // bytes of the data for the model, about
	maxWords  = 1500   // characters of one text of a source
	maxHead   = 500    // characters of one text about a session
)

// Kinds of sources.
const (
	SourceIssue    = "issue"    // a published ticket that was merged or is stuck
	SourceFeedback = "feedback" // what a person said about the result
	SourceBrief    = "brief"    // an item of the scope that no ticket covers
)

// Source is what a proposal rests on. The ID is unique in its session and never given to anything else there.
type Source struct {
	Kind string `json:"kind"`
	ID   string `json:"id"` // owner/name#12 of an issue, F1 of feedback, S1 of a statement of the brief
}

// item is a source with what it says.
type item struct {
	session string
	source  Source
	hash    string // of what it says
	fresh   bool   // a result or feedback that is new or changed since the last look
	shown   shownSource
}

// question is what the model gets.
type question struct {
	Sessions []shownSession  `json:"sessions"`
	Earlier  []shownProposal `json:"earlier"`
}

type shownSession struct {
	ID      string        `json:"id"`
	Title   string        `json:"title"`
	Repo    string        `json:"repo"`
	Problem string        `json:"problem"`
	Users   string        `json:"users"`
	Outcome string        `json:"outcome"`
	Sources []shownSource `json:"sources"`
}

type shownSource struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	New        bool   `json:"new,omitempty"`
	Title      string `json:"title,omitempty"` // of the ticket
	Goal       string `json:"goal,omitempty"`
	State      string `json:"state,omitempty"`
	Cause      string `json:"cause,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Said       string `json:"said,omitempty"`
	Question   string `json:"question,omitempty"`
	Answer     string `json:"answer,omitempty"`
	Understood string `json:"understood,omitempty"`
	Text       string `json:"text,omitempty"` // of an item of the brief
	OutOfScope bool   `json:"out_of_scope,omitempty"`
}

type shownProposal struct {
	Session string   `json:"session"`
	Kind    string   `json:"kind"`
	Title   string   `json:"title"`
	State   string   `json:"state"`
	Why     string   `json:"why,omitempty"`
	Sources []string `json:"sources"`
}

// collect returns what to ask and the sources in it. There are none if no session has a fresh one. What finds no room
// is not among them, so it stays fresh for the next call: fresh sources come first, then the others, then old proposals.
func collect(sessions []*session.Session, known *content) (question, []item) {
	q := question{Sessions: []shownSession{}, Earlier: []shownProposal{}}
	left := maxPrompt
	fits := func(v any) bool {
		size := jsonSize(v) + 1 // the comma
		if size > left {
			return false
		}
		left -= size
		return true
	}

	shown, others := []item{}, []item{}
	place := map[string]int{} // id of a session -> its index in q.Sessions
	show := func(it item) {
		at := &q.Sessions[place[it.session]]
		at.Sources = append(at.Sources, it.shown)
		shown = append(shown, it)
	}
	for _, sess := range sessions {
		if sess.Stage != session.StagePublished || sess.Archived || sess.Plan == nil {
			continue
		}
		if _, twice := place[sess.ID]; twice {
			continue
		}
		items := sourcesOf(sess, known)
		fresh := slices.IndexFunc(items, func(it item) bool { return it.fresh })
		if fresh < 0 {
			continue
		}
		head := shownSession{
			ID: sess.ID, Title: cut(sess.Title, maxHead), Repo: sess.Repo, Problem: cut(sess.Brief.Problem, maxHead),
			Users: cut(sess.Brief.Users, maxHead), Outcome: cut(sess.Brief.Outcome, maxHead), Sources: []shownSource{},
		}
		if jsonSize(head)+jsonSize(items[fresh].shown)+2 > left {
			continue
		}
		fits(head)
		place[sess.ID] = len(q.Sessions)
		q.Sessions = append(q.Sessions, head)
		for _, it := range items {
			if !it.fresh {
				others = append(others, it)
			} else if fits(it.shown) {
				show(it)
			}
		}
	}
	for _, it := range others {
		if fits(it.shown) {
			show(it)
		}
	}
	for _, p := range slices.Backward(known.Proposals) { // the newest first
		if _, ok := place[p.Session]; !ok {
			continue
		}
		old := shownProposal{Session: p.Session, Kind: p.Kind, Title: p.Title, State: p.State, Why: cut(p.Why, maxHead), Sources: []string{}}
		for _, s := range p.Sources {
			old.Sources = append(old.Sources, s.ID)
		}
		if !fits(old) {
			break
		}
		q.Earlier = append(q.Earlier, old)
	}
	return q, shown
}

// sourcesOf returns the sources of a published session: results in the order of the plan, then feedback and what was
// left out by number.
func sourcesOf(sess *session.Session, known *content) []item {
	items := []item{}
	add := func(s shownSource, says ...string) {
		it := item{session: sess.ID, source: Source{Kind: s.Kind, ID: s.ID}, hash: hashOf(says), shown: s}
		// An item of the brief is no news. It is looked at along with results and feedback.
		it.fresh = s.Kind != SourceBrief && known.Looked[lookedKey(sess.ID, s.ID)].Hash != it.hash
		it.shown.New = it.fresh
		items = append(items, it)
	}

	titles := map[string]string{}
	covered := []string{}
	for _, t := range sess.Plan.Tickets {
		titles[t.Key] = t.Title
		covered = append(covered, t.Covers...)
		issue, p := sess.Issues[t.Key], sess.Progress[t.Key]
		// A ticket that waits or is being built has no result yet.
		if issue.Number == 0 || p.State != session.ProgressMerged && p.State != session.ProgressStuck {
			continue
		}
		add(shownSource{
			ID: issueID(issue), Kind: SourceIssue,
			Title: cut(t.Title, maxHead), Goal: cut(t.Goal, maxWords), State: p.State, Cause: p.Cause, Reason: cut(p.Reason, maxWords),
		}, p.State, p.Cause, strconv.Itoa(p.Pull), p.Reason)
	}
	for _, id := range byNumber(sess.Feedback) {
		f := sess.Feedback[id]
		if f.Question != "" && f.Answer == "" {
			continue // nobody knows yet what is meant
		}
		add(shownSource{
			ID: id, Kind: SourceFeedback, Title: cut(titles[f.Ticket], maxHead), Said: cut(f.Said, maxWords),
			Question: cut(f.Question, maxHead), Answer: cut(f.Answer, maxWords), Understood: cut(f.Understood, maxWords),
		}, f.Ticket, f.Said, f.Answer)
	}
	for _, id := range byNumber(sess.Statements) {
		st := sess.Statements[id]
		if st.Gone || st.Kind != session.KindInScope && st.Kind != session.KindOutOfScope ||
			slices.ContainsFunc(covered, func(text string) bool { return session.SameText(text, st.Text) }) {
			continue
		}
		add(shownSource{
			ID: id, Kind: SourceBrief, Text: cut(st.Text, maxWords), OutOfScope: st.Kind == session.KindOutOfScope,
		}, st.Kind, st.Text)
	}
	return items
}

// StartOf returns the proposal as the start of a new session, with what its sources say now. sess is the session that
// they belong to.
func StartOf(sess *session.Session, p Proposal) session.Start {
	return session.Start{
		Session: p.Session, Kind: p.Kind, Title: p.Title, Reason: p.Reason, Use: p.Use, Size: p.Size, Sources: Texts(sess, p.Sources),
	}
}

// Texts returns the sources with what they say now. The text is empty if the session is nil or has lost the source,
// such as a ticket that left the plan.
func Texts(sess *session.Session, sources []Source) []session.StartSource {
	out := make([]session.StartSource, 0, len(sources))
	for _, s := range sources {
		out = append(out, session.StartSource{Kind: s.Kind, ID: s.ID, Text: textOf(sess, s)})
	}
	return out
}

func textOf(sess *session.Session, source Source) string {
	if sess == nil {
		return ""
	}
	lines := []string{}
	add := func(label, text string, limit int) {
		if text = cut(text, limit); text != "" {
			lines = append(lines, label+text)
		}
	}
	switch source.Kind {
	case SourceIssue:
		if sess.Plan == nil {
			break
		}
		for _, t := range sess.Plan.Tickets {
			if issue := sess.Issues[t.Key]; issue.Number == 0 || issueID(issue) != source.ID {
				continue
			}
			p := sess.Progress[t.Key]
			add("", t.Title, maxHead)
			add("Goal: ", t.Goal, maxWords)
			add("State: ", strings.TrimSpace(p.State+" "+strings.ReplaceAll(p.Cause, "_", " ")), maxHead)
			add("Comment of the factory: ", p.Reason, maxWords)
		}
	case SourceFeedback:
		f := sess.Feedback[source.ID]
		add("", f.Said, maxWords)
		add("Ideamill asked: ", f.Question, maxHead)
		add("Answer: ", f.Answer, maxWords)
		add("Ideamill understood: ", f.Understood, maxWords)
	case SourceBrief:
		st := sess.Statements[source.ID]
		label := "In the scope, without a ticket: "
		if st.Kind == session.KindOutOfScope {
			label = "Left out of the scope: "
		}
		add(label, st.Text, maxWords)
	}
	return strings.Join(lines, "\n")
}

func issueID(issue session.Issue) string { return issue.Repo + "#" + strconv.Itoa(issue.Number) }

// lookedKey names a source of a session. An id of a session has no slash.
func lookedKey(sessionID, sourceID string) string { return sessionID + "/" + sourceID }

// byNumber returns the ids in order: F2 comes before F10.
func byNumber[T any](m map[string]T) []string {
	return slices.SortedFunc(maps.Keys(m), func(a, b string) int {
		return cmp.Or(cmp.Compare(len(a), len(b)), cmp.Compare(a, b))
	})
}

func hashOf(says []string) string {
	data, _ := json.Marshal(says) // a list of strings always has a JSON form
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func cut(text string, limit int) string {
	text = strings.TrimSpace(text)
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}

func jsonSize(v any) int {
	data, _ := json.Marshal(v) // only structs of strings, bools and lists come here
	return len(data)
}
