package github

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/itumor/ideamill/internal/session"
)

// ErrNoRepo means that GitHub shows no repo with that name. It does not tell a wrong name from a private repo.
var ErrNoRepo = errors.New("GitHub shows no such repo")

// Sizes are bytes of the content as JSON, because that is what the model gets.
const (
	maxContext = 200_000 // for everything together
	frameSize  = 1_000   // for the names of the fields

	// Shares, so that one long part leaves room for the others.
	maxLanguages = 2_000
	maxReadme    = 100_000
	maxRules     = 50_000
	maxNames     = 60_000
	maxIssues    = 20_000 // at least; the issues come last and get what is left
	maxIssueText = 4_000

	maxDownload   = 1 << 20 // a larger file is not requested at all
	maxIssuePages = 5       // a repo without a token has 60 calls in an hour
)

// budget is how many bytes are left.
type budget int

// take reports whether v still fits, and counts it then.
func (b *budget) take(v any) bool {
	size := jsonSize(v) + 1 // the comma
	if size > int(*b) {
		return false
	}
	*b -= budget(size)
	return true
}

func jsonSize(v any) int {
	data, _ := json.Marshal(v) // cannot fail for texts, numbers and structs of them
	return len(data)
}

// Read reads the languages, README, AGENTS.md or else CLAUDE.md, the names of files and the open issues of a repo,
// at most 200,000 bytes together. A repo without files is no error. Files that can hold secrets are neither
// requested nor named, and symlinks are not followed, because they can lead to such a file.
func (r *Reader) Read(ctx context.Context, repo string) (session.RepoContent, error) {
	c := r.client
	content := session.RepoContent{
		Read:      time.Now().UTC().Round(0),
		Languages: []string{},
		Files:     []session.RepoFile{},
		Names:     []string{},
		Issues:    []session.RepoIssue{},
		Facts:     []session.Fact{},
	}
	branch, err := c.defaultBranch(ctx, repo)
	if err != nil {
		return session.RepoContent{}, err
	}
	left := budget(maxContext - frameSize)

	languages, err := c.languages(ctx, repo)
	if err != nil {
		return session.RepoContent{}, err
	}
	share := budget(maxLanguages)
	for _, language := range languages {
		if !share.take(language) {
			content.LeftOut = true
			break
		}
		left.take(language)
		content.Languages = append(content.Languages, language)
	}

	files, complete, err := c.files(ctx, repo, branch)
	if err != nil {
		return session.RepoContent{}, err
	}
	content.LeftOut = content.LeftOut || !complete
	for _, wanted := range []struct {
		names []string
		share int
	}{{readmeNames, maxReadme}, {rulesNames, maxRules}} {
		file, ok := firstOf(files, wanted.names)
		if !ok {
			continue
		}
		if file.Size > maxDownload {
			content.LeftOut = true
			continue
		}
		data, err := c.ReadFile(ctx, repo, file.Path)
		if err != nil {
			return session.RepoContent{}, err
		}
		if bytes.IndexByte(data, 0) >= 0 {
			continue // not a text
		}
		text, cut := cutText(cleanText(string(data)), wanted.share)
		read := session.RepoFile{Path: file.Path, Text: text, Cut: cut}
		content.LeftOut = content.LeftOut || cut
		if !left.take(read) {
			content.LeftOut = true // only a path of absurd length gets here
			continue
		}
		content.Files = append(content.Files, read)
	}

	slices.SortFunc(files, func(a, b file) int {
		return cmp.Or(cmp.Compare(rank(a.Path), rank(b.Path)), strings.Compare(a.Path, b.Path))
	})
	share = min(maxNames, left-maxIssues)
	for _, f := range files {
		if !share.take(f.Path) {
			content.LeftOut = true
			break
		}
		left.take(f.Path)
		content.Names = append(content.Names, f.Path)
	}

	if err := c.openIssues(ctx, repo, &left, &content); err != nil {
		return session.RepoContent{}, err
	}
	return content, nil
}

func hasStatus(err error, status int) bool {
	var e *Error
	return errors.As(err, &e) && e.Status == status
}

func (c *Client) defaultBranch(ctx context.Context, repo string) (string, error) {
	r := request{what: "look for the repo " + repo, method: http.MethodGet}
	var err error
	if r.path, err = repoPath(repo, ""); err != nil {
		return "", c.fail(r.what, 0, err.Error())
	}
	var answer struct {
		Branch string `json:"default_branch"`
	}
	err = c.do(ctx, r, &answer)
	if hasStatus(err, http.StatusNotFound) {
		return "", c.fail(r.what, http.StatusNotFound, "the name is wrong, or the repo is private and needs a token that may read it", ErrNoRepo)
	}
	if err != nil {
		return "", err
	}
	if answer.Branch == "" {
		return "", c.fail(r.what, 0, "the answer of GitHub names no default branch")
	}
	return answer.Branch, nil
}

// languages returns the names, the most used language first.
func (c *Client) languages(ctx context.Context, repo string) ([]string, error) {
	r := request{what: "read the languages of " + repo, method: http.MethodGet}
	var err error
	if r.path, err = repoPath(repo, "/languages"); err != nil {
		return nil, c.fail(r.what, 0, err.Error())
	}
	var sizes map[string]int64
	if err := c.do(ctx, r, &sizes); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(sizes))
	for name := range sizes {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(sizes[b], sizes[a]), strings.Compare(a, b))
	})
	return names, nil
}

// file is an entry of a tree. Unlike TreeEntry it has the mode, which alone tells a symlink from a file.
type file struct {
	Path string `json:"path"`
	Mode string `json:"mode"` // 100644 or 100755 is a file, 120000 a symlink
	Type string `json:"type"`
	Size int64  `json:"size"`
}

// files returns the real files that hold no secrets. complete is false when GitHub did not name all.
func (c *Client) files(ctx context.Context, repo, branch string) (files []file, complete bool, err error) {
	entries, truncated, err := c.tree(ctx, repo, branch, "?recursive=1")
	if hasStatus(err, http.StatusConflict) {
		return nil, true, nil // the repo has no commit yet
	}
	if err != nil {
		return nil, false, err
	}
	if truncated {
		// The list goes folder by folder, so README can be behind the place where it ends.
		top, _, err := c.tree(ctx, repo, branch, "")
		if err != nil {
			return nil, false, err
		}
		entries = append(top, entries...)
	}
	seen := make(map[string]bool, len(entries))
	for _, e := range entries {
		if e.Type != "blob" || !strings.HasPrefix(e.Mode, "100") || seen[e.Path] || isSecret(e.Path) {
			continue
		}
		seen[e.Path] = true
		files = append(files, e)
	}
	return files, !truncated, nil
}

func (c *Client) tree(ctx context.Context, repo, branch, query string) ([]file, bool, error) {
	r := request{what: fmt.Sprintf("read the names of the files of %s", repo), method: http.MethodGet}
	var err error
	if r.path, err = repoPath(repo, "/git/trees/"+url.PathEscape(branch)+query); err != nil {
		return nil, false, c.fail(r.what, 0, err.Error())
	}
	var answer struct {
		Tree      []file `json:"tree"`
		Truncated bool   `json:"truncated"`
	}
	if err := c.do(ctx, r, &answer); err != nil {
		return nil, false, err
	}
	return answer.Tree, answer.Truncated, nil
}

// openIssues adds the newest open issues as long as they fit.
func (c *Client) openIssues(ctx context.Context, repo string, left *budget, content *session.RepoContent) error {
	r := request{what: "list the open issues of " + repo, method: http.MethodGet}
	full := false
	for page := 1; ; page++ {
		var err error
		if r.path, err = repoPath(repo, fmt.Sprintf("/issues?state=open&per_page=%d&page=%d", perPage, page)); err != nil {
			return c.fail(r.what, 0, err.Error())
		}
		var issues []Issue
		err = c.do(ctx, r, &issues)
		if hasStatus(err, http.StatusGone) {
			return nil // the repo has its issues turned off
		}
		if err != nil {
			return err
		}
		for _, issue := range issues {
			if issue.PullRequest != nil {
				continue
			}
			content.OpenIssues++
			if full {
				continue
			}
			text, cut := cutText(cleanText(issue.Body), maxIssueText)
			entry := session.RepoIssue{Number: issue.Number, Title: issue.Title, Text: text, Cut: cut}
			if full = !left.take(entry); !full {
				content.Issues = append(content.Issues, entry)
			}
			content.LeftOut = content.LeftOut || cut || full
		}
		if len(issues) < perPage {
			return nil
		}
		if full || page == maxIssuePages {
			content.MoreIssues, content.LeftOut = true, true
			return nil
		}
	}
}

var (
	readmeNames = []string{
		"readme.md", "readme", "readme.txt", "readme.rst", "readme.markdown", "readme.adoc", "readme.org",
		".github/readme.md", "docs/readme.md",
	}
	rulesNames = []string{"agents.md", "claude.md"}
)

// firstOf returns the file that has the earliest of the names, which are in small letters.
func firstOf(files []file, names []string) (file, bool) {
	for _, name := range names {
		for _, f := range files {
			if strings.ToLower(f.Path) == name {
				return f, true
			}
		}
	}
	return file{}, false
}

// Files that say much about a repo by being there.
var telling = map[string]bool{
	"go.mod": true, "package.json": true, "cargo.toml": true, "pyproject.toml": true, "requirements.txt": true,
	"pom.xml": true, "build.gradle": true, "build.gradle.kts": true, "gemfile": true, "composer.json": true,
	"dockerfile": true, "compose.yaml": true, "docker-compose.yml": true, "makefile": true,
}

// Folders whose files were not written for this repo.
var foreign = map[string]bool{
	"node_modules": true, "vendor": true, "third_party": true, "dist": true, "build": true, "target": true, "testdata": true,
}

// rank is smaller for the more useful names: what describes the repo, then what stands near the top.
func rank(name string) int {
	parts := strings.Split(strings.ToLower(name), "/")
	depth := len(parts)
	base := parts[depth-1]
	switch {
	case slices.ContainsFunc(parts[:depth-1], func(folder string) bool { return foreign[folder] }):
		return 1000 + depth
	case slices.Contains(readmeNames, strings.Join(parts, "/")), depth == 1 && slices.Contains(rulesNames, base):
		return 0
	case telling[base], depth <= 2 && path.Ext(base) == ".md":
		return depth
	}
	return 10 + depth
}

var (
	secretFolders = map[string]bool{".ssh": true, ".aws": true, ".gnupg": true, ".kube": true, "secrets": true, ".secrets": true}
	secretNames   = map[string]bool{
		".npmrc": true, ".pypirc": true, ".netrc": true, "_netrc": true, ".pgpass": true, ".htpasswd": true,
		".git-credentials": true, ".dockercfg": true, ".dockerconfigjson": true, ".envrc": true,
		"id_rsa": true, "id_dsa": true, "id_ecdsa": true, "id_ed25519": true,
	}
	secretStems = map[string]bool{"secret": true, "secrets": true, "credential": true, "credentials": true, "password": true, "passwords": true}
	secretEnds  = map[string]bool{
		".env": true, ".pem": true, ".key": true, ".p12": true, ".pfx": true, ".p8": true, ".jks": true, ".keystore": true,
		".kdbx": true, ".ppk": true, ".gpg": true, ".asc": true, ".tfstate": true, ".tfvars": true,
	}
)

// isSecret reports whether a file can hold keys, tokens or passwords, judged by its path alone.
func isSecret(name string) bool {
	parts := strings.Split(strings.ToLower(name), "/")
	base := parts[len(parts)-1]
	stem, _, _ := strings.Cut(strings.TrimPrefix(base, "."), ".")
	return slices.ContainsFunc(parts[:len(parts)-1], func(folder string) bool { return secretFolders[folder] }) ||
		secretNames[base] || secretStems[stem] || secretEnds[path.Ext(base)] || strings.HasPrefix(base, ".env.")
}

func cleanText(text string) string {
	return strings.ToValidUTF8(strings.TrimPrefix(text, "\ufeff"), "\ufffd")
}

// cutText keeps as much of the beginning as fits into most bytes of JSON. The text must be valid UTF-8.
func cutText(text string, most int) (kept string, cut bool) {
	kept = text
	for size := jsonSize(kept); size > most; size = jsonSize(kept) {
		kept = strings.ToValidUTF8(kept[:len(kept)*most/size], "") // the end can be half a character
	}
	return kept, len(kept) < len(text)
}
