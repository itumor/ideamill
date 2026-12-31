package tracker

import (
	"html"
	"math"
	"regexp"
	"strings"
	"unicode"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/issue"
)

// Double is an issue that looks like a ticket of the plan that has no issue yet.
type Double struct {
	Key    string `json:"key"`    // of the ticket
	Number int    `json:"number"` // of the old issue
	Title  string `json:"title"`  // of the old issue
	URL    string `json:"url"`
	Choice string `json:"choice"` // one of session.Choices; create unless a person chose something else
}

const (
	// looksLike is the likeness from which on an issue is shown. The examples in testdata/doubles fix it.
	looksLike = 0.55
	// maxGoal is how many characters of an issue without a goal are compared. A long report would hide what it is about.
	maxGoal = 600
)

// compare finds the doubles of the tickets without an issue, and applies what a person chose.
func (p *publisher) compare() {
	var tickets []plan.Ticket
	var texts, issueTexts []text
	for _, t := range p.plan.Tickets {
		if p.found[t.Key] == nil {
			tickets = append(tickets, t)
			texts = append(texts, textOf(t.Title, t.Goal))
		}
	}
	if len(tickets) == 0 {
		return
	}
	var open []issue.Issue
	for _, issue := range p.others {
		if issue.State != "closed" {
			open = append(open, issue)
			issueTexts = append(issueTexts, textOf(issue.Title, goalOf(issue.Body)))
		}
	}
	weigh := weights(texts, issueTexts)
	for i, t := range tickets {
		choice, old := p.choice(t)
		if choice == session.ChoiceCreate {
			old = nil
			best := looksLike
			for j := range open {
				// The first of two that are equally like it wins.
				if score := likeness(texts[i], issueTexts[j], weigh); old == nil && score >= best || score > best {
					old, best = &open[j], score
				}
			}
		}
		if old == nil {
			continue
		}
		if choice == session.ChoiceLeave {
			p.leftOut[t.Key] = &found{Issue: *old}
		}
		p.result.Doubles = append(p.result.Doubles, Double{Key: t.Key, Number: old.Number, Title: old.Title, URL: old.URL, Choice: choice})
	}
}

// choice returns what a person chose for a ticket, with the old issue. It is create if nobody chose, and
// if the choice does not hold any more: the ticket or the repo changed, or the old issue is gone.
func (p *publisher) choice(t plan.Ticket) (string, *issue.Issue) {
	double, ok := p.session.Double(t)
	if !ok || double.Choice != session.ChoiceLeave && double.Choice != session.ChoiceLink {
		return session.ChoiceCreate, nil
	}
	for i := range p.others {
		if p.others[i].Number == double.Number {
			return double.Choice, &p.others[i]
		}
	}
	return session.ChoiceCreate, nil
}

// body is the text of the issue of a ticket.
func (p *publisher) body(t plan.Ticket) string {
	var like []string
	if choice, old := p.choice(t); choice == session.ChoiceLink {
		like = append(like, p.kind.ref(p.session.Repo, old.Number))
	}
	if p.spec != nil {
		return p.kind.aloneBody(p.spec, t, p.waits(t), like)
	}
	return p.kind.ticketBody(p.session.ID, t, p.waits(t), p.session.Brief.Assumptions, like...)
}

// epicBody is the text of the issue of an epic.
func (p *publisher) epicBody(e plan.Epic) string {
	if p.spec != nil {
		return p.kind.aloneEpicBody(p.spec, e)
	}
	return p.kind.epicBody(p.session.ID, e, p.plan.Milestones)
}

// text holds the words of a title, and those of the title and the goal.
type text struct{ title, all map[string]bool }

func textOf(title, goal string) text {
	return text{title: words(title), all: words(title + "\n" + goal)}
}

// weights returns how much a word counts: the fewer texts have it, the more.
func weights(lists ...[]text) func(word string) float64 {
	in, total := map[string]int{}, 0
	for _, list := range lists {
		total += len(list)
		for _, t := range list {
			for word := range t.all {
				in[word]++
			}
		}
	}
	return func(word string) float64 { return math.Log(1 + float64(total)/float64(max(in[word], 1))) }
}

// likeness is between 0, no word in common, and 1, the same words. Equal titles are enough,
// because people describe the same thing in other words.
func likeness(a, b text, weigh func(string) float64) float64 {
	return max(shared(a.title, b.title, weigh), shared(a.all, b.all, weigh))
}

// shared is the weight of the shared words as a part of the weight of all words.
func shared(a, b map[string]bool, weigh func(string) float64) float64 {
	var both, sum float64
	for word := range a {
		sum += weigh(word)
		if b[word] {
			both += 2 * weigh(word)
		}
	}
	for word := range b {
		sum += weigh(word)
	}
	if sum == 0 {
		return 0
	}
	return both / sum
}

// fillers say nothing about the matter. In a repo with few issues the weights cannot show that.
var fillers = func() map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(`
		a an and are as at be been but by can do does for from has have if in into is it its no not of on or so
		that the their them then there these they this to was we when which who will with without you your
		als am auf aus bei das dem den der des die ein eine einem einen einer er es für hat im ist kann mit
		nicht oder sich sie sind und von wenn wird zu zum zur`) {
		set[word] = true
	}
	return set
}()

// words returns the words of a text in small letters, without a plural s.
func words(s string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r)
	}) {
		if fillers[word] {
			continue
		}
		if len(word) > 3 && strings.HasSuffix(word, "s") && !strings.HasSuffix(word, "ss") {
			word = word[:len(word)-1]
		}
		set[word] = true
	}
	return set
}

var (
	comment = regexp.MustCompile(`(?s)<!--.*?-->`)
	// goalStart finds the heading "## Goal", as Ideamill writes it, and "**Goal.**" at the start of a line.
	goalStart = regexp.MustCompile(`(?im)^ {0,3}(?:#{1,6}[ \t]*goal[ \t:]*$|\*\*goal[.:]?\*\*:?)`)
	heading   = regexp.MustCompile(`(?m)^ {0,3}#{1,6}[ \t]`)
)

// goalOf returns the goal in the text of an issue, or the beginning of a text that names none.
func goalOf(body string) string {
	body = comment.ReplaceAllString(strings.ReplaceAll(body, "\r\n", "\n"), " ")
	if at := goalStart.FindStringIndex(body); at != nil {
		body = body[at[1]:]
		if end := heading.FindStringIndex(body); end != nil {
			body = body[:end[0]]
		}
	}
	body = strings.TrimSpace(body)
	if runes := []rune(body); len(runes) > maxGoal {
		body = string(runes[:maxGoal])
	}
	return html.UnescapeString(body) // Ideamill escapes what it writes
}
