package github

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func startReader(t *testing.T, h http.HandlerFunc) *Reader {
	t.Helper()
	t.Setenv(TokenVariable, "")
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	r, err := NewReaderFromEnv(WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestFindIssue(t *testing.T) {
	r := startReader(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/repos/" + testRepo + "/issues/1":
			io.WriteString(w, `{"id": 101, "number": 1}`)
		case "/repos/" + testRepo + "/issues/2":
			http.Redirect(w, r, "/repositories/5/issues/77", http.StatusMovedPermanently)
		case "/repositories/5/issues/77":
			io.WriteString(w, `{"id": 900, "number": 77}`)
		case "/repos/" + testRepo + "/issues/3":
			w.WriteHeader(http.StatusGone)
		case "/repos/" + testRepo + "/issues/4":
			w.WriteHeader(http.StatusNotFound)
		default:
			w.WriteHeader(http.StatusInternalServerError)
		}
	})
	for _, test := range []struct {
		name   string
		number int
		id     IssueID
		found  bool
		fails  bool
	}{
		{"there", 1, 101, true, false},
		{"with an unknown id", 1, 0, true, false},
		{"another issue with the number", 1, 102, false, false},
		{"moved", 2, 102, false, false},
		{"deleted", 3, 103, false, false},
		{"not found", 4, 104, false, false},
		{"GitHub has a problem", 5, 105, false, true},
	} {
		if _, found, err := r.FindIssue(t.Context(), testRepo, test.number, test.id); found != test.found || (err != nil) != test.fails {
			t.Errorf("%s: found %t, error %v", test.name, found, err)
		}
	}
}

func TestIssuesAndPulls(t *testing.T) {
	r := startReader(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/"+testRepo+"/issues" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.URL.Query().Get("state") != "all" {
			t.Error("closed issues are not asked for")
		}
		io.WriteString(w, `[{"id": 1, "number": 1}, {"id": 2, "number": 2, "pull_request": {"merged_at": "2026-01-03T00:00:00Z"}}]`)
	})
	got, err := r.IssuesAndPulls(t.Context(), testRepo)
	if err != nil || len(got) != 2 || got[1].PullRequest == nil || got[1].PullRequest.Merged == nil {
		t.Errorf("got %+v, %v", got, err)
	}
	if _, err := r.IssuesAndPulls(t.Context(), "octo/unknown"); !errors.Is(err, ErrNoRepo) {
		t.Errorf("an unknown repo: %v", err)
	}
}

func TestTimelineNamesWhoAndWhat(t *testing.T) {
	r := startReader(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"event": "labeled", "actor": {"id": 7, "type": "Bot"}, "label": {"name": "factory"}},
			{"event": "commented", "actor": null, "body": "Stopped"}]`)
	})
	got, err := r.Timeline(t.Context(), testRepo, 1)
	if err != nil || len(got) != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got[0].Actor.ID != 7 || got[0].Actor.Type != "Bot" || got[0].Label.Name != "factory" || got[1].Actor.ID != 0 || got[1].Body != "Stopped" {
		t.Errorf("got %+v", got)
	}
}
