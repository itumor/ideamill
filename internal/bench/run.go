package bench

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/itumor/ideamill/internal/interview"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/openspec"
	"github.com/itumor/ideamill/internal/plan"
	makeplan "github.com/itumor/ideamill/internal/plan/make"
	"github.com/itumor/ideamill/internal/requirements"
	"github.com/itumor/ideamill/internal/session"
)

// caseTimeout is for the interview, the plan and the requirements of one case together.
const caseTimeout = 75 * time.Minute

// Run runs the cases one after the other. A nil provider means the recorded answers of each case. A case that fails
// is no error: its result says why and has no measures. Only the end of ctx stops the run.
func Run(ctx context.Context, cases []Case, provider llm.Provider) (Report, error) {
	report := Report{Cases: []Result{}}
	for _, c := range cases {
		result := runCase(ctx, c, provider)
		if err := ctx.Err(); err != nil {
			return Report{}, fmt.Errorf("run the case %s: %w", c.Name, err)
		}
		report.Cases = append(report.Cases, result)
	}
	return report, nil
}

func runCase(ctx context.Context, c Case, provider llm.Provider) Result {
	ctx, cancel := context.WithTimeout(ctx, caseTimeout)
	defer cancel()
	var answers *recorded
	if provider == nil {
		answers = &recorded{answers: c.Answers}
		provider = answers
	}
	counted := &counter{provider: provider}
	start := time.Now()
	made, err := produce(ctx, c, counted)
	took := time.Since(start).Milliseconds()
	if err == nil && answers != nil && len(answers.answers) > 0 {
		err = fmt.Errorf("%d recorded answers are left over: the answers do not belong to the questions any more", len(answers.answers))
	}
	if err != nil {
		result := newResult(c)
		result.Error = err.Error()
		return result
	}
	result := measure(c, made)
	result.Measures.ModelCalls = &counted.calls
	result.Measures.Millis = &took
	return result
}

// product is everything that Ideamill makes of a case.
type product struct {
	questions []session.Question // of all rounds
	plan      plan.Plan
	spec      plan.Spec
	files     []openspec.File // none if filesErr is set
	filesErr  error
}

// produce does what the server does with a session, without a store.
func produce(ctx context.Context, c Case, provider llm.Provider) (product, error) {
	var made product
	sess := &session.Session{ID: c.Name, Title: c.Name, Repo: c.Repo, Statements: map[string]session.Statement{}}
	if c.Content != nil {
		sess.Repos = map[string]session.RepoContent{c.Repo: *c.Content}
	}
	if c.Brief != nil {
		sess.Brief = *c.Brief
	}
	for i, text := range c.Messages {
		round, err := interview.Round(ctx, provider, sess, text)
		if err != nil {
			return product{}, fmt.Errorf("message %d: %w", i+1, err)
		}
		message := len(sess.Messages)
		sess.Messages = append(sess.Messages, round.Messages...)
		sess.Questions = round.Questions
		sess.Brief = round.Brief
		sess.NumberStatements(message, round.Replaced)
		sess.Quotes = round.Quotes
		sess.Proposal = round.Proposal
		if content, ok := sess.Repos[sess.Repo]; ok {
			content.Facts = round.Facts
			sess.Repos = maps.Clone(sess.Repos)
			sess.Repos[sess.Repo] = content
		}
		made.questions = append(made.questions, round.Questions...)
	}
	result, err := makeplan.PlanFor(ctx, provider, sess)
	if err != nil {
		return product{}, err
	}
	made.plan = result.Plan
	sess.Plan = &made.plan
	// The specification is complete also after an error, but its plain requirements would hide that the model failed.
	if made.spec, err = requirements.Write(ctx, provider, sess); err != nil {
		return product{}, err
	}
	made.files, made.filesErr = openspec.SpecFiles(sess.ID, sess.Brief, made.plan, made.spec, sess.Statements)
	return made, nil
}

// counter counts the calls of a provider. A case asks one question at a time.
type counter struct {
	provider llm.Provider
	calls    int
}

func (c *counter) Complete(ctx context.Context, r llm.Request) (json.RawMessage, error) {
	c.calls++
	return c.provider.Complete(ctx, r)
}

// recorded gives the answers of a case in order.
type recorded struct{ answers []json.RawMessage }

func (r *recorded) Complete(ctx context.Context, _ llm.Request) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("recorded answers: %w", err)
	}
	if len(r.answers) == 0 {
		return nil, errors.New("recorded answers: none is left")
	}
	answer := r.answers[0]
	r.answers = r.answers[1:]
	return answer, nil
}
