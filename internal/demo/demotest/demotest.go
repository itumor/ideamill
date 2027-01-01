// Package demotest walks with HTTP calls the way that a person goes in the page, for the tests of other packages.
package demotest

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"testing"

	"github.com/itumor/ideamill/internal/demo"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
)

// Walker is a person at the page of one session.
type Walker struct {
	T    testing.TB
	Ctx  context.Context
	Base string // address of the page
	ID   string // of the session
}

// Get reads a path below the address of the page.
func (w *Walker) Get(path string, result any) {
	w.T.Helper()
	w.send(http.MethodGet, path, "", nil, result)
}

// Post sends body as JSON. It ends the test if the answer is an error.
func (w *Walker) Post(path string, body, result any) {
	w.T.Helper()
	data, err := json.Marshal(body)
	if err != nil {
		w.T.Fatal(err)
	}
	w.send(http.MethodPost, path, "application/json", bytes.NewReader(data), result)
}

// Upload sends a body that is no JSON.
func (w *Walker) Upload(path, contentType string, body io.Reader, result any) {
	w.T.Helper()
	w.send(http.MethodPost, path, contentType, body, result)
}

func (w *Walker) send(method, path, contentType string, body io.Reader, result any) {
	w.T.Helper()
	status, answer := w.Try(method, path, contentType, body)
	if status < 200 || status > 299 {
		w.T.Fatalf("%s %s: status %d: %s", method, path, status, answer)
	}
	if result == nil {
		return
	}
	if err := json.Unmarshal(answer, result); err != nil {
		w.T.Fatalf("%s %s: %v: %s", method, path, err, answer)
	}
}

// Try returns the status and the body, also of an error.
func (w *Walker) Try(method, path, contentType string, body io.Reader) (int, []byte) {
	w.T.Helper()
	req, err := http.NewRequestWithContext(w.Ctx, method, w.Base+path, body)
	if err != nil {
		w.T.Fatal(err)
	}
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		w.T.Fatal(err)
	}
	defer res.Body.Close()
	answer, err := io.ReadAll(res.Body)
	if err != nil {
		w.T.Fatalf("%s %s: %v", method, path, err)
	}
	return res.StatusCode, answer
}

func (w *Walker) path(below string) string { return "/api/sessions/" + w.ID + below }

// Session returns the session as it is stored now.
func (w *Walker) Session() *session.Session {
	w.T.Helper()
	sess := new(session.Session)
	w.Get(w.path(""), sess)
	return sess
}

// Say sends a message and returns the session with the answer.
func (w *Walker) Say(text string) *session.Session {
	w.T.Helper()
	sess := new(session.Session)
	w.Post(w.path("/messages"), map[string]string{"text": text}, sess)
	return sess
}

// Hashes are those of the plan and of its specification.
type Hashes struct {
	Plan string `json:"plan_sha256"`
	Spec string `json:"spec_sha256"`
}

// PlanToRelease makes the plan and its specification, approves both, publishes and releases every ticket. The session
// must have a finished brief and the repo demo.Repo.
func (w *Walker) PlanToRelease() (tracker.Result, tracker.ReleaseResult) {
	w.T.Helper()
	w.Post(w.path("/plan"), struct{}{}, nil)
	var hashes Hashes
	w.Get(w.path("/readiness"), &hashes)
	plan := map[string]string{"plan_sha256": hashes.Plan}

	// The steps of web/writespec.mjs. The idea has no assumption, so there is nothing to compare with the code.
	w.Post(w.path("/evidence"), map[string]string{"repo": demo.Repo}, nil)
	for _, step := range []string{"/spec", "/design"} {
		var written struct{ Failed string }
		w.Post(w.path(step), plan, &written)
		if written.Failed != "" {
			w.T.Fatalf("%s: %s", step, written.Failed)
		}
	}
	w.Post(w.path("/review"), plan, nil)

	w.Get(w.path("/readiness"), &hashes)
	w.Post(w.path("/approve"), hashes, nil)

	var published struct {
		tracker.Result
		Warning string
	}
	w.Post(w.path("/publish"), map[string]any{"dry_run": false, "plan_sha256": hashes.Plan, "repo": demo.Repo}, &published)
	if published.Warning != "" {
		w.T.Errorf("the specification is not ready: %s", published.Warning)
	}

	var keys []string
	for _, t := range w.Session().Plan.Tickets {
		keys = append(keys, t.Key)
	}
	var released tracker.ReleaseResult
	w.Post(w.path("/release"), map[string]any{"plan_sha256": hashes.Plan, "repo": demo.Repo, "keys": keys}, &released)
	return published.Result, released
}

// Listen returns the address in the line "Ideamill is ready: ADDRESS" of what a program prints, and everything before
// it. What comes after it is read and dropped, so that the program never waits.
func Listen(t testing.TB, out io.Reader) (address, before string) {
	t.Helper()
	const ready = "Ideamill is ready: "
	var line, all bytes.Buffer
	one := make([]byte, 1)
	for {
		if _, err := io.ReadFull(out, one); err != nil {
			t.Fatalf("no address, only %q: %v", all.String(), err)
		}
		if one[0] != '\n' {
			line.WriteByte(one[0])
			continue
		}
		if rest, ok := bytes.CutPrefix(line.Bytes(), []byte(ready)); ok {
			go io.Copy(io.Discard, out) // ends when the program closes its output
			return string(rest), all.String()
		}
		all.WriteString(line.String() + "\n")
		line.Reset()
	}
}
