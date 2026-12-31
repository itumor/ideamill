package plan

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strings"
	"testing"
)

// risky has one ticket for each risk.
func risky(risks ...string) Plan {
	p := Plan{Epics: []Epic{{Key: "water"}}}
	for i, risk := range risks {
		p.Tickets = append(p.Tickets, Ticket{Key: string(rune('a' + i)), Epic: "water", Risk: risk})
	}
	return p
}

// about has a part for each topic.
func about(topics ...string) *Design {
	d := &Design{}
	for _, topic := range topics {
		d.Parts = append(d.Parts, DesignPart{Topic: topic, Text: "It works."})
	}
	return d
}

func wantProblem(t *testing.T, problems []Problem, words string) {
	t.Helper()
	if !slices.ContainsFunc(problems, func(p Problem) bool { return p.Key == DesignKey && strings.Contains(p.Text, words) }) {
		t.Errorf("no problem has %q: %v", words, problems)
	}
}

func TestTwoLowRiskTicketsNeedOnlySmallTopics(t *testing.T) {
	p := risky("low", "low")
	if problems := CheckDesign(p, Spec{Design: about(TopicCurrentState, TopicArchitecture)}); len(problems) != 0 {
		t.Errorf("a small design has the problems %v", problems)
	}
	problems := CheckDesign(p, Spec{Design: &Design{}})
	if len(problems) != 2 {
		t.Errorf("an empty design has the problems %v, want one for each topic of small", problems)
	}
	wantProblem(t, problems, "current state")
	wantProblem(t, problems, "proposed architecture")
}

func TestDepthOf(t *testing.T) {
	kind := func(kind string) Spec { return Spec{Requirements: []Requirement{{ID: "R1", Kind: kind}}} }
	for _, tt := range []struct {
		name  string
		risks []string
		spec  Spec
		want  string
		needs int
	}{
		{"three low", []string{"low", "low", "low"}, kind("functional"), DepthSmall, 2},
		{"four low", []string{"low", "low", "low", "low"}, Spec{}, DepthNormal, 6},
		{"one medium", []string{"medium"}, Spec{}, DepthNormal, 6},
		{"an unknown risk is not low", []string{""}, Spec{}, DepthNormal, 6},
		{"one high", []string{"low", "high"}, Spec{}, DepthDeep, 12},
		{"security", []string{"low"}, kind("security"), DepthDeep, 12},
		{"privacy", []string{"low"}, kind("privacy"), DepthDeep, 12},
		{"operation", []string{"low"}, kind("operation"), DepthDeep, 12},
	} {
		got := DepthOf(risky(tt.risks...), tt.spec)
		if got != tt.want || len(TopicsOf(got)) != tt.needs {
			t.Errorf("%s: %s with %d topics, want %s with %d", tt.name, got, len(TopicsOf(got)), tt.want, tt.needs)
		}
	}
}

func TestCheckDesignRules(t *testing.T) {
	for words, edit := range map[string]func(d *Design){
		`"magic" does not exist`:            func(d *Design) { d.Parts[1].Topic = "magic" },
		`"current state" twice`:             func(d *Design) { d.Parts = append(d.Parts, d.Parts[0]) },
		"has no text":                       func(d *Design) { d.Parts[0].Text = " " },
		"the reason is missing":             func(d *Design) { d.NotNeeded = []DesignSkip{{Topic: TopicRollback}} },
		"applies to every plan":             func(d *Design) { d.NotNeeded = []DesignSkip{{Topic: TopicArchitecture, Why: "Small"}} },
		"does not say what was decided":     func(d *Design) { d.Decisions[0].What = "" },
		"has no reason":                     func(d *Design) { d.Decisions[0].Why = "" },
		"names no alternative":              func(d *Design) { d.Decisions[0].Alternatives = []string{" "} },
		"names itself as an alternative":    func(d *Design) { d.Decisions[0].Alternatives = []string{"a  FILE"} },
		`says nothing about "current state`: func(d *Design) { d.Parts = d.Parts[1:] },
	} {
		d := about(TopicCurrentState, TopicArchitecture)
		d.Decisions = []DesignDecision{{What: "A file", Why: "It is enough", Alternatives: []string{"A database"}}}
		if problems := CheckSpec(risky(), Spec{Design: d}); len(problems) != 0 {
			t.Fatalf("the good design has the problems %v", problems)
		}
		edit(d)
		wantProblem(t, CheckSpec(risky(), Spec{Design: d}), words)
	}
}

func TestSpecWithoutDesignKeepsItsHash(t *testing.T) {
	// What an older version wrote, so what an approval was given for.
	sum := sha256.Sum256([]byte(`{"last":3,"requirements":[]}`))
	s := Spec{Last: 3}
	if got := HashSpec(s); got != hex.EncodeToString(sum[:]) {
		t.Errorf("the hash is %s", got)
	}
	s.Design = &Design{}
	with := HashSpec(s)
	if with == hex.EncodeToString(sum[:]) {
		t.Error("a design does not change the hash")
	}
	s.Design = &Design{Parts: []DesignPart{}, NotNeeded: []DesignSkip{}}
	if HashSpec(s) != with {
		t.Error("a missing list changes the hash")
	}
	s.Design = about(TopicArchitecture)
	if HashSpec(s) == with {
		t.Error("a changed design keeps the hash")
	}
}

func TestDesignFollowsThePlan(t *testing.T) {
	old := Spec{Design: about(TopicCurrentState, TopicArchitecture)}
	old.Design.Depth = "wrong"
	replaced, err := ReplaceSpec(risky("low"), Spec{}, old, nil)
	if err != nil || replaced.Design == nil || replaced.Design.Depth != DepthSmall {
		t.Fatalf("replaced: %+v, %v", replaced.Design, err)
	}
	moved := MoveSpec(risky("high"), replaced)
	if moved.Design == nil || moved.Design.Depth != DepthDeep || len(moved.Design.Parts) != 2 {
		t.Fatalf("moved: %+v", moved.Design)
	}
	wantProblem(t, CheckSpec(risky("high"), moved), "rollback")
	moved.Design.Parts[0].Text = "Something else"
	if replaced.Design.Parts[0].Text != "It works." || old.Design.Depth != "wrong" {
		t.Error("the copies share something")
	}
}
