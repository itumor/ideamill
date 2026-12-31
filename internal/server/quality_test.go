package server

import (
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/itumor/ideamill/internal/quality"
	"github.com/itumor/ideamill/internal/session"
)

func TestQualityCall(t *testing.T) {
	s := sessionServer(t)
	path := func(id string) string { return "/api/sessions/" + id + "/quality" }
	wantError(t, call(s, "GET", path("0123456789abcdef"), ""), http.StatusNotFound)
	wantError(t, call(s, "GET", path(scoped(t, s)), ""), http.StatusNotFound) // no plan
	id, _ := planned(t, s)
	wantError(t, call(s, "GET", path(id), ""), http.StatusNotFound) // no specification

	id, stored := specified(t, s)
	before := read(t, s, id)
	got := answer[qualityReport](t, call(s, "GET", path(id), ""), http.StatusOK)
	if got.Hash != stored.Hash || got.SpecHash != stored.SpecHash {
		t.Errorf("hashes %q and %q, want %q and %q", got.Hash, got.SpecHash, stored.Hash, stored.SpecHash)
	}
	lost := 0
	for _, f := range got.Findings {
		lost += f.Lost
	}
	if got.Threshold != 90 || got.Score >= 90 || lost != 100-got.Score || len(got.Categories) != 8 || len(got.Findings) == 0 || got.Findings[0].Severity != quality.Blocker {
		t.Errorf("answer %+v", got)
	}
	if after := read(t, s, id); !after.Updated.Equal(before.Updated) || after.Stage != before.Stage {
		t.Error("the call changed the session")
	}

	// It is about the saved session at each call.
	change(t, s, id, func(v *session.Session) { v.Repo = "" })
	for _, c := range answer[qualityReport](t, call(s, "GET", path(id), ""), http.StatusOK).Categories {
		if c.Counted != (c.Name != quality.Repository) {
			t.Errorf("without a repo: %+v", c)
		}
	}
}

func TestQualityUsesTheRubricOfTheSettings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "rubric.json")
	if err := os.WriteFile(file, []byte(`{"threshold": 12, "points": {"tasks": 100}, "deductions": {"blocker": "all", "major": 4, "minor": 1}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newServer(Config{Listen: testListen, Data: t.TempDir(), Rubric: file}, &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1), Port: 8480})
	id, _ := specified(t, s)
	if got := answer[qualityReport](t, call(s, "GET", "/api/sessions/"+id+"/quality", ""), http.StatusOK); got.Threshold != 12 {
		t.Errorf("threshold %d, want the one of the file", got.Threshold)
	}
}
