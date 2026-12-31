package lessons

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"time"
)

var (
	// ErrNotFound means that there is no rule with that id.
	ErrNotFound = errors.New("rule not found")
	// ErrFull means that MaxAccepted rules are accepted already.
	ErrFull = fmt.Errorf("%d rules are accepted already", MaxAccepted)
	// ErrAccepted means that an accepted rule can only be turned off.
	ErrAccepted = errors.New("the rule is accepted")
	// ErrNotAccepted means that a rule cannot be turned off, because it is not on.
	ErrNotAccepted = errors.New("the rule is not accepted")
)

const fileName = "lessons.json"

// Book keeps all rules in one file. It is safe for concurrent use. The lock lives in memory, so only one Book may write
// to a data folder at a time.
type Book struct {
	dir string
	mu  sync.Mutex // guards changes of the file
}

// content is what the file holds.
type content struct {
	Rules []Rule `json:"rules"` // the oldest first
}

// Open opens the rules in dataDir and creates the folder if it is missing.
func Open(dataDir string) (*Book, error) {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create the data folder: %w", err)
	}
	return &Book{dir: dataDir}, nil
}

// List returns all rules, the oldest first.
func (b *Book) List() ([]Rule, error) {
	c, err := b.load()
	if err != nil {
		return nil, err
	}
	return c.Rules, nil
}

// Active returns the rules that count for a new plan: the accepted ones, at most MaxAccepted.
func (b *Book) Active() ([]Rule, error) {
	all, err := b.List()
	if err != nil {
		return nil, err
	}
	active := slices.DeleteFunc(all, func(r Rule) bool { return r.State != StateAccepted })
	return active[:min(len(active), MaxAccepted)], nil // a person can have changed the file
}

// Accept lets a rule count from the next plan on, also one that was rejected or turned off.
func (b *Book) Accept(id string) (Rule, error) {
	return b.decide(id, StateAccepted, func(c *content, _ Rule) error {
		accepted := 0
		for _, other := range c.Rules {
			if other.State == StateAccepted {
				accepted++
			}
		}
		if accepted >= MaxAccepted {
			return ErrFull
		}
		return nil
	})
}

// Reject keeps a rule that nobody wants, so that it is not proposed again.
func (b *Book) Reject(id string) (Rule, error) {
	return b.decide(id, StateRejected, func(_ *content, r Rule) error {
		if r.State != StateProposed {
			return ErrAccepted // or it was once, and is turned off
		}
		return nil
	})
}

// TurnOff takes an accepted rule out of the next plans. It stays in the list and can be accepted again.
func (b *Book) TurnOff(id string) (Rule, error) {
	return b.decide(id, StateOff, func(_ *content, r Rule) error {
		if r.State != StateAccepted {
			return ErrNotAccepted
		}
		return nil
	})
}

// decide gives a rule the state unless allowed refuses it. Deciding the same again changes nothing.
func (b *Book) decide(id, state string, allowed func(*content, Rule) error) (Rule, error) {
	var decided Rule
	err := b.change(func(c *content) error {
		i := slices.IndexFunc(c.Rules, func(r Rule) bool { return r.ID == id })
		if i < 0 {
			return fmt.Errorf("rule %.40q: %w", id, ErrNotFound)
		}
		if r := &c.Rules[i]; r.State != state {
			if err := allowed(c, *r); err != nil {
				return fmt.Errorf("rule %s: %w", id, err)
			}
			at := now()
			r.State, r.Decided = state, &at
		}
		decided = c.Rules[i]
		return nil
	})
	if err != nil {
		return Rule{}, err
	}
	return decided, nil
}

// change lets edit change the content and writes it back, under the lock. After an error nothing is written.
func (b *Book) change(edit func(*content) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	c, err := b.load()
	if err != nil {
		return err
	}
	if err := edit(c); err != nil {
		return err
	}
	return b.write(c)
}

// load needs no lock, because the file is only ever replaced as a whole.
func (b *Book) load() (*content, error) {
	c := &content{}
	data, err := os.ReadFile(filepath.Join(b.dir, fileName))
	switch {
	case errors.Is(err, fs.ErrNotExist): // nothing was proposed yet
	case err != nil:
		return nil, fmt.Errorf("read the rules: %w", err)
	default:
		if err := json.Unmarshal(data, c); err != nil {
			return nil, fmt.Errorf("the file %q is broken: %w", fileName, err)
		}
	}
	if c.Rules == nil {
		c.Rules = []Rule{}
	}
	return c, nil
}

// write replaces the file as a whole: whoever reads it, also after a crash, sees the old or the new content and never
// a part. The caller holds the lock.
func (b *Book) write(c *content) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("write the rules: %w", err)
		}
	}()
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// CreateTemp uses mode 0600, and the rename keeps it.
	tmp, err := os.CreateTemp(b.dir, ".lessons-*.tmp")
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
		err = os.Rename(tmp.Name(), filepath.Join(b.dir, fileName))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return syncDir(b.dir)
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

func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("make the id of a rule: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// now has no monotonic part, so a time is the same after it was read from the file.
func now() time.Time { return time.Now().UTC().Round(0) }
