package session

import (
	"reflect"
	"slices"
	"strconv"

	"github.com/itumor/ideamill/internal/plan"
)

// QuickChange is one message with which a person went on in a chat: what stood there before it, and what it did to the plan.
type QuickChange struct {
	Text   string     `json:"text"`             // what the person had typed for the run before
	State  string     `json:"state"`            // how that run ended, empty if there was none
	Reason string     `json:"reason,omitempty"` // why it ended so
	Card   *QuickCard `json:"card,omitempty"`   // what stood beside Plan in its card; nil if it had none

	// Plan is the one that the message changes, as it was before. Without one the run makes a plan from the brief.
	Plan *plan.Plan `json:"plan,omitempty"`

	// Instructions has what the plan has to follow: the message, and before it the earlier ones that the interview knows and
	// that never reached the plan, because their run ended before.
	Instructions []string `json:"instructions"`

	// Points and Scope are the open points and the scope, by the number of the statement, that the tickets were written for.
	// So it is known what the interview settled, took out or worded anew.
	Points []string          `json:"points"`
	Scope  map[string]string `json:"scope"`

	// Applied says that the plan has the changes. It is stored together with them, so they are never applied twice.
	Applied bool          `json:"applied"`
	New     []QuickTicket `json:"new"`
	Changed []QuickTicket `json:"changed"`
	Removed []QuickTicket `json:"removed"`
	LeftOut []QuickWish   `json:"left_out"` // what the person asked for and did not get
}

// QuickTicket names a ticket, also one that is gone.
type QuickTicket struct {
	Key   string `json:"key"`
	Title string `json:"title"`
}

// QuickWish is a part of a message that no change fulfils.
type QuickWish struct {
	Wish string `json:"wish"`
	Why  string `json:"why"`
}

// QuickCard is what a card showed beside the plan.
type QuickCard struct {
	Repo        string            `json:"repo"`
	Stage       string            `json:"stage"`
	Assumptions []string          `json:"assumptions"`
	Risks       []string          `json:"risks"`
	Waves       [][]string        `json:"waves"`
	Results     map[string]string `json:"results"` // key of a ticket -> how ready it was
	Issues      map[string]Issue  `json:"issues"`
	Doubles     map[string]Double `json:"doubles"`
}

// LatestQuickChange returns the newest entry, which belongs to the newest run.
func (s *Session) LatestQuickChange() (QuickChange, bool) {
	change, ok := s.QuickChanges[strconv.Itoa(s.lastQuickChange())]
	return change, ok
}

// AddQuickChange stores change under the next number.
func (s *Session) AddQuickChange(change QuickChange) { s.putQuickChange(s.lastQuickChange()+1, change) }

// SetQuickChange stores change in place of the newest entry. Without an entry it does nothing.
func (s *Session) SetQuickChange(change QuickChange) {
	if last := s.lastQuickChange(); last > 0 {
		s.putQuickChange(last, change)
	}
}

func (s *Session) putQuickChange(number int, change QuickChange) {
	if s.QuickChanges == nil {
		s.QuickChanges = map[string]QuickChange{}
	}
	change.Instructions = append([]string{}, change.Instructions...)
	change.Points = append([]string{}, change.Points...)
	change.New = append([]QuickTicket{}, change.New...)
	change.Changed = append([]QuickTicket{}, change.Changed...)
	change.Removed = append([]QuickTicket{}, change.Removed...)
	change.LeftOut = append([]QuickWish{}, change.LeftOut...)
	if change.Scope == nil {
		change.Scope = map[string]string{}
	}
	s.QuickChanges[strconv.Itoa(number)] = change
}

func (s *Session) lastQuickChange() int {
	last := 0
	for key := range s.QuickChanges {
		if n, err := strconv.Atoi(key); err == nil {
			last = max(last, n)
		}
	}
	return last
}

// NoteChangedTickets compares the plan with the one before the newest message, if its changes were applied. Later steps of
// the run change tickets too, so it is called after each of them.
func (s *Session) NoteChangedTickets() {
	change, ok := s.LatestQuickChange()
	if !ok || !change.Applied || change.Plan == nil || s.Plan == nil {
		return
	}
	change.New, change.Changed, change.Removed = nil, nil, nil
	find := func(p *plan.Plan, key string) int {
		return slices.IndexFunc(p.Tickets, func(t plan.Ticket) bool { return t.Key == key })
	}
	for _, t := range s.Plan.Tickets {
		named := QuickTicket{t.Key, t.Title}
		if i := find(change.Plan, t.Key); i < 0 {
			change.New = append(change.New, named)
		} else if !sameForPerson(change.Plan.Tickets[i], t, func(key string) bool { return find(s.Plan, key) < 0 }) {
			change.Changed = append(change.Changed, named)
		}
	}
	for _, t := range change.Plan.Tickets {
		if find(s.Plan, t.Key) < 0 {
			change.Removed = append(change.Removed, QuickTicket{t.Key, t.Title})
		}
	}
	s.SetQuickChange(change)
}

// sameForPerson reports whether old became now only by what follows from another change: it no longer waits for a ticket that
// is gone, or the scope that it covers has other words.
func sameForPerson(old, now plan.Ticket, gone func(key string) bool) bool {
	old.After = slices.DeleteFunc(slices.Clone(old.After), gone)
	old.Covers, now.Covers = nil, nil
	for _, t := range []*plan.Ticket{&old, &now} {
		for _, list := range []*[]string{&t.Build, &t.Acceptance, &t.Tests, &t.NotIn, &t.After, &t.Open} {
			if len(*list) == 0 {
				*list = nil
			}
		}
	}
	return reflect.DeepEqual(old, now)
}
