package github

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

const newRepoAnswer = `{"id":7,"full_name":"octo/demo","description":null,"default_branch":"main","private":true}`

func TestCreateRepoForUserAndOrganisation(t *testing.T) {
	for organisation, want := range map[bool]string{false: "POST /user/repos", true: "POST /orgs/octo/repos"} {
		c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
			if got := r.Method + " " + r.RequestURI; got != want {
				t.Errorf("request %s, want %s", got, want)
			}
			w.WriteHeader(201)
			io.WriteString(w, newRepoAnswer)
		})
		got, err := c.CreateRepo(t.Context(), NewRepo{Owner: "octo", Name: "demo", Private: true, Organisation: organisation})
		if want := (Repo{ID: 7, Name: "octo/demo", DefaultBranch: "main", Private: true}); err != nil || got != want {
			t.Errorf("got %+v, %v", got, err)
		}
	}
}

func TestCreateRepoVisibilityAndLicence(t *testing.T) {
	for _, test := range []struct {
		private bool
		license string
		want    string
	}{
		{true, "", `{"name":"demo","description":"D","private":true,"auto_init":true}`},
		{false, "mit", `{"name":"demo","description":"D","private":false,"auto_init":true,"license_template":"mit"}`},
	} {
		c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
			if sent, _ := io.ReadAll(r.Body); string(sent) != test.want {
				t.Errorf("body %s, want %s", sent, test.want)
			}
			w.WriteHeader(201)
			io.WriteString(w, newRepoAnswer)
		})
		if _, err := c.CreateRepo(t.Context(), NewRepo{Owner: "octo", Name: "demo", Description: "D", Private: test.private, License: test.license}); err != nil {
			t.Error(err)
		}
	}
}

func TestCreateRepoErrors(t *testing.T) {
	const taken = `{"message":"Repository creation failed.","errors":[{"resource":"Repository","code":"custom","field":"name","message":"name already exists on this account"}]}`
	for _, test := range []struct {
		status          int
		answer          string
		exists, unknown bool
	}{
		{422, taken, true, false},
		{422, `{"message":"Public repos are not allowed"}`, false, false},
		{403, `{"message":"Forbidden"}`, false, false},
		{502, ``, false, true},
		{201, `{}`, false, true},
		{201, `{"id":7,"full_name":"octo/demo","default_branch":"main"}`, false, true}, // does not say who can read it
		{201, strings.Replace(newRepoAnswer, "octo/demo", "octo/other", 1), false, true},
	} {
		c, _ := start(t, answerWith(test.status, test.answer))
		_, err := c.CreateRepo(t.Context(), NewRepo{Owner: "octo", Name: "demo"})
		if err == nil || errors.Is(err, ErrRepoExists) != test.exists || errors.Is(err, ErrOutcomeUnknown) != test.unknown {
			t.Errorf("%d %s: got %v", test.status, test.answer, err)
		}
	}
	c, _ := start(t, func(_ http.ResponseWriter, r *http.Request) { t.Errorf("sent %s", r.RequestURI) })
	for _, name := range []string{"", "..", "a/b", "a b"} {
		if _, err := c.CreateRepo(t.Context(), NewRepo{Owner: "octo", Name: name}); err == nil {
			t.Errorf("name %q has no error", name)
		}
	}
}

func TestFindRepo(t *testing.T) {
	c, _ := start(t, answerWith(200, newRepoAnswer))
	if got, there, err := c.FindRepo(t.Context(), testRepo); err != nil || !there || got.ID != 7 {
		t.Errorf("got %+v, %v, %v", got, there, err)
	}
	c, _ = start(t, answerWith(404, `{}`))
	if _, there, err := c.FindRepo(t.Context(), testRepo); err != nil || there {
		t.Errorf("no repo: %v, %v", there, err)
	}
	c, _ = start(t, answerWith(500, `{}`))
	if _, there, err := c.FindRepo(t.Context(), testRepo); err == nil || there {
		t.Errorf("a problem of GitHub: %v, %v", there, err)
	}
}

// The files go on top of the first commit, and nothing is forced.
func TestCommitFiles(t *testing.T) {
	shaC, shaD := strings.Repeat("c", 40), strings.Repeat("d", 40)
	steps := []struct{ request, body, answer string }{
		{"GET /git/ref/heads/main", "", `{"object":{"sha":"` + shaA + `"}}`},
		{"GET /git/commits/" + shaA, "", `{"sha":"` + shaA + `","tree":{"sha":"` + shaB + `"},"parents":[]}`},
		{"POST /git/trees", `{"base_tree":"` + shaB + `","tree":[{"path":"README.md","mode":"100644","type":"blob","content":"text"}]}`, `{"sha":"` + shaC + `"}`},
		{"POST /git/commits", `{"message":"M","tree":"` + shaC + `","parents":["` + shaA + `"]}`, `{"sha":"` + shaD + `"}`},
		{"PATCH /git/refs/heads/main", `{"force":false,"sha":"` + shaD + `"}`, `{}`},
	}
	n := 0
	c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
		if n >= len(steps) {
			t.Errorf("one call too many: %s", r.RequestURI)
			return
		}
		step := steps[n]
		n++
		if got := r.Method + " " + strings.TrimPrefix(r.RequestURI, "/repos/"+testRepo); got != step.request {
			t.Errorf("request %s, want %s", got, step.request)
		}
		if sent, _ := io.ReadAll(r.Body); string(sent) != step.body {
			t.Errorf("body %s, want %s", sent, step.body)
		}
		io.WriteString(w, step.answer)
	})
	ctx := t.Context()
	tip, err := c.BranchTip(ctx, testRepo, "main")
	if err != nil {
		t.Fatal(err)
	}
	base, err := c.InitialTree(ctx, testRepo, tip)
	if err != nil {
		t.Fatal(err)
	}
	tree, err := c.CreateTree(ctx, testRepo, base, []NewFile{{"README.md", "text"}})
	if err != nil {
		t.Fatal(err)
	}
	commit, err := c.CreateCommit(ctx, testRepo, "M", tree, tip)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.AdvanceBranch(ctx, testRepo, "main", commit); err != nil || n != len(steps) {
		t.Errorf("%d calls, %v", n, err)
	}
}

func TestInitialTreeRefusesLaterCommit(t *testing.T) {
	c, _ := start(t, answerWith(200, `{"tree":{"sha":"`+shaB+`"},"parents":[{"sha":"`+shaA+`"}]}`))
	if _, err := c.InitialTree(t.Context(), testRepo, shaA); !errors.Is(err, ErrNotInitial) {
		t.Errorf("got %v", err)
	}
	c, _ = start(t, answerWith(200, `{"tree":{"sha":"`+shaB+`"}}`))
	if _, err := c.InitialTree(t.Context(), testRepo, shaA); err == nil {
		t.Error("an answer without parents has no error")
	}
}
