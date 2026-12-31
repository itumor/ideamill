package lessons

import (
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/readiness"
	"github.com/itumor/ideamill/internal/session"
)

const (
	maxPrompt  = 60_000 // bytes of the data for the model, about
	maxEarlier = 15_000 // of them for the rules that exist
	maxHead    = 300    // characters of a title
	maxWords   = 1000   // characters of a goal and of a reason
)

// What became of a ticket. One that waits or is being built for the first time has no result yet.
const (
	OutcomeAtOnce = "at_once" // merged, and never seen stuck
	OutcomeStuck  = "stuck"   // stuck now or at an earlier look, also if it was merged in the end
)

// Ticket is a published ticket with its result.
type Ticket struct {
	ID      string `json:"id"` // owner/name#12
	Session string `json:"session"`
	Title   string `json:"title"`
	Outcome string `json:"outcome"`
	Cause   string `json:"cause,omitempty"` // of a stuck one, see session.Progress
}

// result is a ticket with what is compared.
type result struct {
	Ticket
	goal       string
	reason     string
	score      int
	build      int
	acceptance int
	missing    []string       // parts that lost points in readiness
	lessons    session.KeySet // the rules that its plan was made with
}

// Group is what the tickets with the same outcome have in common.
type Group struct {
	Tickets    int            `json:"tickets"`
	Score      float64        `json:"score"`      // of readiness, on average, as the other numbers
	Build      float64        `json:"build"`      // things to build
	Acceptance float64        `json:"acceptance"` // criteria
	Missing    map[string]int `json:"missing"`    // part of a ticket -> how many tickets lost points there
	Causes     map[string]int `json:"causes"`     // why they got stuck -> how many
}

// Comparison sets the tickets that were merged at once beside those that got stuck.
type Comparison struct {
	AtOnce Group `json:"at_once"`
	Stuck  Group `json:"stuck"`
}

// Count is how many tickets had which result.
type Count struct {
	AtOnce int `json:"at_once"`
	Stuck  int `json:"stuck"`
}

// Compare compares the published tickets of the sessions.
func Compare(sessions []*session.Session) Comparison { return compare(resultsOf(sessions)) }

func compare(results []result) Comparison {
	group := func(outcome string) Group {
		g := Group{Missing: map[string]int{}, Causes: map[string]int{}}
		var score, build, acceptance int
		for _, r := range results {
			if r.Outcome != outcome {
				continue
			}
			g.Tickets++
			score, build, acceptance = score+r.score, build+r.build, acceptance+r.acceptance
			for _, part := range r.missing {
				g.Missing[part]++
			}
			if r.Cause != "" {
				g.Causes[r.Cause]++
			}
		}
		average := func(sum int) float64 { return math.Round(10*float64(sum)/float64(max(g.Tickets, 1))) / 10 }
		g.Score, g.Build, g.Acceptance = average(score), average(build), average(acceptance)
		return g
	}
	return Comparison{AtOnce: group(OutcomeAtOnce), Stuck: group(OutcomeStuck)}
}

// Effect counts the results of the tickets whose plan was made without the rule (before) and with it (after).
func Effect(ruleID string, sessions []*session.Session) (before, after Count) {
	for _, r := range resultsOf(sessions) {
		count := &before
		if r.lessons[ruleID] {
			count = &after
		}
		if r.Outcome == OutcomeStuck {
			count.Stuck++
		} else {
			count.AtOnce++
		}
	}
	return before, after
}

// resultsOf returns the tickets of the published plans that have a result. An archived session counts too: what it shows
// stays true.
func resultsOf(sessions []*session.Session) []result {
	results := []result{}
	for _, sess := range sessions {
		if sess.Stage != session.StagePublished || sess.Plan == nil {
			continue
		}
		for _, t := range sess.Plan.Tickets {
			issue, p := sess.Issues[t.Key], sess.Progress[t.Key]
			r := result{
				Ticket: Ticket{ID: issue.Repo + "#" + strconv.Itoa(issue.Number), Session: sess.ID, Title: cut(t.Title, maxHead)},
				goal:   cut(t.Goal, maxWords), reason: cut(p.Reason, maxWords), build: len(t.Build), acceptance: len(t.Acceptance),
				missing: []string{}, lessons: sess.Lessons,
			}
			switch {
			case issue.Number == 0:
				continue
			case p.State == session.ProgressStuck:
				r.Outcome, r.Cause = OutcomeStuck, p.Cause
			case p.StuckBefore != "":
				r.Outcome, r.Cause = OutcomeStuck, p.StuckBefore
			case p.State == session.ProgressMerged:
				r.Outcome = OutcomeAtOnce
			default:
				continue
			}
			ready := readiness.Check(t, sess.Plan.Tickets)
			r.score = ready.Score
			for _, problem := range ready.Problems {
				if !slices.Contains(r.missing, problem.Part) {
					r.missing = append(r.missing, problem.Part)
				}
			}
			results = append(results, r)
		}
	}
	return results
}

// question is what the model gets.
type question struct {
	Comparison Comparison    `json:"comparison"`
	Tickets    []shownTicket `json:"tickets"`
	Earlier    []shownRule   `json:"earlier"`
}

type shownTicket struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Goal       string   `json:"goal"`
	Outcome    string   `json:"outcome"`
	Cause      string   `json:"cause,omitempty"`
	Reason     string   `json:"reason,omitempty"`
	Score      int      `json:"score"`
	Build      int      `json:"build"`
	Acceptance int      `json:"acceptance"`
	Missing    []string `json:"missing"`
}

type shownRule struct {
	Text  string `json:"text"`
	State string `json:"state"`
}

// ask returns the question and the tickets in it. What finds no room is left out: the newest rules come first, and the
// two outcomes take turns, so that there is something to compare.
func ask(results []result, known []Rule) (question, []Ticket) {
	q := question{Comparison: compare(results), Tickets: []shownTicket{}, Earlier: []shownRule{}}
	left := maxEarlier
	fits := func(v any) bool {
		data, _ := json.Marshal(v) // only structs of texts, numbers and lists of them come here
		if len(data)+1 > left {    // the comma
			return false
		}
		left -= len(data) + 1
		return true
	}
	for _, rule := range slices.Backward(known) {
		old := shownRule{rule.Text, rule.State}
		if !fits(old) {
			break
		}
		q.Earlier = append(q.Earlier, old)
	}

	left += maxPrompt - maxEarlier
	groups := map[string][]result{}
	for _, r := range results {
		groups[r.Outcome] = append(groups[r.Outcome], r)
	}
	shown := []Ticket{}
	for i := range results {
		for _, outcome := range []string{OutcomeStuck, OutcomeAtOnce} {
			if i >= len(groups[outcome]) {
				continue
			}
			r := groups[outcome][i]
			ticket := shownTicket{
				r.ID, r.Title, r.goal, r.Outcome, r.Cause, r.reason, r.score, r.build, r.acceptance, r.missing,
			}
			if fits(ticket) {
				q.Tickets = append(q.Tickets, ticket)
				shown = append(shown, r.Ticket)
			}
		}
	}
	return q, shown
}

func cut(text string, limit int) string {
	text = strings.TrimSpace(text)
	if runes := []rune(text); len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}
