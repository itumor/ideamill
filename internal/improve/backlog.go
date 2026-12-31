package improve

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
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

var (
	// ErrBadID means that a text is not the id of a proposal.
	ErrBadID = errors.New("not the id of a proposal")
	// ErrNotFound means that there is no proposal with that id.
	ErrNotFound = errors.New("proposal not found")
	// ErrBadState means that a person can only accept or reject a proposal.
	ErrBadState = errors.New("a proposal can only be accepted or rejected")
	// ErrNoReason means that a proposal was to be rejected without a reason, or with one that is too long.
	ErrNoReason = fmt.Errorf("a rejected proposal needs a reason of at most %d characters", MaxReason)
	// ErrRejected means that a rejected proposal has to be taken back before anything else is decided.
	ErrRejected = errors.New("the proposal is rejected")
	// ErrAccepted means that the proposal has a session already, so it cannot be decided anew.
	ErrAccepted = errors.New("the proposal is accepted")
)

const fileName = "backlog.json"

// Backlog keeps all proposals in one file, together with the sources that were looked at. It is safe for concurrent
// use. The locks live in memory, so only one Backlog may write to a data folder at a time.
type Backlog struct {
	dir     string
	mu      sync.Mutex    // guards changes of the file
	running chan struct{} // holds an element while Propose works
}

// content is what the file holds.
type content struct {
	Looks     int               `json:"looks"`     // how often a model looked at sources
	Looked    map[string]looked `json:"looked"`    // session id/source id -> what was looked at, also without a proposal
	Proposals []Proposal        `json:"proposals"` // the oldest first
}

type looked struct {
	First int    `json:"first"`  // number of the first look at this source
	Hash  string `json:"sha256"` // of what it said at the last look
}

// Open opens the folder "backlog" below dataDir and creates it if it is missing.
func Open(dataDir string) (*Backlog, error) {
	dir := filepath.Join(dataDir, "backlog")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create backlog folder: %w", err)
	}
	// The folder may be older than this program and open to others.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("protect backlog folder: %w", err)
	}
	if err := syncDir(dataDir); err != nil {
		return nil, fmt.Errorf("sync data folder: %w", err)
	}
	return &Backlog{dir: dir, running: make(chan struct{}, 1)}, nil
}

// List returns all proposals, the oldest first.
func (b *Backlog) List() ([]Proposal, error) {
	c, err := b.load()
	if err != nil {
		return nil, err
	}
	return c.Proposals, nil
}

// Decide sets a proposal to StateAccepted or StateRejected and returns it. A person can change their mind.
func (b *Backlog) Decide(id, state string) (Proposal, error) {
	if !validID(id) {
		return Proposal{}, fmt.Errorf("%w: %.40q", ErrBadID, id)
	}
	if state != StateAccepted && state != StateRejected {
		return Proposal{}, fmt.Errorf("%w: %.40q", ErrBadState, state)
	}
	return b.decide(id, func(p *Proposal) error {
		p.decided(state, "")
		return nil
	})
}

// Accept lets open make the session of a proposal, or find the one that it has already, and notes the id that open
// returns. Nobody else decides meanwhile, so two clicks cannot open two sessions. If the program ends between the two
// steps, the next call comes to open again. open must not call the backlog, because that would wait for itself.
func (b *Backlog) Accept(id string, open func(Proposal) (sessionID string, err error)) (Proposal, error) {
	return b.decide(id, func(p *Proposal) error {
		if p.State == StateRejected {
			return ErrRejected
		}
		started, err := open(*p)
		if err != nil {
			return err
		}
		if p.State != StateAccepted {
			p.decided(StateAccepted, "")
		}
		p.Started = started
		return nil
	})
}

// Reject keeps the proposal with the reason of the person. Rejecting it again replaces the reason.
func (b *Backlog) Reject(id, why string) (Proposal, error) {
	why = strings.TrimSpace(why)
	if why == "" || utf8.RuneCountInString(why) > MaxReason {
		return Proposal{}, ErrNoReason
	}
	return b.decide(id, func(p *Proposal) error {
		if p.State == StateAccepted {
			return ErrAccepted
		}
		p.decided(StateRejected, why)
		return nil
	})
}

// PutOff keeps the proposal for later.
func (b *Backlog) PutOff(id string) (Proposal, error) {
	return b.decide(id, func(p *Proposal) error {
		switch p.State {
		case StateAccepted:
			return ErrAccepted
		case StateRejected:
			return ErrRejected
		}
		p.decided(StateLater, "")
		return nil
	})
}

// TakeBack makes a proposal that was rejected or put off an open one again.
func (b *Backlog) TakeBack(id string) (Proposal, error) {
	return b.decide(id, func(p *Proposal) error {
		if p.State == StateAccepted {
			return ErrAccepted
		}
		p.State, p.Why, p.Decided = StateProposed, "", nil
		return nil
	})
}

func (p *Proposal) decided(state, why string) {
	at := now()
	p.State, p.Why, p.Decided = state, why, &at
}

// decide lets edit change one proposal, under the lock, and returns it. After an error nothing is written.
func (b *Backlog) decide(id string, edit func(*Proposal) error) (Proposal, error) {
	if !validID(id) {
		return Proposal{}, fmt.Errorf("%w: %.40q", ErrBadID, id)
	}
	var decided Proposal
	err := b.change(func(c *content) error {
		i := slices.IndexFunc(c.Proposals, func(p Proposal) bool { return p.ID == id })
		if i < 0 {
			return fmt.Errorf("proposal %s: %w", id, ErrNotFound)
		}
		if err := edit(&c.Proposals[i]); err != nil {
			return fmt.Errorf("proposal %s: %w", id, err)
		}
		decided = c.Proposals[i]
		return nil
	})
	if err != nil {
		return Proposal{}, err
	}
	return decided, nil
}

// change lets edit change the content and writes it back, under the lock. After an error nothing is written.
func (b *Backlog) change(edit func(*content) error) error {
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
func (b *Backlog) load() (*content, error) {
	c := &content{}
	data, err := os.ReadFile(filepath.Join(b.dir, fileName))
	switch {
	case errors.Is(err, fs.ErrNotExist): // nothing was proposed yet
	case err != nil:
		return nil, fmt.Errorf("read the backlog: %w", err)
	default:
		if err := json.Unmarshal(data, c); err != nil {
			return nil, fmt.Errorf("backlog file %q is broken: %w", fileName, err)
		}
	}
	if c.Looked == nil {
		c.Looked = map[string]looked{}
	}
	if c.Proposals == nil {
		c.Proposals = []Proposal{}
	}
	return c, nil
}

// write replaces the file as a whole: whoever reads it, also after a crash, sees the old or the new content and never
// a part. The caller holds the lock.
func (b *Backlog) write(c *content) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("write the backlog: %w", err)
		}
	}()
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	// CreateTemp uses mode 0600, and the rename keeps it.
	tmp, err := os.CreateTemp(b.dir, ".backlog-*.tmp")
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

// validID accepts exactly 16 lowercase hex digits, as for a session.
func validID(id string) bool {
	for i := 0; i < len(id); i++ {
		if c := id[i]; (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return len(id) == 16
}

func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("make the id of a proposal: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// now has no monotonic part, so a time is the same after it was read from the file.
func now() time.Time { return time.Now().UTC().Round(0) }
