package loop

import (
	"maps"

	"github.com/itumor/ideamill/internal/requirements"
	"github.com/itumor/ideamill/internal/session"
)

// detail is a requirement without a source that is only a careful detail, as the model sees it.
type detail struct {
	Requirement string `json:"requirement"`
	Statement   string `json:"statement"`
	Reason      string `json:"reason"`
}

// placeDetails puts each entry of details to the requirement that the answer returns. So it stays with it, and goes with it, when
// other entries of the answer are left out and the places change. An entry for a requirement that the answer does not return
// keeps its number.
func (a *answer) placeDetails() {
	a.detailsByID = map[string]session.Detail{}
	for _, one := range requirements.ReadDetails(a.Details) {
		at := one.Place - 1
		for i, g := range a.Requirements {
			if one.ID != "" && g.ID == one.ID {
				at = i
			}
		}
		switch {
		case at >= 0 && at < len(a.Requirements):
			a.Requirements[at].detail = &one.Detail
		case one.ID != "":
			a.detailsByID[one.ID] = one.Detail
		}
	}
}

// details returns the careful details of the next revision: those of the best one that still count, and those of the answer by
// the number that Go gave the requirement. An entry that does not count is no reason against the answer, because then the gap
// is there as before.
func (c *change) details(next revision) map[string]session.Detail {
	fresh := []requirement{} // the new ones of the answer, which keep their order in the specification
	for _, at := range c.givenAt {
		if at >= 0 && c.a.Requirements[at].ID == "" {
			fresh = append(fresh, c.a.Requirements[at])
		}
	}
	entries := maps.Clone(c.a.detailsByID)
	if entries == nil {
		entries = map[string]session.Detail{}
	}
	for _, g := range c.a.Requirements {
		if g.ID != "" && g.detail != nil {
			entries[g.ID] = *g.detail
		}
	}
	for _, r := range next.spec.Requirements {
		if _, isOld := requirementOf(c.best.spec, r.ID); !isOld && len(fresh) > 0 {
			if fresh[0].detail != nil {
				entries[r.ID] = *fresh[0].detail
			}
			fresh = fresh[1:]
		}
		if entry, ok := entries[r.ID]; ok {
			entry.Text = r.Text
			entries[r.ID] = entry
			if c.hidden(r) {
				delete(entries, r.ID) // the model does not know what it says
			}
		}
	}
	all := c.at(next).DetailsWith(next.spec, entries)
	for id, entry := range all {
		if c.best.details[id] != entry {
			c.used++
		}
	}
	return all
}

// detailsInQuestion returns the details of the best revision that the model may see.
func (r *runner) detailsInQuestion() []detail {
	seen := []detail{}
	counting := r.at(r.best).CarefulDetails(r.best.spec)
	for _, one := range r.best.spec.Requirements {
		if entry, ok := counting[one.ID]; ok && !r.hidden(one) {
			seen = append(seen, detail{one.ID, entry.Statement, entry.Reason})
		}
	}
	return seen
}
