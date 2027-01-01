// Package demo has what the command "ideamill demo" and the test of the whole way share: a GitHub that lives in memory,
// the recorded answers of a model, and a session that is ready for its first answer. It sends nothing to the internet.
package demo

import (
	"context"
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker/github"
)

const (
	// Repo is the only repo of the GitHub in memory.
	Repo = "demo/garden"
	// Title is the name of the prepared session.
	Title = "Nobody forgets the office plants"
	// Notice says to a person what this is.
	Notice = "This is a demo: the answers of the model are recorded, and the GitHub lives only in the memory of this program. Nothing goes to the internet."
)

// Idea is what the person says first. Every quote in the recorded answers stands in it, so the answers fit whatever
// the person says later.
//
//go:embed idea.txt
var Idea string

// The answers stand in the order of the buttons: the idea, the answer to the question, the plan (outline, the tickets of
// both epics, the look at the whole), and the steps of web/writespec.mjs (choose files, evidence, the requirements of both
// epics, design, review). The idea has no assumption, so that step asks nothing. The last ones are more reviews.
//
//go:embed answers.json
var answers []byte

// answersToIdea is how many of the answers belong to the first message.
const answersToIdea = 1

// WriteAnswers writes the recorded answers as a file for the model fake.
func WriteAnswers(path string) error {
	return writeAnswers(path, 0)
}

func writeAnswers(path string, from int) error {
	var all []json.RawMessage
	if err := json.Unmarshal(answers, &all); err != nil {
		return fmt.Errorf("read the recorded answers: %w", err)
	}
	data, err := json.Marshal(all[from:])
	if err != nil {
		return fmt.Errorf("encode the recorded answers: %w", err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("write the recorded answers: %w", err)
	}
	return nil
}

// Prepared is what the server needs to go on with the demo.
type Prepared struct {
	Data    string // the folder of the sessions
	Model   string // the file with the answers that are left
	Session string // id of the prepared session
}

// Prepare stores a session in a folder below dir that has the idea, the brief and one open question, and knows the repo
// of the GitHub at the address. It makes the session with the first recorded answer, as the server does.
func Prepare(ctx context.Context, dir, gitHub string) (Prepared, error) {
	fail := func(err error) (Prepared, error) { return Prepared{}, fmt.Errorf("prepare the demo: %w", err) }

	made := Prepared{Data: filepath.Join(dir, "data"), Model: filepath.Join(dir, "answers.json")}
	first := filepath.Join(dir, "first.json")
	if err := writeAnswers(first, 0); err != nil {
		return fail(err)
	}
	if err := writeAnswers(made.Model, answersToIdea); err != nil {
		return fail(err)
	}
	model, err := llm.NewFake(first)
	if err != nil {
		return fail(err)
	}
	reader, err := github.NewReader("", github.WithBaseURL(gitHub))
	if err != nil {
		return fail(err)
	}
	content, err := reader.Read(ctx, Repo)
	if err != nil {
		return fail(err)
	}
	if err := os.MkdirAll(made.Data, 0o700); err != nil {
		return fail(err)
	}
	store, err := session.NewStore(made.Data)
	if err != nil {
		return fail(err)
	}
	sess, err := store.Create(Title, "guided", Repo)
	if err != nil {
		return fail(err)
	}
	sess.Repos[Repo] = content
	round, err := interview.Round(ctx, model, sess, strings.TrimSpace(Idea))
	if err != nil {
		return fail(err)
	}
	_, err = store.Update(sess.ID, func(v *session.Session) error {
		content.Facts = round.Facts
		v.Repos[Repo] = content
		v.Messages, v.Questions, v.Brief = round.Messages, round.Questions, round.Brief
		v.NumberStatements(0, round.Replaced)
		v.Quotes, v.Proposal = round.Quotes, round.Proposal
		return nil
	})
	if err != nil {
		return fail(err)
	}
	made.Session = sess.ID
	return made, nil
}
