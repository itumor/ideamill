package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/bench"
	"github.com/itumor/ideamill/internal/llm"
	"github.com/itumor/ideamill/internal/server"
)

// runBench measures the specifications, or compares two reports. It returns 1 if a case failed or a measure got
// worse, and 2 if it could not start, so that a script can tell a worse report from a wrong path.
func runBench(ctx context.Context, args []string, getenv func(string) string, out, errOut io.Writer) int {
	var cfg server.Config
	var file, name string
	var compare bool
	fs := flag.NewFlagSet("ideamill bench", flag.ContinueOnError)
	fs.SetOutput(errOut)
	fs.Usage = func() {
		fmt.Fprint(errOut, "Usage:\n  ideamill bench [flags]\n  ideamill bench --compare OLD NEW\n\nWith --llm fake each case uses its recorded answers, and --model is not used.\n\n")
		fs.PrintDefaults()
	}
	modelFlags(fs, getenv, &cfg)
	fs.StringVar(&file, "out", "", "`file` for the report as JSON")
	fs.StringVar(&name, "case", "", "`name` of the only case to run")
	fs.BoolVar(&compare, "compare", false, "compare two reports, the older one first, and end with 1 if a measure got worse")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2 // Parse has printed it
	}
	refuse := func(err error) int {
		fmt.Fprintln(errOut, "ideamill:", err)
		return 2
	}

	if compare {
		if fs.NArg() != 2 || file != "" || name != "" {
			return refuse(errors.New("--compare takes two reports and neither --out nor --case: ideamill bench --compare OLD NEW"))
		}
		return compareReports(fs.Arg(0), fs.Arg(1), out, refuse)
	}
	if fs.NArg() > 0 {
		return refuse(fmt.Errorf("unknown argument %q", fs.Arg(0)))
	}
	cases, err := chosenCases(name)
	if err != nil {
		return refuse(err)
	}
	if file != "" {
		// Asked before the run, because a real model can need many minutes for it.
		if info, err := os.Stat(filepath.Dir(file)); err != nil {
			return refuse(fmt.Errorf("check --out: %w", err))
		} else if !info.IsDir() {
			return refuse(fmt.Errorf("check --out: %s is not a folder", filepath.Dir(file)))
		}
	}
	var provider llm.Provider // nil means the recorded answers
	if cfg.LLM == "fake" {
		cfg.Model = ""
	} else if provider, err = server.ProviderFor(cfg, getenv); err != nil {
		return refuse(err)
	}

	fail := func(err error) int {
		fmt.Fprintln(errOut, "ideamill:", err)
		return 1
	}
	report, err := bench.Run(ctx, cases, provider)
	if err != nil {
		return fail(err)
	}
	report.LLM, report.Model = cfg.LLM, cfg.Model
	if err := report.Print(out); err != nil {
		return fail(err)
	}
	if file != "" {
		data, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return fail(fmt.Errorf("encode the report: %w", err))
		}
		if err := os.WriteFile(file, append(data, '\n'), 0o644); err != nil {
			return fail(fmt.Errorf("write the report: %w", err))
		}
	}
	if failed := report.Failed(); len(failed) > 0 {
		return fail(fmt.Errorf("these cases failed: %s", strings.Join(failed, ", ")))
	}
	return 0
}

// chosenCases returns all cases, or only the one with the name.
func chosenCases(name string) ([]bench.Case, error) {
	cases, err := bench.Cases()
	if err != nil || name == "" {
		return cases, err
	}
	var names []string
	for _, c := range cases {
		names = append(names, c.Name)
	}
	i := slices.Index(names, name)
	if i < 0 {
		return nil, fmt.Errorf("check --case: there is no case %q, only %s", name, strings.Join(names, ", "))
	}
	return cases[i : i+1], nil
}

func compareReports(oldPath, newPath string, out io.Writer, refuse func(error) int) int {
	var reports [2]bench.Report
	for i, path := range []string{oldPath, newPath} {
		data, err := os.ReadFile(path)
		if err != nil {
			return refuse(fmt.Errorf("read the report: %w", err))
		}
		if reports[i], err = bench.ParseReport(data); err != nil {
			return refuse(fmt.Errorf("%s: %w", path, err))
		}
	}
	worse, err := bench.Compare(out, reports[0], reports[1])
	if err != nil {
		return refuse(err)
	}
	if worse {
		return 1
	}
	return 0
}
