package plan

import (
	"fmt"
	"slices"
	"strings"
)

// Depths of a design. DepthOf chooses one of them.
const (
	DepthSmall  = "small"
	DepthNormal = "normal"
	DepthDeep   = "deep"
)

// Topics of a design.
const (
	TopicCurrentState  = "current_state"
	TopicArchitecture  = "proposed_architecture"
	TopicComponents    = "components"
	TopicContracts     = "contracts"
	TopicData          = "data_and_states"
	TopicSecurity      = "security_and_privacy"
	TopicFailures      = "failures"
	TopicPerformance   = "performance_and_reliability"
	TopicCompatibility = "compatibility"
	TopicMigration     = "migration"
	TopicRollback      = "rollback"
	TopicObservability = "observability"
)

// DesignKey is the key of a problem of the design. No ticket can have it, because it has a capital letter.
const DesignKey = "Design"

// maxSmallTickets is how many tickets a plan with a small design can have.
const maxSmallTickets = 3

// Design is the technical design of a plan.
type Design struct {
	Depth     string           `json:"depth"` // small, normal, deep; Go chooses it
	Parts     []DesignPart     `json:"parts"`
	Decisions []DesignDecision `json:"decisions"`
	NotNeeded []DesignSkip     `json:"not_needed"`
}

// DesignPart is what the design says about one topic.
type DesignPart struct {
	Topic    string   `json:"topic"`
	Text     string   `json:"text"`
	Evidence []string `json:"evidence"` // E1 and so on, of the code that the design was written with
}

// DesignDecision is a technical decision with its reason.
type DesignDecision struct {
	What         string   `json:"what"`
	Why          string   `json:"why"`
	Alternatives []string `json:"alternatives"` // what was not taken, at least one
	Evidence     []string `json:"evidence"`
}

// DesignSkip is a topic that does not apply to the plan.
type DesignSkip struct {
	Topic string `json:"topic"`
	Why   string `json:"why"`
}

// DepthOf returns the depth that the design of the plan needs: deep for a ticket of high risk or a requirement about
// security, privacy or operation, small for at most 3 tickets that all have a low risk, and otherwise normal.
func DepthOf(plan Plan, spec Spec) string {
	small := len(plan.Tickets) <= maxSmallTickets
	for _, t := range plan.Tickets {
		if t.Risk == "high" {
			return DepthDeep
		}
		small = small && t.Risk == "low"
	}
	for _, r := range spec.Requirements {
		if r.Kind == "security" || r.Kind == "privacy" || r.Kind == "operation" {
			return DepthDeep
		}
	}
	if small {
		return DepthSmall
	}
	return DepthNormal
}

// AllTopics returns every topic, in the order in which a design is read.
func AllTopics() []string {
	return []string{
		TopicCurrentState, TopicArchitecture, TopicComponents, TopicContracts, TopicData, TopicSecurity,
		TopicFailures, TopicPerformance, TopicCompatibility, TopicMigration, TopicRollback, TopicObservability,
	}
}

// TopicsOf returns the topics that a design of this depth needs, in the order of AllTopics.
func TopicsOf(depth string) []string {
	switch depth {
	case DepthSmall:
		return []string{TopicCurrentState, TopicArchitecture}
	case DepthNormal:
		return []string{TopicCurrentState, TopicArchitecture, TopicComponents, TopicContracts, TopicFailures, TopicCompatibility}
	default:
		return AllTopics()
	}
}

// TopicName returns the topic as people write it: "data and states".
func TopicName(topic string) string { return strings.ReplaceAll(topic, "_", " ") }

// CheckDesign returns what the design of the specification lacks for the depth that DepthOf chooses. A specification
// without a design has no such problem. CheckSpec returns these problems too.
func CheckDesign(plan Plan, spec Spec) []Problem {
	if spec.Design == nil {
		return nil
	}
	d := *spec.Design
	var problems []Problem
	add := func(format string, args ...any) {
		problems = append(problems, Problem{Key: DesignKey, Text: fmt.Sprintf(format, args...)})
	}

	all := AllTopics()
	treated := map[string]bool{}
	take := func(topic string) {
		if !slices.Contains(all, topic) {
			add("the topic %q does not exist", topic)
		} else if treated[topic] {
			add("the design treats the topic %q twice", TopicName(topic))
		}
		treated[topic] = true
	}
	for _, part := range d.Parts {
		take(part.Topic)
		if strings.TrimSpace(part.Text) == "" {
			add("the part about %q has no text", TopicName(part.Topic))
		}
	}
	for _, skip := range d.NotNeeded {
		take(skip.Topic)
		if skip.Topic == TopicCurrentState || skip.Topic == TopicArchitecture {
			add("the topic %q applies to every plan, so it needs a text", TopicName(skip.Topic))
		} else if strings.TrimSpace(skip.Why) == "" {
			add("the topic %q does not apply, but the reason is missing", TopicName(skip.Topic))
		}
	}
	depth := DepthOf(plan, spec)
	for _, topic := range TopicsOf(depth) {
		if !treated[topic] {
			add("the design is %s and says nothing about %q", depth, TopicName(topic))
		}
	}

	for i, one := range d.Decisions {
		if strings.TrimSpace(one.What) == "" {
			add("decision %d does not say what was decided", i+1)
		}
		if strings.TrimSpace(one.Why) == "" {
			add("decision %d (%q) has no reason", i+1, one.What)
		}
		if countFilled(one.Alternatives) == 0 {
			add("decision %d (%q) names no alternative that was not taken", i+1, one.What)
		}
		for _, other := range one.Alternatives {
			if oneLine(other) != "" && strings.EqualFold(oneLine(other), oneLine(one.What)) {
				add("decision %d (%q) names itself as an alternative", i+1, one.What)
			}
		}
	}
	return problems
}

// CheckDesignEvidence returns the problems of what a design rests on. known has the numbers of the evidence that the
// design was written with. If there is some, the current state needs it.
func CheckDesignEvidence(d Design, known []string) []Problem {
	var problems []Problem
	add := func(format string, args ...any) {
		problems = append(problems, Problem{Key: DesignKey, Text: fmt.Sprintf(format, args...)})
	}
	check := func(where string, evidence []string) {
		for _, id := range evidence {
			if !slices.Contains(known, id) {
				add("%s names the evidence %q, which does not exist", where, id)
			}
		}
	}
	for _, part := range d.Parts {
		check(fmt.Sprintf("the part about %q", TopicName(part.Topic)), part.Evidence)
		if part.Topic == TopicCurrentState && len(part.Evidence) == 0 && len(known) > 0 {
			add("the part about %q names no evidence for what it says about the code", TopicName(part.Topic))
		}
	}
	for i, one := range d.Decisions {
		check(fmt.Sprintf("decision %d (%q)", i+1, one.What), one.Evidence)
	}
	return problems
}

// settle returns a copy of the specification, as copySpec does, whose design has the depth that the plan needs now.
func settle(plan Plan, spec Spec) Spec {
	spec = copySpec(spec)
	if spec.Design != nil {
		spec.Design.Depth = DepthOf(plan, spec)
	}
	return spec
}

// copyDesign shares nothing with the design that it gets, and has an empty list for each missing one.
func copyDesign(d *Design) *Design {
	if d == nil {
		return nil
	}
	c := *d
	c.Parts = append([]DesignPart{}, d.Parts...)
	for i := range c.Parts {
		c.Parts[i].Evidence = append([]string{}, c.Parts[i].Evidence...)
	}
	c.Decisions = append([]DesignDecision{}, d.Decisions...)
	for i := range c.Decisions {
		one := &c.Decisions[i]
		one.Alternatives = append([]string{}, one.Alternatives...)
		one.Evidence = append([]string{}, one.Evidence...)
	}
	c.NotNeeded = append([]DesignSkip{}, d.NotNeeded...)
	return &c
}
