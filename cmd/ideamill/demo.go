package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"strings"

	"github.com/itumor/ideamill/internal/demo"
	"github.com/itumor/ideamill/internal/server"
)

// runDemo serves the page with a prepared idea until ctx ends. It reads no setting of serve from the environment, so no
// key, no data folder and no address of the person is used.
func runDemo(ctx context.Context, args []string, out, errOut io.Writer) int {
	fs := flag.NewFlagSet("ideamill demo", flag.ContinueOnError)
	fs.SetOutput(errOut)
	listen := fs.String("listen", "127.0.0.1:8480", "`address` of this machine on which the page is served")
	if err := fs.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2 // Parse has printed it
	}
	if fs.NArg() > 0 {
		fmt.Fprintf(errOut, "unknown argument %q\n", fs.Arg(0))
		fs.Usage()
		return 2
	}
	if !onThisMachine(*listen) {
		fmt.Fprintln(errOut, "ideamill: check --listen: the demo is only for this machine, so use localhost or a loopback IP, such as 127.0.0.1:8480")
		return 2
	}
	if err := serveDemo(ctx, *listen, out); err != nil {
		fmt.Fprintln(errOut, "ideamill:", err)
		return 1
	}
	return 0
}

func onThisMachine(listen string) bool {
	host, _, err := net.SplitHostPort(listen)
	if err != nil {
		return false
	}
	ip, err := netip.ParseAddr(host)
	return strings.EqualFold(host, "localhost") || err == nil && ip.Unmap().IsLoopback()
}

// serveDemo leaves nothing behind: the GitHub is gone with the program, and the folder is removed.
func serveDemo(ctx context.Context, listen string, out io.Writer) (err error) {
	dir, err := os.MkdirTemp("", "ideamill-demo-")
	if err != nil {
		return fmt.Errorf("create a folder for the demo: %w", err)
	}
	defer func() { err = errors.Join(err, os.RemoveAll(dir)) }()
	gitHub, stop, err := demo.NewGitHub().Start(ctx)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, stop()) }()
	prepared, err := demo.Prepare(ctx, dir, gitHub)
	if err != nil {
		return err
	}
	if _, err := fmt.Fprintf(out, "%s\nOpen the session %q there and answer its question. Ctrl-C ends the demo and removes what it stored.\n", demo.Notice, demo.Title); err != nil {
		return fmt.Errorf("print the notice: %w", err)
	}
	return server.Run(ctx, demoConfig(listen, prepared, gitHub), out)
}

func demoConfig(listen string, prepared demo.Prepared, gitHub string) server.Config {
	return server.Config{
		Listen: listen, Data: prepared.Data, LLM: "fake", Model: prepared.Model, Demo: true, GitHubURL: gitHub,
		GitLabURL: gitHub, // so that a project on gitlab.com is refused; there is no Jira and no speech
	}
}
