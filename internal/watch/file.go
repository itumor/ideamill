package watch

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

const fileName = "watch.json"

// content is what the file holds.
type content struct {
	Repos []Repo  `json:"repos"`
	Log   []Entry `json:"log"` // the oldest first; while a look runs, its entry is the last
}

// repo returns the entry of a repo, or nil. Trackers ignore the case of names, so two spellings share one limit.
func (c *content) repo(name string) *Repo {
	i := slices.IndexFunc(c.Repos, func(r Repo) bool { return strings.EqualFold(r.Repo, name) })
	if i < 0 {
		return nil
	}
	return &c.Repos[i]
}

// clone copies everything that an edit can change.
func (c *content) clone() *content {
	next := &content{Repos: slices.Clone(c.Repos), Log: slices.Clone(c.Log)}
	for i := range next.Log {
		next.Log[i].Found = slices.Clone(next.Log[i].Found)
	}
	return next
}

func load(dir string) (*content, error) {
	c := &content{}
	data, err := os.ReadFile(filepath.Join(dir, fileName))
	if errors.Is(err, fs.ErrNotExist) {
		return c, nil // nothing was turned on yet
	}
	if err != nil {
		return nil, fmt.Errorf("read the settings of the looks: %w", err)
	}
	if err := json.Unmarshal(data, c); err != nil {
		return nil, fmt.Errorf("file %q of the looks is broken: %w", fileName, err)
	}
	return c, nil
}

// write replaces the file as a whole, as the backlog does: whoever reads it, also after a crash, sees the old or the new
// content and never a part.
func (c *content) write(dir string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("write the settings and the log of the looks: %w", err)
		}
	}()
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// The folder may be older than this program and open to others.
	if err := os.Chmod(dir, 0o700); err != nil {
		return err
	}
	// CreateTemp uses mode 0600, and the rename keeps it.
	tmp, err := os.CreateTemp(dir, ".watch-*.tmp")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(data, '\n'))
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(tmp.Name(), filepath.Join(dir, fileName))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return errors.Join(syncDir(dir), syncDir(filepath.Dir(dir)))
}

// syncDir makes a new name in a folder survive a power loss.
func syncDir(dir string) error {
	if runtime.GOOS == "windows" {
		return nil // Windows cannot sync a folder.
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	return err
}
