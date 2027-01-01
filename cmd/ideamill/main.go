// Command ideamill serves the page of Ideamill on this machine and checks its parts.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"syscall"

	"github.com/itumor/ideamill/internal/doctor"
	"github.com/itumor/ideamill/internal/server"
)

const usage = "Usage:\n" +
	"  ideamill serve [flags]   serve the page\n" +
	"  ideamill doctor [flags]  check model, speech, GitHub and the data folder\n" +
	"  ideamill bench [flags]   measure the specifications, or compare two reports\n" +
	"  ideamill demo [flags]    try it with a prepared idea; nothing goes to the internet\n\n" +
	"The first two take the same flags. Run a command with -h to see its flags.\n"

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 || args[0] != "serve" && args[0] != "doctor" && args[0] != "bench" && args[0] != "demo" {
		fmt.Fprint(os.Stderr, usage)
		return 2
	}
	if args[0] == "doctor" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runDoctor(ctx, args[1:], os.Getenv, os.Stdout, os.Stderr)
	}
	if args[0] == "bench" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		return runBench(ctx, args[1:], os.Getenv, os.Stdout, os.Stderr)
	}
	if args[0] == "demo" {
		ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
		defer stop()
		context.AfterFunc(ctx, stop) // a second Ctrl-C ends the program at once
		return runDemo(ctx, args[1:], os.Stdout, os.Stderr)
	}
	cfg, err := serveConfig(args[1:], os.Getenv, os.Stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2 // serveConfig has printed it
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop) // a second Ctrl-C ends the program at once
	if err := server.Run(ctx, cfg, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "ideamill:", err)
		return 1
	}
	return 0
}

// runDoctor prints what it finds to out and returns 1 if a part is missing.
func runDoctor(ctx context.Context, args []string, getenv func(string) string, out, errOut io.Writer) int {
	cfg, err := readConfig("ideamill doctor", args, getenv, errOut)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		return 2 // readConfig has printed it
	}
	all, err := doctor.Print(out, doctor.Check(ctx, doctor.Settings{
		LLM:           cfg.LLM,
		LLMURL:        cfg.LLMURL,
		Model:         cfg.Model,
		ModelErr:      server.CheckProvider(cfg, getenv),
		Whisper:       cfg.Whisper,
		WhisperRemote: cfg.WhisperRemote,
		Data:          cfg.Data,
		Getenv:        getenv,
	}))
	if err != nil {
		fmt.Fprintln(errOut, "ideamill:", err)
		return 1
	}
	if !all {
		return 1
	}
	return 0
}

// serveConfig reads the flags of serve and refuses anthropic without what it needs.
func serveConfig(args []string, getenv func(string) string, out io.Writer) (server.Config, error) {
	cfg, err := readConfig("ideamill serve", args, getenv, out)
	if err != nil {
		return server.Config{}, err
	}
	if cfg.LLM == "anthropic" {
		// The server decides what is missing; it is only asked early here.
		if err := server.CheckProvider(cfg, getenv); err != nil {
			fmt.Fprintln(out, "ideamill:", err)
			return server.Config{}, err
		}
	}
	return cfg, nil
}

// readConfig reads the flags of a command. A flag wins over its environment
// variable, and an empty variable counts as not set. It prints its errors to out.
func readConfig(command string, args []string, getenv func(string) string, out io.Writer) (server.Config, error) {
	var cfg server.Config
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(out)
	setting := settings(fs, getenv)
	setting(&cfg.Listen, "listen", "IDEAMILL_LISTEN", "127.0.0.1:8480", "`address` on which the page is served")
	setting(&cfg.OutsidePort, "outside-port", "IDEAMILL_OUTSIDE_PORT", "", "`port` under which a browser reaches the page, such as the published one of a container; empty means the one of --listen")
	setting(&cfg.Data, "data", "IDEAMILL_DATA", "./data", "`folder` of the sessions")
	modelFlags(fs, getenv, &cfg)
	setting(&cfg.ReviewModel, "review-model", "IDEAMILL_REVIEW_MODEL", "", "`name` of the model of the same provider that reviews a specification; empty means the one of --model")
	setting(&cfg.Whisper, "whisper", "IDEAMILL_WHISPER", "http://127.0.0.1:8178", "`address` of the whisper.cpp server")
	setting(&cfg.GitLabURL, "gitlab-url", "IDEAMILL_GITLAB_URL", "", "`address` of the GitLab server; empty means https://gitlab.com")
	setting(&cfg.GitLabCA, "gitlab-ca", "IDEAMILL_GITLAB_CA", "", "`file` in the format PEM with a private certificate of the GitLab server")
	setting(&cfg.JiraURL, "jira-url", "IDEAMILL_JIRA_URL", "", "`address` of the Jira server, such as https://example.atlassian.net; empty means no Jira")
	setting(&cfg.JiraCA, "jira-ca", "IDEAMILL_JIRA_CA", "", "`file` in the format PEM with a private certificate of the Jira server")
	setting(&cfg.Rubric, "rubric", "IDEAMILL_RUBRIC", "", "JSON `file` with the points for the quality of a specification; empty means the one that is built in")
	setting(&cfg.SpecRounds, "spec-rounds", "IDEAMILL_SPEC_ROUNDS", "", "`number` of times that a specification is improved at most, from 0 to 20; 0 turns it off, empty means 3")
	const remoteEnv = "IDEAMILL_WHISPER_REMOTE"
	remote := false
	if v := getenv(remoteEnv); v != "" {
		var err error
		if remote, err = strconv.ParseBool(v); err != nil {
			err = fmt.Errorf("set %s to true or false, not %q", remoteEnv, v)
			fmt.Fprintln(out, err)
			return server.Config{}, err
		}
	}
	fs.BoolVar(&cfg.WhisperRemote, "whisper-remote", remote, "allow a whisper.cpp server outside this machine ("+remoteEnv+")")
	if err := fs.Parse(args); err != nil {
		return server.Config{}, err
	}
	if fs.NArg() > 0 {
		err := fmt.Errorf("unknown argument %q", fs.Arg(0))
		fmt.Fprintln(out, err)
		fs.Usage()
		return server.Config{}, err
	}
	return cfg, nil
}

// settings returns a function that adds a flag whose default comes from an environment variable.
func settings(fs *flag.FlagSet, getenv func(string) string) func(p *string, name, env, value, help string) {
	return func(p *string, name, env, value, help string) {
		if v := getenv(env); v != "" {
			value = v
		}
		fs.StringVar(p, name, value, help+" ("+env+")")
	}
}

// modelFlags adds the flags that choose the model, which are the same for every command.
func modelFlags(fs *flag.FlagSet, getenv func(string) string, cfg *server.Config) {
	setting := settings(fs, getenv)
	setting(&cfg.LLM, "llm", "IDEAMILL_LLM", "claude", "`name` of the model provider: claude, anthropic, openai or fake")
	setting(&cfg.LLMURL, "llm-url", "IDEAMILL_LLM_URL", "", "`address` of the server for --llm openai, such as http://localhost:11434/v1; empty means https://api.openai.com/v1")
	setting(&cfg.Model, "model", "IDEAMILL_MODEL", "", "`name` of the model; with --llm fake the path of the file with the answers")
}
