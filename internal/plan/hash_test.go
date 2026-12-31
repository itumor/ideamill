package plan

import "testing"

func TestHash(t *testing.T) {
	p := Plan{Summary: "A plan", Milestones: []Milestone{{Key: "m1", Title: "First", Goal: "Go"}}}
	// sha256sum of
	// {"summary":"A plan","milestones":[{"key":"m1","title":"First","goal":"Go"}],"epics":null,"tickets":null}
	const want = "c427f308d9d86106dc92b8c4bc787b41ab7bc39b400821b1bba56411e70bc15f"
	if got := Hash(p); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
	p.Milestones[0].Goal = "Stop"
	if got := Hash(p); got == want {
		t.Error("a changed plan has the same hash")
	}
}
