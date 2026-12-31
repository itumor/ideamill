package plan

import (
	"strings"
	"testing"
)

func TestSizesMoveWithThePlan(t *testing.T) {
	p := specPlan("a", "b")
	key := p.Tickets[0].Key
	spec := Complete(p, Spec{Sizes: map[string]string{key: SizeLarge, "gone": SizeSmall}})
	changed := specPlan("a", "c")
	moved := MoveSpec(changed, spec)
	if len(moved.Sizes) != 1 || moved.Sizes[key] != SizeLarge {
		t.Errorf("the sizes are %v", moved.Sizes)
	}
	moved.Sizes[key] = SizeSmall
	if spec.Sizes[key] != SizeLarge || len(spec.Sizes) != 2 {
		t.Errorf("the old specification changed: %v", spec.Sizes)
	}

	next := Spec{Requirements: spec.Requirements, Sizes: map[string]string{key: "huge"}}
	replaced, err := ReplaceSpec(p, spec, next, nil)
	if err != nil || len(replaced.Sizes) != 0 || next.Sizes[key] != "huge" {
		t.Errorf("got %v from %v, %v", replaced.Sizes, next.Sizes, err)
	}
	next.Sizes[key] = SizeMedium
	if replaced, err = ReplaceSpec(p, spec, next, nil); err != nil || replaced.Sizes[key] != SizeMedium {
		t.Errorf("got %v, %v", replaced.Sizes, err)
	}
}

func TestSpecWithoutSizesKeepsItsHash(t *testing.T) {
	// sha256sum of {"last":1,"requirements":[]}
	const want = "4480b6319d91c545cf042fa61c266c0637f309feac2d1323e274b918031b246d"
	spec := Spec{Last: 1}
	if got := HashSpec(spec); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	spec.Sizes = map[string]string{}
	if got := HashSpec(spec); got != want || strings.Contains(encoded(t, spec), "sizes") {
		t.Errorf("no sizes leave a trace: %s", got)
	}
	spec.Sizes["a"] = SizeLarge
	if HashSpec(spec) == want {
		t.Error("a size does not change the hash")
	}
}

func TestRequirementsOfATicket(t *testing.T) {
	p := specPlan("a")
	spec := Complete(p, Spec{})
	if got := spec.RequirementsOf(p.Tickets[0].Key); len(got) != 1 || got[0].ID != "R1" {
		t.Errorf("got %+v", got)
	}
	if got := spec.RequirementsOf("other"); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}
