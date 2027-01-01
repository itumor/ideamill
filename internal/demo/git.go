package demo

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"
)

const defaultBranch = "main"

// gitStore holds files, commits and pull requests. A SHA is computed from the content, so equal trees are the same tree.
type gitStore struct {
	trees    map[string]map[string]string // SHA -> path -> text
	commits  map[string]string            // SHA -> SHA of its tree
	branches map[string]string            // name -> SHA of its newest commit
	pulls    []*pull
}

type pull struct {
	number            int
	title, body, head string
}

func newGitStore(files map[string]string) *gitStore {
	s := &gitStore{trees: map[string]map[string]string{}, commits: map[string]string{}, branches: map[string]string{}}
	s.branches[defaultBranch] = s.commit(s.tree(files), "The first commit", "")
	return s
}

func (s *gitStore) tree(files map[string]string) string {
	parts := []string{"tree"}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		parts = append(parts, path, files[path])
	}
	sha := shaOf(parts...)
	s.trees[sha] = files
	return sha
}

func (s *gitStore) commit(tree, message, parent string) string {
	sha := shaOf("commit", tree, message, parent)
	s.commits[sha] = tree
	return sha
}

// files finds the files of a branch, a commit or a tree.
func (s *gitStore) files(name string) (map[string]string, bool) {
	if sha, ok := s.branches[name]; ok {
		name = sha
	}
	if tree, ok := s.commits[name]; ok {
		name = tree
	}
	files, ok := s.trees[name]
	return files, ok
}

// shaOf names things by their content, as Git does in a repo with SHA-256.
func shaOf(parts ...string) string {
	h := sha256.New()
	for _, part := range parts {
		fmt.Fprintf(h, "%d:%s", len(part), part)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (g *GitHub) gitRoutes() {
	g.handle("GET", "/contents/{path...}", g.readFile)
	g.handle("GET", "/git/trees/{sha}", g.readTree)
	g.handle("POST", "/git/trees", g.createTree)
	g.handle("GET", "/git/commits/{sha}", g.readCommit)
	g.handle("POST", "/git/commits", g.createCommit)
	g.handle("GET", "/git/ref/heads/{branch...}", func(w http.ResponseWriter, r *http.Request) {
		if sha, ok := g.git.branches[r.PathValue("branch")]; ok {
			answer(w, http.StatusOK, refView(r.PathValue("branch"), sha))
			return
		}
		refuse(w, http.StatusNotFound, "Not Found")
	})
	g.handle("POST", "/git/refs", g.createBranch)
	g.handle("PATCH", "/git/refs/heads/{branch...}", g.moveBranch)
	g.handle("GET", "/pulls", g.listPulls)
	g.handle("POST", "/pulls", g.createPull)
	g.handle("GET", "/pulls/{number}", g.onePull)
	g.handle("PATCH", "/pulls/{number}", g.onePull)
}

func (g *GitHub) readFile(w http.ResponseWriter, r *http.Request) {
	ref := r.URL.Query().Get("ref")
	if ref == "" {
		ref = defaultBranch
	}
	files, _ := g.git.files(ref)
	text, ok := files[r.PathValue("path")]
	if !ok {
		refuse(w, http.StatusNotFound, "Not Found")
		return
	}
	w.Header().Set("Content-Type", "application/vnd.github.raw+json")
	_, _ = w.Write([]byte(text)) // an error means that the caller is gone
}

// readTree always lists all files. Ideamill asks for one folder alone only if a list is not complete.
func (g *GitHub) readTree(w http.ResponseWriter, r *http.Request) {
	files, ok := g.git.files(r.PathValue("sha"))
	if !ok {
		refuse(w, http.StatusNotFound, "Not Found")
		return
	}
	entries := []any{}
	for _, path := range slices.Sorted(maps.Keys(files)) {
		entries = append(entries, map[string]any{"path": path, "mode": "100644", "type": "blob", "size": len(files[path])})
	}
	answer(w, http.StatusOK, map[string]any{"tree": entries, "truncated": false})
}

func (g *GitHub) createTree(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Base string `json:"base_tree"`
		Tree []struct{ Path, Content string }
	}
	if !read(w, r, &in) {
		return
	}
	base, ok := g.git.trees[in.Base]
	if !ok {
		refuse(w, http.StatusNotFound, "Not Found")
		return
	}
	files := maps.Clone(base)
	for _, f := range in.Tree {
		files[f.Path] = f.Content
	}
	g.wrote(r, Write{})
	answer(w, http.StatusCreated, map[string]string{"sha": g.git.tree(files)})
}

func (g *GitHub) readCommit(w http.ResponseWriter, r *http.Request) {
	tree, ok := g.git.commits[r.PathValue("sha")]
	if !ok {
		refuse(w, http.StatusNotFound, "Not Found")
		return
	}
	answer(w, http.StatusOK, map[string]any{"sha": r.PathValue("sha"), "tree": map[string]string{"sha": tree}})
}

func (g *GitHub) createCommit(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Message, Tree string
		Parents       []string
	}
	if !read(w, r, &in) {
		return
	}
	if g.git.trees[in.Tree] == nil || len(in.Parents) != 1 || g.git.commits[in.Parents[0]] == "" {
		refuse(w, http.StatusUnprocessableEntity, "Validation Failed")
		return
	}
	g.wrote(r, Write{})
	answer(w, http.StatusCreated, map[string]string{"sha": g.git.commit(in.Tree, in.Message, in.Parents[0])})
}

func (g *GitHub) createBranch(w http.ResponseWriter, r *http.Request) {
	var in struct{ Ref, SHA string }
	if !read(w, r, &in) {
		return
	}
	name, ok := strings.CutPrefix(in.Ref, "refs/heads/")
	if !ok || g.git.branches[name] != "" || g.git.commits[in.SHA] == "" {
		refuse(w, http.StatusUnprocessableEntity, "Reference already exists, or it is not valid")
		return
	}
	g.git.branches[name] = in.SHA
	g.wrote(r, Write{})
	answer(w, http.StatusCreated, refView(name, in.SHA))
}

func (g *GitHub) moveBranch(w http.ResponseWriter, r *http.Request) {
	var in struct{ SHA string }
	if !read(w, r, &in) {
		return
	}
	name := r.PathValue("branch")
	if g.git.branches[name] == "" || g.git.commits[in.SHA] == "" {
		refuse(w, http.StatusUnprocessableEntity, "Reference does not exist")
		return
	}
	g.git.branches[name] = in.SHA
	g.wrote(r, Write{})
	answer(w, http.StatusOK, refView(name, in.SHA))
}

func refView(branch, sha string) map[string]any {
	return map[string]any{"ref": "refs/heads/" + branch, "object": map[string]string{"sha": sha}}
}

func (g *GitHub) listPulls(w http.ResponseWriter, r *http.Request) {
	_, branch, _ := strings.Cut(r.URL.Query().Get("head"), ":")
	all := []any{}
	for _, p := range g.git.pulls {
		if branch == "" || p.head == branch {
			all = append(all, p.view())
		}
	}
	page(w, r, all)
}

func (g *GitHub) createPull(w http.ResponseWriter, r *http.Request) {
	var in struct{ Title, Head, Base, Body string }
	if !read(w, r, &in) {
		return
	}
	known := slices.ContainsFunc(g.git.pulls, func(p *pull) bool { return p.head == in.Head })
	if known || g.git.branches[in.Head] == "" || g.git.branches[in.Base] == "" {
		refuse(w, http.StatusUnprocessableEntity, "Validation Failed")
		return
	}
	// On GitHub pull requests share the numbers of the issues. Here they begin far above, so that a list of issues needs no rule for them.
	p := &pull{number: 1001 + len(g.git.pulls), title: in.Title, body: in.Body, head: in.Head}
	g.git.pulls = append(g.git.pulls, p)
	g.wrote(r, Write{})
	answer(w, http.StatusCreated, p.view())
}

// onePull reads a pull request, or changes its title and body.
func (g *GitHub) onePull(w http.ResponseWriter, r *http.Request) {
	i := slices.IndexFunc(g.git.pulls, func(p *pull) bool { return fmt.Sprint(p.number) == r.PathValue("number") })
	if i < 0 {
		refuse(w, http.StatusNotFound, "Not Found")
		return
	}
	p := g.git.pulls[i]
	if r.Method == http.MethodPatch {
		in := struct{ Title, Body string }{p.title, p.body}
		if !read(w, r, &in) {
			return
		}
		p.title, p.body = in.Title, in.Body
		g.wrote(r, Write{})
	}
	answer(w, http.StatusOK, p.view())
}

func (p *pull) view() map[string]any {
	return map[string]any{
		"number": p.number, "state": "open", "title": p.title, "body": p.body,
		"html_url": fmt.Sprintf("https://github.com/%s/pull/%d", Repo, p.number),
		"head":     map[string]any{"ref": p.head, "repo": map[string]string{"full_name": Repo}},
	}
}
