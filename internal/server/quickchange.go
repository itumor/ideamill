package server

import (
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// goOnInChat keeps what the chat shows before the next message replaces it, and notes what the message has to change. The first
// message of a session without a plan leaves nothing to keep.
func goOnInChat(v *session.Session, text string) {
	run, ran := v.LatestQuick()
	if !ran && v.Plan == nil {
		return
	}
	next := session.QuickChange{State: run.State, Reason: run.Reason, Instructions: []string{text}, Points: v.Brief.OpenPoints(), Scope: map[string]string{}}
	if ran {
		next.Text = lastQuickText(v)
	}
	if run.State == session.QuickRunning { // the end of the program cut it off
		next.State, next.Reason = session.QuickStopped, quickCutOff
	}
	if v.Plan != nil {
		before := withLists(*v.Plan)
		next.Plan = &before
		if run.State == session.QuickReady {
			next.Card = cardOf(v)
		}
	}
	for id, entry := range v.Statements {
		if entry.Kind == session.KindInScope && !entry.Gone {
			next.Scope[id] = entry.Text
		}
	}
	if old, ok := v.LatestQuickChange(); ok && old.Plan != nil && !old.Applied {
		waiting := old.Instructions
		if in, _ := v.LatestQuickInput(); !answeredAlready(v, in) && len(waiting) > 0 {
			waiting = waiting[:len(waiting)-1] // the interview does not know it either, so it is as if it was never sent
		}
		next.Instructions = append(slices.Clone(waiting), text)
		for _, point := range old.Points {
			if !hasText(next.Points, point) {
				next.Points = append(next.Points, point)
			}
		}
		maps.Copy(next.Scope, old.Scope) // the tickets still have these words
	}
	v.AddQuickChange(next)
}

// lastQuickText returns what the person typed for the newest run. Older versions kept it in other places.
func lastQuickText(v *session.Session) string {
	for _, text := range v.QuickText {
		return text
	}
	if in, _ := v.LatestQuickInput(); in.Text != "" {
		return in.Text
	}
	if i := slices.IndexFunc(v.Messages, func(m session.Message) bool { return m.Role == "person" }); i >= 0 {
		return v.Messages[i].Text
	}
	return ""
}

// cardOf returns what the card of the present plan shows beside the plan.
func cardOf(v *session.Session) *session.QuickCard {
	report := reportOn(v)
	card := &session.QuickCard{
		Repo: v.Repo, Stage: v.Stage, Waves: report.Waves, Results: map[string]string{},
		Assumptions: append([]string{}, v.Brief.Assumptions...), Risks: append([]string{}, v.Brief.Risks...),
		Issues: map[string]session.Issue{}, Doubles: map[string]session.Double{},
	}
	for _, score := range report.Scores {
		card.Results[score.Key] = score.Result.Result
	}
	maps.Copy(card.Issues, v.Issues)
	maps.Copy(card.Doubles, v.Doubles)
	return card
}

// changesPlan reports whether the newest run changes the plan in place of making one.
func changesPlan(v *session.Session) bool {
	change, ok := v.LatestQuickChange()
	return ok && change.Plan != nil && v.Plan != nil
}

// quickPlan is the plan of a run: a new one, or the one of the session with what the person wrote. A change that was stored
// before the run was cut off is not made again.
func (s *Server) quickPlan(ctx context.Context, id string) (*session.Session, error) {
	_, sess, err := s.openSession(id)
	if err != nil {
		return nil, err
	}
	if !changesPlan(sess) {
		return s.planStep(ctx, id)
	}
	if change, _ := sess.LatestQuickChange(); change.Applied {
		return sess, nil
	}
	return s.changeStep(ctx, id)
}

// changeStep lets the model change the plan by the newest message and takes all changes over by the rules of takeOver, in one
// write with the note that they were applied. The model works outside of the lock of the Store, so a plan that a person
// saved meanwhile wins. The caller holds the lock of startRound.
func (s *Server) changeStep(caller context.Context, id string) (*session.Session, error) {
	store, sess, err := s.openSession(id)
	if err != nil {
		return nil, err
	}
	if s.provider == nil {
		return nil, errNoProvider
	}
	before := planHash(sess)
	change, _ := sess.LatestQuickChange()
	base := withScope(*sess.Plan, sess, change.Scope)
	sess.Plan = &base // only for the model
	changes, leftOut, err := s.askChanges(caller, sess, strings.Join(change.Instructions, "\n\n"))
	if err != nil {
		return nil, err
	}
	sess, err = storeStep(caller, store, id, func(v *session.Session) error {
		if planHash(v) != before {
			return errPlanChanged
		}
		if err := applyChanges(v, base, changes); err != nil {
			return err
		}
		setPlan(v, withoutSettled(*v.Plan, v.Brief.OpenPoints(), change.Points))
		change.Applied = true
		for _, one := range leftOut {
			change.LeftOut = append(change.LeftOut, session.QuickWish{Wish: one.Wish, Why: one.Why})
		}
		v.SetQuickChange(change)
		v.NoteChangedTickets()
		return nil
	})
	if errors.Is(err, errUnfit) {
		return nil, &stepError{http.StatusUnprocessableEntity, "Go on to ask for the changes again: these do not fit the plan.", err}
	}
	return sess, err
}

// withScope returns p with the words that the scope has now. The interview changes the brief before the plan, and a ticket that
// still covers an item with its old words, or one that is gone, would be an error of the plan that the person did not make.
// was has the texts that the tickets were written for, by the number of the statement.
func withScope(p plan.Plan, v *session.Session, was map[string]string) plan.Plan {
	now := map[string]string{} // old text -> new text, empty if the item is gone
	for id, text := range was {
		now[text] = sameIn(v.Brief.InScope, text)
		if now[text] != "" {
			continue
		}
		if entry := v.Statements[id]; !entry.Gone && entry.Kind == session.KindInScope {
			now[text] = sameIn(v.Brief.InScope, entry.Text)
		}
	}
	p = withLists(p)
	for i := range p.Tickets {
		covers := []string{}
		for _, item := range p.Tickets[i].Covers {
			if text, moved := now[item]; moved {
				item = text
			}
			if item != "" && !slices.Contains(covers, item) {
				covers = append(covers, item)
			}
		}
		p.Tickets[i].Covers = covers
	}
	return p
}

// withoutSettled returns p without the open points that the brief had before and does not have any more. That is also so
// in a ticket that the person edited by hand, because their own words settled the point.
func withoutSettled(p plan.Plan, open, before []string) plan.Plan {
	p = withLists(p)
	for i := range p.Tickets {
		p.Tickets[i].Open = slices.DeleteFunc(slices.Clone(p.Tickets[i].Open), func(point string) bool {
			return hasText(before, point) && !hasText(open, point)
		})
	}
	return p
}

func hasText(list []string, text string) bool { return sameIn(list, text) != "" }

// sameIn returns the entry of list with that text as it stands there, or "". Blank ones count for nothing.
func sameIn(list []string, text string) string {
	i := slices.IndexFunc(list, func(one string) bool { return strings.TrimSpace(one) != "" && session.SameText(one, text) })
	if i < 0 {
		return ""
	}
	return list[i]
}
