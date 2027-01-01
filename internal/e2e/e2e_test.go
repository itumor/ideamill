// Package e2e goes the whole way from a recording to released tickets with the real server. The model, whisper and GitHub
// are stand-ins on this machine.
package e2e

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/demo"
	"github.com/itumor/ideamill/internal/demo/demotest"
	"github.com/itumor/ideamill/internal/server"
	"github.com/itumor/ideamill/internal/session"
	"github.com/itumor/ideamill/internal/tracker"
	"github.com/itumor/ideamill/internal/tracker/github"
)

func TestWholeWay(t *testing.T) {
	t.Setenv(github.TokenVariable, "") // the stand-in needs no token of a person
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()

	recording := silence(time.Second)
	whisper := startWhisper(t, recording, demo.Idea)
	hub := demo.NewGitHub()
	address, stop, err := hub.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := stop(); err != nil {
			t.Error(err)
		}
	}()
	answers := filepath.Join(t.TempDir(), "answers.json")
	if err := demo.WriteAnswers(answers); err != nil {
		t.Fatal(err)
	}
	w := &demotest.Walker{T: t, Ctx: ctx, Base: startServer(t, ctx, server.Config{
		Listen: "127.0.0.1:0", Data: t.TempDir(), LLM: "fake", Model: answers, Whisper: whisper, GitHubURL: address,
	})}

	var created session.Session
	w.Post("/api/sessions", map[string]string{"title": demo.Title}, &created)
	w.ID = created.ID

	sess := w.Say(transcribe(w, recording))
	if len(sess.Questions) == 0 {
		t.Fatal("the first round asks nothing")
	}
	reply := []string{"Yes to all:"}
	for _, q := range sess.Questions {
		reply = append(reply, "- "+q.Title+": "+q.Recommended)
	}
	if sess = w.Say(strings.Join(reply, "\n")); len(sess.Questions) != 0 {
		t.Fatalf("questions are left: %+v", sess.Questions)
	}
	w.Post("/api/sessions/"+w.ID+"/repo", map[string]string{"repo": demo.Repo}, nil)
	before := len(hub.Writes())
	published, released := w.PlanToRelease()
	if before != 0 {
		t.Errorf("%d writes before anything was approved", before)
	}

	t.Run("EndsWithIssuesLinksAndLabels", func(t *testing.T) { checkIssues(t, hub, w.Session(), published, released) })
	t.Run("FactoryIsLastWrite", func(t *testing.T) { checkFactoryLast(t, hub, w.Session()) })
}

// checkIssues compares the GitHub with the plan: every epic, every ticket, and nothing else beside the old issue.
func checkIssues(t *testing.T, hub *demo.GitHub, sess *session.Session, published tracker.Result, released tracker.ReleaseResult) {
	p := sess.Plan
	if len(p.Epics) < 2 || len(p.Tickets) < 3 {
		t.Fatalf("the plan has %d epics and %d tickets, too few to show links", len(p.Epics), len(p.Tickets))
	}
	if len(published.NotLinked) != 0 || len(released.Released) != len(p.Tickets) || len(released.NotReleased) != 0 {
		t.Errorf("not linked %+v, released %+v, held %+v", published.NotLinked, released.Released, released.NotReleased)
	}
	issues := hub.Issues()
	if want := 1 + len(p.Epics) + len(p.Tickets); len(issues) != want {
		t.Fatalf("%d issues, want %d", len(issues), want)
	}
	if old := issues[0]; len(old.Labels)+len(old.SubIssues)+len(old.BlockedBy) != 0 {
		t.Errorf("the old issue was changed: %+v", old)
	}
	of := func(key string) demo.Issue {
		t.Helper()
		n := sess.Issues[key].Number
		if n < 2 || n > len(issues) {
			t.Fatalf("%s has the issue %d", key, n)
		}
		return issues[n-1]
	}
	same := func(what, key string, got, want any) {
		t.Helper()
		a, _ := json.Marshal(got)
		b, _ := json.Marshal(want)
		if !bytes.Equal(a, b) {
			t.Errorf("%s of %s: %s, want %s", what, key, a, b)
		}
	}
	links := 0
	for _, e := range p.Epics {
		children := []int{}
		for _, ticket := range p.Tickets {
			if ticket.Epic == e.Key {
				children = append(children, sess.Issues[ticket.Key].Number)
			}
		}
		i := of(e.Key)
		same("title", e.Key, i.Title, e.Title)
		same("labels", e.Key, i.Labels, []string{"ideamill-epic"})
		same("sub-issues", e.Key, i.SubIssues, children)
	}
	for _, ticket := range p.Tickets {
		i := of(ticket.Key)
		blockers, labels := []int(nil), []string{"ideamill-ticket"}
		for _, key := range ticket.After {
			n := sess.Issues[key].Number
			blockers = append(blockers, n)
			labels = append(labels, "after:"+tracker.Key(demo.Repo, n))
			links++
		}
		same("title", ticket.Key, i.Title, ticket.Title)
		same("blockers", ticket.Key, i.BlockedBy, blockers)
		same("labels", ticket.Key, i.Labels, append(labels, "factory"))
		for _, criterion := range ticket.Acceptance {
			if !strings.Contains(i.Body, strings.Split(criterion, `"`)[0]) {
				t.Errorf("the issue of %s does not have the criterion %q", ticket.Key, criterion)
			}
		}
	}
	if links < 2 {
		t.Errorf("the plan has %d links between tickets, too few to show anything", links)
	}
}

// checkFactoryLast wants the label that starts the work to be the last write to each ticket, and the last one of all.
func checkFactoryLast(t *testing.T, hub *demo.GitHub, sess *session.Session) {
	writes := hub.Writes()
	isFactory := func(w demo.Write) bool { return slices.Contains(w.Labels, "factory") }
	for _, ticket := range sess.Plan.Tickets {
		n := sess.Issues[ticket.Key].Number
		last, factories := demo.Write{}, 0
		for _, w := range writes {
			if w.Issue == n || w.Child == n {
				last = w
			}
			if w.Issue == n && isFactory(w) {
				factories++
			}
		}
		if factories != 1 || !isFactory(last) || len(last.Labels) != 1 {
			t.Errorf("%s: factory was set %d times, and the last write is %+v", ticket.Key, factories, last)
		}
	}
	if len(writes) == 0 || !isFactory(writes[len(writes)-1]) {
		t.Errorf("factory is not the last write of all: %+v", writes)
	}
	// The issue that is released first must not start before all links are there.
	first := slices.IndexFunc(writes, isFactory)
	for _, w := range writes[max(first, 0):] {
		if w.Issue != 0 && !strings.HasSuffix(w.Path, "/labels") {
			t.Errorf("%s %s came after the first factory", w.Method, w.Path)
		}
	}
}

// startServer runs the real server until the test ends and returns the address of its page.
func startServer(t *testing.T, ctx context.Context, cfg server.Config) string {
	t.Helper()
	stop, end := context.WithCancel(ctx)
	out, in := io.Pipe()
	done := make(chan error, 1)
	go func() {
		err := server.Run(stop, cfg, in)
		in.CloseWithError(err)
		done <- err
	}()
	t.Cleanup(func() {
		end()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
	address, _ := demotest.Listen(t, out)
	return address
}

// startWhisper answers the recording with the text, as a whisper.cpp server does.
func startWhisper(t *testing.T, recording []byte, text string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/inference" {
			http.NotFound(w, r)
			return
		}
		file, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer file.Close()
		if got, err := io.ReadAll(file); err != nil || !bytes.Equal(got, recording) {
			t.Errorf("whisper got %d bytes, want the recording with %d: %v", len(got), len(recording), err)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]string{"text": " " + text + "\n"}); err != nil {
			t.Errorf("answer of whisper: %v", err)
		}
	}))
	t.Cleanup(s.Close)
	return s.URL
}

func transcribe(w *demotest.Walker, recording []byte) string {
	w.T.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	file, err := form.CreateFormFile("file", "recording.wav")
	if err != nil {
		w.T.Fatal(err)
	}
	if _, err := file.Write(recording); err != nil {
		w.T.Fatal(err)
	}
	if err := form.Close(); err != nil {
		w.T.Fatal(err)
	}
	var heard struct{ Text string }
	w.Upload("/api/transcribe", form.FormDataContentType(), &body, &heard)
	if heard.Text != strings.TrimSpace(demo.Idea) {
		w.T.Fatalf("the transcript is %q", heard.Text)
	}
	return heard.Text
}

// silence is a WAV file with 16 kHz, mono and 16 bit, as the page sends it.
func silence(d time.Duration) []byte {
	const rate = 16000
	size := uint32(d.Seconds()*rate) * 2
	b := append([]byte("RIFF"), binary.LittleEndian.AppendUint32(nil, 36+size)...)
	b = append(b, "WAVEfmt "...)
	b = binary.LittleEndian.AppendUint32(b, 16)
	b = binary.LittleEndian.AppendUint16(b, 1) // PCM
	b = binary.LittleEndian.AppendUint16(b, 1)
	b = binary.LittleEndian.AppendUint32(b, rate)
	b = binary.LittleEndian.AppendUint32(b, rate*2)
	b = binary.LittleEndian.AppendUint16(b, 2)
	b = binary.LittleEndian.AppendUint16(b, 16)
	b = append(b, "data"...)
	b = binary.LittleEndian.AppendUint32(b, size)
	return append(b, make([]byte, size)...)
}
