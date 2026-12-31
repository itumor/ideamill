package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/itumor/ideamill/internal/session"
)

// standIn is GitHub with one repo.
type standIn struct {
	tree      []file
	top       []file // when set, the recursive list is truncated and this is the top folder
	files     map[string]string
	languages string
	issues    func(page string) string
	replace   map[string]http.HandlerFunc // by the address below the repo

	calls []string // addresses below the repo
	auth  []string
}

func (g *standIn) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	below := strings.TrimPrefix(r.URL.Path, "/repos/"+testRepo)
	g.calls = append(g.calls, below)
	g.auth = append(g.auth, r.Header.Get("Authorization"))
	if h := g.replace[below]; h != nil {
		h(w, r)
		return
	}
	reply := func(v any) { json.NewEncoder(w).Encode(v) }
	switch name, isFile := strings.CutPrefix(below, "/contents/"); {
	case isFile:
		text, ok := g.files[name]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		io.WriteString(w, text)
	case below == "":
		io.WriteString(w, `{"default_branch":"trunk"}`)
	case below == "/languages":
		io.WriteString(w, cmpOr(g.languages, "{}"))
	case below == "/git/trees/trunk" && r.URL.Query().Get("recursive") == "":
		reply(map[string]any{"tree": g.top})
	case below == "/git/trees/trunk":
		reply(map[string]any{"tree": g.tree, "truncated": g.top != nil})
	case below == "/issues":
		if r.URL.Query().Get("state") != "open" {
			w.WriteHeader(http.StatusTeapot)
			return
		}
		if g.issues == nil {
			io.WriteString(w, "[]")
			return
		}
		io.WriteString(w, g.issues(r.URL.Query().Get("page")))
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func cmpOr(s, other string) string {
	if s == "" {
		return other
	}
	return s
}

// blobs makes a tree of normal files.
func blobs(paths ...string) []file {
	var tree []file
	for _, p := range paths {
		tree = append(tree, file{Path: p, Mode: "100644", Type: "blob", Size: 10})
	}
	return tree
}

func newReader(t *testing.T, token string, g *standIn) *Reader {
	t.Helper()
	server := httptest.NewServer(g)
	t.Cleanup(server.Close)
	t.Setenv(TokenVariable, token)
	r, err := NewReaderFromEnv(WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func readRepo(t *testing.T, g *standIn) session.RepoContent {
	t.Helper()
	content, err := newReader(t, testToken, g).Read(t.Context(), testRepo)
	if err != nil {
		t.Fatal(err)
	}
	return content
}

func paths(content session.RepoContent) []string {
	out := []string{}
	for _, f := range content.Files {
		out = append(out, f.Path)
	}
	return out
}

func TestReadRepoSmall(t *testing.T) {
	g := &standIn{
		tree:      append(blobs("cmd/main.go", "CLAUDE.md", "AGENTS.md", "README.md", "go.mod"), file{Path: "cmd", Mode: "040000", Type: "tree"}, file{Path: "sub", Mode: "160000", Type: "commit"}),
		files:     map[string]string{"README.md": "Hello", "AGENTS.md": "Rules", "CLAUDE.md": "Other"},
		languages: `{"CSS": 5, "Go": 500}`,
		issues: func(string) string {
			return `[{"number":9,"title":"New","body":null},{"number":8,"title":"PR","pull_request":{}},{"number":7,"title":"Old","body":"Text"}]`
		},
	}
	got := readRepo(t, g)
	if !slices.Equal(got.Files, []session.RepoFile{{Path: "README.md", Text: "Hello"}, {Path: "AGENTS.md", Text: "Rules"}}) {
		t.Errorf("files %+v", got.Files)
	}
	if !slices.Equal(got.Languages, []string{"Go", "CSS"}) {
		t.Errorf("languages %q", got.Languages)
	}
	if want := []string{"AGENTS.md", "CLAUDE.md", "README.md", "go.mod", "cmd/main.go"}; !slices.Equal(got.Names, want) {
		t.Errorf("names %q, want %q", got.Names, want)
	}
	if !slices.Equal(got.Issues, []session.RepoIssue{{Number: 9, Title: "New"}, {Number: 7, Title: "Old", Text: "Text"}}) || got.OpenIssues != 2 {
		t.Errorf("%d issues: %+v", got.OpenIssues, got.Issues)
	}
	if got.LeftOut || got.MoreIssues || got.Read.IsZero() {
		t.Errorf("got %+v", got)
	}
}

func TestReadRepoLimitAndOrder(t *testing.T) {
	names := []string{"vendor/a.go", "README.md", "AGENTS.md", "go.mod"}
	for i := range 9000 {
		names = append(names, fmt.Sprintf("internal/part/with/a/long/path/file%05d.go", i))
	}
	g := &standIn{
		tree: blobs(names...),
		// Characters that become longer in JSON, and one that a cut can split.
		files:     map[string]string{"README.md": "FIRST" + strings.Repeat("<\"\n💡", 60_000), "AGENTS.md": "RULES" + strings.Repeat("&\x01ä", 60_000)},
		languages: `{"Go": 1}`,
		issues: func(string) string {
			item := `{"number":1,"title":"T","body":"` + strings.Repeat(`<ä`, 3000) + `"}`
			return "[" + strings.Repeat(item+",", 99) + item + "]"
		},
	}
	got := readRepo(t, g)
	data, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) > 200_000 || len(data) < 150_000 {
		t.Errorf("%d bytes, want nearly 200000 and not more", len(data))
	}
	if !slices.Equal(paths(got), []string{"README.md", "AGENTS.md"}) || !strings.HasPrefix(got.Files[0].Text, "FIRST") || !strings.HasPrefix(got.Files[1].Text, "RULES") {
		t.Errorf("files %q", paths(got))
	}
	for _, f := range got.Files {
		if !f.Cut || strings.Contains(f.Text, "\ufffd") {
			t.Errorf("%s: cut %v, or a broken character", f.Path, f.Cut)
		}
	}
	if len(got.Names) < 100 || len(got.Names) >= len(names) || !slices.Equal(got.Names[:3], []string{"AGENTS.md", "README.md", "go.mod"}) || slices.Contains(got.Names, "vendor/a.go") {
		t.Errorf("%d names", len(got.Names))
	}
	if len(got.Issues) == 0 || !got.MoreIssues || got.OpenIssues != 100 || !got.LeftOut {
		t.Errorf("%d issues of %d, more %v, left out %v", len(got.Issues), got.OpenIssues, got.MoreIssues, got.LeftOut)
	}
}

func TestReadRepoTruncatedTree(t *testing.T) {
	g := &standIn{
		tree:  blobs("a/1.go"),
		top:   blobs("README.md", "go.mod"),
		files: map[string]string{"README.md": "Hello"},
	}
	got := readRepo(t, g)
	if !slices.Equal(paths(got), []string{"README.md"}) || !slices.Equal(got.Names, []string{"README.md", "go.mod", "a/1.go"}) || !got.LeftOut {
		t.Errorf("got %+v", got)
	}
}

func TestReadRepoSkipsHugeAndBinaryFiles(t *testing.T) {
	g := &standIn{tree: blobs("README.md", "AGENTS.md"), files: map[string]string{"AGENTS.md": "a\x00b"}}
	g.tree[0].Size = 50 << 20
	if got := readRepo(t, g); len(got.Files) != 0 || !got.LeftOut || slices.Contains(g.calls, "/contents/README.md") {
		t.Errorf("files %q after the calls %q", paths(got), g.calls)
	}
}

func TestReadRepoNeverReadsSecrets(t *testing.T) {
	secrets := []string{
		".env", ".env.local", "prod.env", "deploy/.ENV", "server.pem", "tls/server.KEY", "id_rsa", ".ssh/config", ".ssh/README.md",
		".npmrc", ".aws/credentials", "credentials.json", "config/secrets.yaml", "secrets/README.md", "main.tfstate", "store.p12",
	}
	g := &standIn{tree: blobs(append(secrets, "README.md", "environment.go", "keys.go")...), files: map[string]string{"README.md": "Hello"}}
	for _, name := range secrets {
		g.files[name] = "TOP SECRET"
	}
	got := readRepo(t, g)
	for _, call := range g.calls {
		if strings.HasPrefix(call, "/contents/") && call != "/contents/README.md" {
			t.Errorf("requested %s", call)
		}
	}
	if want := []string{"README.md", "environment.go", "keys.go"}; !slices.Equal(got.Names, want) {
		t.Errorf("names %q, want %q", got.Names, want)
	}
}

func TestReadRepoSkipsSymlinks(t *testing.T) {
	g := &standIn{
		tree:  append(blobs("CLAUDE.md"), file{Path: "README.md", Mode: "120000", Type: "blob"}, file{Path: "AGENTS.md", Mode: "120000", Type: "blob"}),
		files: map[string]string{"README.md": "TOP SECRET", "AGENTS.md": "TOP SECRET", "CLAUDE.md": "Rules"},
	}
	got := readRepo(t, g)
	if !slices.Equal(paths(got), []string{"CLAUDE.md"}) || !slices.Equal(got.Names, []string{"CLAUDE.md"}) {
		t.Errorf("files %q, names %q", paths(got), got.Names)
	}
	for _, call := range g.calls {
		if call == "/contents/README.md" || call == "/contents/AGENTS.md" {
			t.Errorf("requested the symlink %s", call)
		}
	}
}

func TestReadRepoEmptyAndWithoutIssues(t *testing.T) {
	g := &standIn{replace: map[string]http.HandlerFunc{
		"/git/trees/trunk": answerWith(409, `{"message":"Git Repository is empty."}`),
		"/issues":          answerWith(410, `{"message":"Issues are disabled for this repo"}`),
	}}
	got := readRepo(t, g)
	data, err := json.Marshal(got)
	if err != nil || strings.Contains(string(data), "null") || got.LeftOut || len(got.Files)+len(got.Names)+got.OpenIssues != 0 {
		t.Errorf("got %s, %v", data, err)
	}
}

func TestReadRepoToken(t *testing.T) {
	for token, want := range map[string]string{"": "", " \n": "", testToken: "Bearer " + testToken} {
		g := &standIn{tree: blobs("README.md"), files: map[string]string{"README.md": "Hello"}}
		if _, err := newReader(t, token, g).Read(t.Context(), testRepo); err != nil {
			t.Fatal(err)
		}
		for i, got := range g.auth {
			if got != want {
				t.Errorf("token %q, call %s: Authorization %q", token, g.calls[i], got)
			}
		}
		// The client that can write still needs one.
		if _, err := NewFromEnv(); (err == nil) != (want != "") {
			t.Errorf("token %q: NewFromEnv gives %v", token, err)
		}
	}
}

func TestReadRepoErrors(t *testing.T) {
	for _, test := range []struct {
		status int
		want   error
	}{{404, ErrNoRepo}, {401, ErrToken}, {500, nil}} {
		g := &standIn{replace: map[string]http.HandlerFunc{"": answerWith(test.status, "{}")}}
		_, err := newReader(t, "", g).Read(t.Context(), testRepo)
		if err == nil || test.want != nil && !errors.Is(err, test.want) || len(g.calls) != 1 {
			t.Errorf("status %d: error %v after %q", test.status, err, g.calls)
		}
	}
	g := &standIn{}
	if _, err := newReader(t, "", g).Read(t.Context(), "../user"); err == nil || len(g.calls) != 0 {
		t.Errorf("a bad name: error %v after %q", err, g.calls)
	}
}
