package github

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/itumor/ideamill/internal/session"
)

// ErrPrivateCode means that the repo is private and that nobody allowed to read its code.
var ErrPrivateCode = errors.New("the repo is private, and nobody allowed to read its code")

// Limits of one ReadCode. A file that turns out to be no text counts too, because it was requested.
const (
	MaxCodeFiles = 12
	maxCode      = 120_000 // bytes of all files together
	maxCodeFile  = 40_000
)

// binaryEnds are ends of files that are not worth a request.
var binaryEnds = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".ico": true, ".bmp": true, ".pdf": true,
	".zip": true, ".gz": true, ".tgz": true, ".tar": true, ".bz2": true, ".xz": true, ".7z": true, ".jar": true, ".class": true,
	".exe": true, ".dll": true, ".so": true, ".dylib": true, ".a": true, ".o": true, ".wasm": true, ".pyc": true,
	".woff": true, ".woff2": true, ".ttf": true, ".otf": true, ".mp3": true, ".mp4": true, ".wav": true, ".ogg": true,
	".sqlite": true, ".db": true,
}

// CodeRead is what ReadCode returns.
type CodeRead struct {
	Commit  string // all files are from this one
	Private bool
	Files   []session.RepoFile // whole, in the order in which they were asked for
	LeftOut []session.CodeFile // each with the reason
	Specs   []session.RepoFile // every openspec/specs/<capability>/spec.md that fits, by name; nobody asks for them

	UnreadSpecs []session.CodeFile // the other specifications of the repo, each with the reason; they stand in LeftOut too
}

// specFile is the specification of a capability. The group is a folder name that OpenSpec allows.
var specFile = regexp.MustCompile(`^openspec/specs/([a-z0-9-]+)/spec\.md$`)

// IsPublic reports whether everybody can read the repo. An answer that does not say so is an error.
func (r *Reader) IsPublic(ctx context.Context, repo string) (bool, error) {
	return r.client.IsPublic(ctx, repo)
}

// Viewer returns the owner of the token. It needs one, also where the rest of the Reader works without.
func (r *Reader) Viewer(ctx context.Context) (User, error) {
	return r.client.Viewer(ctx)
}

// ReadCode reads files of the newest commit of the default branch, at most 12 of them and 120,000 bytes. The first
// ones in paths win. Files that can hold secrets, symlinks, binary files and files above 40,000 bytes are left out.
// The specifications of OpenSpec are read from the same commit. They have the same limits, but of their own, so that
// they take no room from the code.
// The code of a private repo is ErrPrivateCode unless private is true; then no file was requested.
func (r *Reader) ReadCode(ctx context.Context, repo string, paths []string, private bool) (CodeRead, error) {
	c := r.client
	// Asked here again, because the repo can have become private since the caller looked.
	public, err := c.IsPublic(ctx, repo)
	if err != nil {
		return CodeRead{}, err
	}
	if !public && !private {
		return CodeRead{}, c.fail("read the code of "+repo, 0, ErrPrivateCode.Error(), ErrPrivateCode)
	}
	read := CodeRead{Private: !public, Files: []session.RepoFile{}, LeftOut: []session.CodeFile{}}
	branch, err := c.defaultBranch(ctx, repo)
	if err != nil {
		return CodeRead{}, err
	}
	if read.Commit, err = c.BranchTip(ctx, repo, branch); err != nil {
		return CodeRead{}, err
	}
	if read.Commit == "" {
		return CodeRead{}, c.fail("read the code of "+repo, 0, "the default branch is gone")
	}
	commit, err := c.GetCommit(ctx, repo, read.Commit)
	if err != nil {
		return CodeRead{}, err
	}
	files, specs, err := c.codeTree(ctx, repo, commit.Tree.SHA)
	if err != nil {
		return CodeRead{}, err
	}
	sizes := map[string]int64{}
	for _, f := range files {
		sizes[f.Path] = f.Size
	}

	requested, left := 0, int64(maxCode)
	seen := map[string]bool{}
	for _, name := range paths {
		if seen[name] {
			continue
		}
		seen[name] = true
		leaveOut := func(reason string) {
			read.LeftOut = append(read.LeftOut, session.CodeFile{Path: name, Reason: reason})
		}
		size, ok := sizes[name]
		switch {
		case isSecret(name):
			leaveOut("It can hold secrets.")
			continue
		case !ok:
			leaveOut("GitHub lists no plain file with this name in the newest commit.")
			continue
		case binaryEnds[strings.ToLower(path.Ext(name))]:
			leaveOut("It is not a text.")
			continue
		case size > maxCodeFile:
			leaveOut("It is larger than 40,000 bytes.")
			continue
		case requested == MaxCodeFiles:
			leaveOut("At most 12 files are read.")
			continue
		case size > left:
			leaveOut("At most 120,000 bytes are read.")
			continue
		}
		requested++
		data, err := c.readFileAt(ctx, repo, name, read.Commit)
		if err != nil {
			return CodeRead{}, err
		}
		if int64(len(data)) > min(maxCodeFile, left) {
			return CodeRead{}, c.fail(fmt.Sprintf("read the file %q of %s", name, repo), 0, "the file is larger than GitHub said")
		}
		left -= int64(len(data))
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			leaveOut("It is not a text in UTF-8.")
			continue
		}
		read.Files = append(read.Files, session.RepoFile{Path: name, Text: cleanText(string(data))})
	}
	if err := c.readSpecs(ctx, repo, specs, &read); err != nil {
		return CodeRead{}, err
	}
	return read, nil
}

const specsFolder = "openspec/specs/"

// codeTree returns the plain files of a tree that hold no secrets, and every openspec/specs/<name>/spec.md, also one that
// must not be requested: a specification that nobody can read still exists. If GitHub does not list all files, the
// folder of the specifications is listed on its own.
func (c *Client) codeTree(ctx context.Context, repo, sha string) (files, specs []file, err error) {
	entries, truncated, err := c.tree(ctx, repo, sha, "?recursive=1")
	if err != nil {
		return nil, nil, err
	}
	below := entries
	if truncated {
		top, err := c.folder(ctx, repo, sha)
		if err != nil {
			return nil, nil, err
		}
		for _, e := range top {
			entries = append(entries, e.file)
		}
		if below, err = c.specsTree(ctx, repo, top); err != nil {
			return nil, nil, err
		}
	}
	seen := map[string]bool{}
	for _, e := range entries {
		if e.Type == "blob" && strings.HasPrefix(e.Mode, "100") && !seen[e.Path] && !isSecret(e.Path) {
			seen[e.Path] = true
			files = append(files, e)
		}
	}
	for _, e := range below {
		if e.Type == "blob" && strings.HasPrefix(e.Path, specsFolder) && strings.Count(e.Path, "/") == 3 && path.Base(e.Path) == "spec.md" {
			specs = append(specs, e)
		}
	}
	return files, specs, nil
}

// folderEntry is an entry of one folder. SHA leads to the tree below it.
type folderEntry struct {
	file
	SHA string `json:"sha"`
}

// folder lists one folder without what stands below it.
func (c *Client) folder(ctx context.Context, repo, sha string) ([]folderEntry, error) {
	r := request{what: fmt.Sprintf("read the names of the files of %s", repo), method: http.MethodGet}
	var err error
	if r.path, err = repoPath(repo, "/git/trees/"+url.PathEscape(sha)); err != nil {
		return nil, c.fail(r.what, 0, err.Error())
	}
	var answer struct {
		Tree []folderEntry `json:"tree"`
	}
	if err := c.do(ctx, r, &answer); err != nil {
		return nil, err
	}
	return answer.Tree, nil
}

// specsTree lists everything below openspec/specs/, with whole paths. top is the top folder of the repo.
func (c *Client) specsTree(ctx context.Context, repo string, top []folderEntry) ([]file, error) {
	find := func(list []folderEntry, name string) string {
		i := slices.IndexFunc(list, func(e folderEntry) bool { return e.Path == name && e.Type == "tree" })
		if i < 0 {
			return ""
		}
		return list[i].SHA
	}
	sha := find(top, "openspec")
	if sha == "" {
		return nil, nil
	}
	inside, err := c.folder(ctx, repo, sha)
	if err != nil {
		return nil, err
	}
	if sha = find(inside, "specs"); sha == "" {
		return nil, nil
	}
	list, truncated, err := c.tree(ctx, repo, sha, "?recursive=1")
	if err != nil {
		return nil, err
	}
	if truncated {
		return nil, c.fail("read the names of the specifications of "+repo, 0, "there are so many that GitHub does not list all")
	}
	for i := range list {
		list[i].Path = specsFolder + list[i].Path
	}
	return list, nil
}

// readSpecs adds the specifications to what was read, and each one that cannot be read with the reason.
func (c *Client) readSpecs(ctx context.Context, repo string, specs []file, read *CodeRead) error {
	slices.SortFunc(specs, func(a, b file) int { return strings.Compare(a.Path, b.Path) })
	requested, left := 0, int64(maxCode)
	for _, f := range specs {
		leaveOut := func(reason string) {
			one := session.CodeFile{Path: f.Path, Reason: reason}
			read.LeftOut = append(read.LeftOut, one)
			read.UnreadSpecs = append(read.UnreadSpecs, one)
		}
		switch {
		case isSecret(f.Path):
			leaveOut("It can hold secrets.")
			continue
		case !strings.HasPrefix(f.Mode, "100"):
			leaveOut("It is a symlink.")
			continue
		case !specFile.MatchString(f.Path):
			leaveOut("The folder of a specification has only small letters, digits and hyphens in its name.")
			continue
		case f.Size > maxCodeFile:
			leaveOut("It is larger than 40,000 bytes.")
			continue
		case requested == MaxCodeFiles:
			leaveOut("At most 12 specifications are read.")
			continue
		case f.Size > left:
			leaveOut("At most 120,000 bytes of specifications are read.")
			continue
		}
		requested++
		data, err := c.readFileAt(ctx, repo, f.Path, read.Commit)
		if err != nil {
			return err
		}
		if int64(len(data)) > min(maxCodeFile, left) {
			return c.fail(fmt.Sprintf("read the file %q of %s", f.Path, repo), 0, "the file is larger than GitHub said")
		}
		left -= int64(len(data))
		if bytes.IndexByte(data, 0) >= 0 || !utf8.Valid(data) {
			leaveOut("It is not a text in UTF-8.")
			continue
		}
		read.Specs = append(read.Specs, session.RepoFile{Path: f.Path, Text: cleanText(string(data))})
	}
	return nil
}

// readFileAt returns a file as it is in a commit. ReadFile does this for the default branch.
func (c *Client) readFileAt(ctx context.Context, repo, name, commit string) ([]byte, error) {
	r := request{what: fmt.Sprintf("read the file %q of %s", name, repo), method: http.MethodGet, accept: acceptRaw}
	parts := strings.Split(name, "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, c.fail(r.what, 0, "this is not a path inside a repo")
		}
		parts[i] = url.PathEscape(part)
	}
	var err error
	if r.path, err = repoPath(repo, "/contents/"+strings.Join(parts, "/")+"?ref="+url.QueryEscape(commit)); err != nil {
		return nil, c.fail(r.what, 0, err.Error())
	}
	a, err := c.send(ctx, r)
	if err != nil {
		return nil, err
	}
	if a.bodyErr != nil {
		return nil, c.unreadable(r, a, a.bodyErr)
	}
	return a.body, nil
}
