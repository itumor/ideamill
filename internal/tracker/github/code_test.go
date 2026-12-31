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
)

const (
	codeCommit = "1111111111111111111111111111111111111111"
	codeTree   = "2222222222222222222222222222222222222222"
)

// codeHub is a repo whose branch moves on after each question for its tip.
type codeHub struct {
	private bool
	tree    []file
	texts   map[string]string // the others get as many letters as the tree says

	tips  int
	files []string // paths that were requested
	refs  []string // the commits of these requests
}

func (h *codeHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	below := strings.TrimPrefix(r.URL.Path, "/repos/"+testRepo)
	if name, ok := strings.CutPrefix(below, "/contents/"); ok {
		h.files = append(h.files, name)
		h.refs = append(h.refs, r.URL.Query().Get("ref"))
		text, known := h.texts[name]
		for _, f := range h.tree {
			if f.Path == name && !known {
				text = strings.Repeat("x", int(f.Size))
			}
		}
		io.WriteString(w, text)
		return
	}
	switch below {
	case "":
		fmt.Fprintf(w, `{"default_branch": "trunk", "private": %t}`, h.private)
	case "/git/ref/heads/trunk":
		h.tips++
		sha := codeCommit
		if h.tips > 1 {
			sha = strings.Repeat("9", 40)
		}
		fmt.Fprintf(w, `{"object": {"sha": %q}}`, sha)
	case "/git/commits/" + codeCommit:
		fmt.Fprintf(w, `{"sha": %q, "tree": {"sha": %q}}`, codeCommit, codeTree)
	case "/git/trees/" + codeTree:
		json.NewEncoder(w).Encode(map[string]any{"tree": h.tree})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func readCode(t *testing.T, h *codeHub, allowed bool, paths ...string) (CodeRead, error) {
	t.Helper()
	server := httptest.NewServer(h)
	t.Cleanup(server.Close)
	t.Setenv(TokenVariable, testToken)
	r, err := NewReaderFromEnv(WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	return r.ReadCode(t.Context(), testRepo, paths, allowed)
}

func mustRead(t *testing.T, h *codeHub, paths ...string) (read, leftOut []string, got CodeRead) {
	t.Helper()
	got, err := readCode(t, h, false, paths...)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range got.Files {
		read = append(read, f.Path)
	}
	for _, f := range got.LeftOut {
		if f.Reason == "" {
			t.Errorf("%s was left out without a reason", f.Path)
		}
		leftOut = append(leftOut, f.Path)
	}
	return read, leftOut, got
}

func sized(size int64, paths ...string) []file {
	tree := blobs(paths...)
	for i := range tree {
		tree[i].Size = size
	}
	return tree
}

func numbered(n int) []string {
	var paths []string
	for i := range n {
		paths = append(paths, fmt.Sprintf("part%02d.go", i))
	}
	return paths
}

func TestReadCodeLimits(t *testing.T) {
	twenty := numbered(20)
	for _, tc := range []struct {
		name          string
		tree          []file
		ask           []string
		read, leftOut []string
	}{
		{"12 files", sized(10, twenty...), twenty, twenty[:12], twenty[12:]},
		{"exactly 40,000 and 120,000 bytes", sized(40_000, twenty[:4]...), twenty[:4], twenty[:3], twenty[3:4]},
		{"one byte too large", append(sized(40_001, "big.go"), sized(10, "small.go")...), []string{"big.go", "small.go"}, []string{"small.go"}, []string{"big.go"}},
		{"a smaller one still fits", append(sized(39_000, twenty[:4]...), sized(3_000, "small.go")...), append(slices.Clone(twenty[:4]), "small.go"), append(slices.Clone(twenty[:3]), "small.go"), twenty[3:4]},
		{"named twice", sized(10, "a.go"), []string{"a.go", "a.go"}, []string{"a.go"}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &codeHub{tree: tc.tree}
			read, leftOut, got := mustRead(t, h, tc.ask...)
			if !slices.Equal(read, tc.read) || !slices.Equal(leftOut, tc.leftOut) {
				t.Errorf("read %q, left out %q", read, leftOut)
			}
			if !slices.Equal(h.files, tc.read) {
				t.Errorf("requested %q", h.files)
			}
			total := 0
			for _, f := range got.Files {
				total += len(f.Text)
			}
			if total > 120_000 {
				t.Errorf("%d bytes were read", total)
			}
		})
	}
}

func TestReadCodeOneCommit(t *testing.T) {
	h := &codeHub{tree: blobs("a.go", "cmd/b c.go")}
	read, _, got := mustRead(t, h, "a.go", "cmd/b c.go")
	if got.Commit != codeCommit || len(read) != 2 {
		t.Fatalf("got %+v", got)
	}
	if !slices.Equal(h.refs, []string{codeCommit, codeCommit}) {
		t.Errorf("the files were read at %q", h.refs)
	}
}

func TestReadCodeSkipsLinksAndBinaryFiles(t *testing.T) {
	tree := append(blobs("a.go", "logo.png", "data", "latin.txt", "config/.env"),
		file{Path: "link.go", Mode: "120000", Type: "blob", Size: 4}, file{Path: "sub", Mode: "160000", Type: "commit"})
	h := &codeHub{tree: tree, texts: map[string]string{"data": "a\x00b", "latin.txt": "gr\xfcn"}}
	read, leftOut, _ := mustRead(t, h, "link.go", "logo.png", "data", "latin.txt", "config/.env", "sub", "../a.go", "gone.go", "a.go")
	if !slices.Equal(read, []string{"a.go"}) {
		t.Errorf("read %q", read)
	}
	if want := []string{"link.go", "logo.png", "data", "latin.txt", "config/.env", "sub", "../a.go", "gone.go"}; !slices.Equal(leftOut, want) {
		t.Errorf("left out %q, want %q", leftOut, want)
	}
	// Only the content tells that the two files in the middle are no texts.
	if !slices.Equal(h.files, []string{"data", "latin.txt", "a.go"}) {
		t.Errorf("requested %q", h.files)
	}
}

func TestReadCodeOfPrivateRepo(t *testing.T) {
	h := &codeHub{private: true, tree: blobs("a.go")}
	if _, err := readCode(t, h, false, "a.go"); !errors.Is(err, ErrPrivateCode) || len(h.files) != 0 {
		t.Errorf("error %v, requested %q", err, h.files)
	}
	h = &codeHub{private: true, tree: blobs("a.go")}
	if got, err := readCode(t, h, true, "a.go"); err != nil || !got.Private || len(got.Files) != 1 {
		t.Errorf("got %+v, %v", got, err)
	}
}
