package loop

import (
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/session"
)

// sameQuestion reports whether the question asks for the same decision as one that was put to the person about the same
// place. A model finds other words for the same question each time, so the same quote is enough, or the same things
// with no more than additions. Without a quote the same finding stands for it. But who may read something and who may delete it are two decisions: a question for
// another kind of answer, about another action, or with one thing exchanged is a new one.
func sameQuestion(asked, next session.Asked) bool {
	old, now := meaningOf(asked.Text), meaningOf(next.Text)
	if old.kind != "" && now.kind != "" && old.kind != now.kind {
		return false
	}
	if len(old.actions) > 0 && len(missing(now.actions, old.actions)) > 0 {
		return false
	}
	onlyOld, onlyNow := len(missing(old.things, now.things)), len(missing(now.things, old.things))
	common := len(old.things) - onlyOld
	if common > 0 && (onlyOld == 0 || onlyNow == 0) {
		return true
	}
	if common > 0 && 2*common >= max(len(old.things), len(now.things)) {
		return false // the same sentence about another thing
	}
	return sameFinding(asked, next) || common > 0 && overlap(asked.Quote, next.Quote)
}

// sameFinding reports whether two questions at one place come from the same finding. A model words a finding anew each
// time, so its quote counts. The reasons of a check have no quote, but always the same words.
func sameFinding(a, b session.Asked) bool {
	if words(a.Quote) == "" && words(b.Quote) == "" {
		return words(a.About) != "" && words(a.About) == words(b.About)
	}
	return words(a.Quote) == words(b.Quote)
}

// meaning is what a question is about, without the words that only make it a sentence.
type meaning struct {
	kind    string   // what the answer is: who, time, often, many, where or why; empty if the words do not say it
	actions []string // what somebody may do, one word for all that mean the same
	things  []string // the other words
}

// kinds are the words that say what the answer is. The first one that stands in the question counts.
var kinds = []struct{ words, kind string }{
	{"how often", "often"}, {"how many", "many"}, {"how much", "many"}, {"how long", "time"}, {"when", "time"},
	{"where", "where"}, {"why", "why"},
	{"who", "who"}, {"whom", "who"}, {"whose", "who"}, {"which people", "who"}, {"which person", "who"}, {"which persons", "who"},
	{"which users", "who"}, {"which roles", "who"}, {"what people", "who"}, {"which user", "who"}, {"which role", "who"},
}

// actionWords has the words for an action by the one that stands for all of them.
var actionWords = index(map[string]string{
	"see":     "see sees seen seeing view read look access visible show shown",
	"change":  "change edit modify update write written correct",
	"delete":  "delete remove erase",
	"create":  "create add",
	"share":   "share",
	"export":  "export download",
	"approve": "approve confirm",
	"publish": "publish release",
})

var fillWords = index(map[string]string{"": `a an the of to in for from at on by with and or as is are be was were been do does did
	has have had may can could should shall must will would might allowed able permitted permission right rights only
	it its this that these those their there any some all what which how who whom whose people person persons
	when where why long often many much until`})

// index returns the key for each of the words.
func index(groups map[string]string) map[string]string {
	out := map[string]string{}
	for key, list := range groups {
		for _, word := range strings.Fields(list) {
			out[word] = key
		}
	}
	return out
}

func meaningOf(text string) meaning {
	text = words(text)
	m := meaning{}
	for _, k := range kinds {
		if strings.Contains(" "+text+" ", " "+k.words+" ") {
			m.kind = k.kind
			break
		}
	}
	for _, word := range strings.Fields(text) {
		if _, ok := fillWords[word]; ok {
			continue
		}
		if action, ok := actionOf(word); ok {
			m.actions = append(m.actions, action)
			continue
		}
		if !strings.HasSuffix(word, "ss") {
			word = strings.TrimSuffix(word, "s")
		}
		if !slices.Contains(m.things, word) {
			m.things = append(m.things, word)
		}
	}
	return m
}

// actionOf finds the action of a word, also for deletes, deleted and deleting.
func actionOf(word string) (string, bool) {
	if action, ok := actionWords[word]; ok {
		return action, true
	}
	for _, end := range []string{"s", "es", "d", "ed", "ing"} {
		stem, ok := strings.CutSuffix(word, end)
		if !ok {
			continue
		}
		for _, base := range []string{stem, stem + "e"} {
			if action, ok := actionWords[base]; ok {
				return action, true
			}
		}
	}
	return "", false
}

// missing returns the words of a that b does not have.
func missing(a, b []string) []string {
	return slices.DeleteFunc(slices.Clone(a), func(word string) bool { return slices.Contains(b, word) })
}
