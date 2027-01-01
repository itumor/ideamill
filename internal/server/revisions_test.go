package server

import (
	"net/http"
	"testing"

	"github.com/itumor/ideamill/internal/quality/compare"
	"github.com/itumor/ideamill/internal/session"
)

type revisionList struct {
	Revisions []revisionReport `json:"revisions"`
}

func TestRevisionsAfterOneImprovement(t *testing.T) {
	s, id, hash := perfectWith(t, func(s *Server, id string) []string {
		return []string{flaws(t, 4), betterText(t, s, id, better), flaws(t, 1)}
	})
	answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK)

	path := "/api/sessions/" + id + "/revisions"
	list := answer[revisionList](t, call(s, "GET", path, ""), http.StatusOK).Revisions
	if len(list) != 2 {
		t.Fatalf("%d revisions", len(list))
	}
	after, before := list[0], list[1] // the newest first
	if before.Score != 84 || after.Score != 96 || len(after.Categories) != 8 || !before.Time.Before(after.Time) {
		t.Errorf("from %d to %d points", before.Score, after.Score)
	}

	got := answer[compare.Difference](t, call(s, "GET", path+"?a="+before.Hash+"&b="+after.Hash, ""), http.StatusOK)
	if got.Before != 84 || got.After != 96 || got.Change != 12 {
		t.Errorf("points %+v", got)
	}
	if f := got.Findings; len(f.Gone) != 3 || len(f.New) != 0 || len(f.Still) != 1 {
		t.Errorf("findings %+v", f)
	}
	if r := got.Requirements; len(r.Changed) != 1 || r.Changed[0].ID != "R1" || r.Changed[0].After.Text != better || len(r.Added)+len(r.Removed) != 0 {
		t.Errorf("requirements %+v", r)
	}
	if v := read(t, s, id); len(v.Revisions) != 1 {
		t.Errorf("%d entries for one run", len(v.Revisions))
	}

	for _, query := range []string{"?a=" + before.Hash, "?b=" + after.Hash, "?a=&b="} {
		wantError(t, call(s, "GET", path+query, ""), http.StatusBadRequest)
	}
	wantError(t, call(s, "GET", path+"?a="+before.Hash+"&b=abc", ""), http.StatusNotFound)
	wantError(t, call(s, "GET", "/api/sessions/"+unknownID+"/revisions", ""), http.StatusNotFound)
}

func TestRevisionsWithoutImprovement(t *testing.T) {
	s, id, hash := perfect(t, flaws(t, 1))
	path := "/api/sessions/" + id + "/revisions"
	change(t, s, id, func(v *session.Session) { v.Revisions["old"] = session.Revision{} }) // of an older version
	if list := answer[revisionList](t, call(s, "GET", path, ""), http.StatusOK).Revisions; list == nil || len(list) != 0 {
		t.Errorf("revisions %+v", list)
	}
	answer[improvedSpec](t, improveIt(s, id, hash), http.StatusOK) // good enough, so nothing changes
	if list := answer[revisionList](t, call(s, "GET", path, ""), http.StatusOK).Revisions; len(list) != 1 || list[0].Score != 96 {
		t.Errorf("revisions %+v", list)
	}
}
