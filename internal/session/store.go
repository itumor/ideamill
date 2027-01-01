package session

import (
	"cmp"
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

	"github.com/itumor/ideamill/internal/plan"
)

var (
	// ErrBadID means that a text is not a session id. No file was touched.
	ErrBadID = errors.New("not a session id")
	// ErrNotFound means that there is no session with that id.
	ErrNotFound = errors.New("session not found")
)

const fileExt = ".json"

// Store keeps each session in one file. It is safe for concurrent use.
// The locks live in memory, so only one Store may write to a data folder at a time.
type Store struct {
	dir string

	mu    sync.Mutex // guards locks
	locks map[string]*sync.Mutex
}

// NewStore opens the folder "sessions" below dataDir and creates it if it is missing.
func NewStore(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "sessions")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create session folder: %w", err)
	}
	// The folder may be older than this program and open to others.
	if err := os.Chmod(dir, 0o700); err != nil {
		return nil, fmt.Errorf("protect session folder: %w", err)
	}
	if err := syncDir(dataDir); err != nil {
		return nil, fmt.Errorf("sync data folder: %w", err)
	}
	return &Store{dir: dir, locks: make(map[string]*sync.Mutex)}, nil
}

// Create writes a new, empty session in the stage "interview" and returns it.
func (s *Store) Create(title, mode, repo string) (*Session, error) {
	return s.create(title, mode, repo, map[string]Start{})
}

// CreateFrom is Create for a session that begins with the accepted proposal with that id. The start is in the file from
// the first write on, so there is never such a session that FindStart does not find.
func (s *Store) CreateFrom(title, mode, repo, proposal string, start Start) (*Session, error) {
	return s.create(title, mode, repo, map[string]Start{proposal: start})
}

// FindStart returns the session that began with the proposal, or ErrNotFound. Broken files are left out and named in
// the error, as in List; the session is not nil if it was found all the same.
func (s *Store) FindStart(proposal string) (*Session, error) {
	list, err := s.List()
	if list == nil {
		return nil, err
	}
	for _, sess := range list {
		if _, ok := sess.Start[proposal]; ok {
			return sess, err
		}
	}
	return nil, errors.Join(fmt.Errorf("session of the proposal %.40q: %w", proposal, ErrNotFound), err)
}

func (s *Store) create(title, mode, repo string, start map[string]Start) (*Session, error) {
	id, err := newID()
	if err != nil {
		return nil, err
	}
	defer s.lock(id)()

	if err := s.exists(id); err == nil {
		return nil, fmt.Errorf("create session %s: %w", id, fs.ErrExist)
	} else if !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	now := now()
	sess := &Session{
		ID:        id,
		Title:     title,
		Stage:     StageInterview,
		Mode:      mode,
		Repo:      repo,
		Created:   now,
		Updated:   now,
		Messages:  []Message{},
		Questions: []Question{},
		Brief: Brief{
			InScope:     []string{},
			OutOfScope:  []string{},
			Constraints: []string{},
			Decisions:   []Decision{},
			Assumptions: []string{},
			Risks:       []string{},
			Terms:       []Term{},
		},
		Approvals: map[string]time.Time{},
		Issues:    map[string]Issue{},
		Repos:     map[string]RepoContent{},
		Quotes:    map[string]Quote{},

		Specifications: map[string]Specification{},
		Progress:       map[string]Progress{},
		Code:           map[string]Code{},
		Specs:          map[string]plan.Spec{},
		LastScenarios:  map[string]int{},
		Feedback:       map[string]Feedback{},
		Proposal:       map[string][]ProposalEntry{},
		Start:          start,
		DesignCode:     map[string]DesignCode{},
		Checks:         map[string]Check{},
		TakenOut:       map[string]TakenOut{},
		Reviews:        map[string]Review{},
		Revisions:      map[string]Revision{},
		Reports:        map[string]Report{},
		DesignEdits:    map[string][]string{},
		Quick:          map[string]Quick{},
		QuickInputs:    map[string]QuickInput{},
		NoRequirement:  map[string]NoRequirement{},
		QuickText:      map[string]string{},
		Settled:        map[string]Settled{},
		QuickChanges:   map[string]QuickChange{},
		PlainQuestions: map[string]PlainQuestion{},
		Refused:        map[string]string{},
		Details:        map[string]Detail{},
		CreatedRepos:   map[string]CreatedRepo{},
		Followed:       map[string]string{},

		Recommendations: map[string]Recommendation{},
		SameQuestions:   map[string][]string{},
		PointNotes:      map[string]PointNote{},
		AnswerDecisions: map[string]AnswerDecision{},
		SmallChoices:    map[string]string{},
	}
	if err := s.write(sess); err != nil {
		return nil, err
	}
	return sess, nil
}

// Get reads one session. It needs no lock, because a file is only ever replaced as a whole.
func (s *Store) Get(id string) (*Session, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	return s.read(id)
}

// List returns all sessions, the newest first by the time they were created.
// If some files are broken, it returns the good sessions together with an error
// that names each broken file. The list is nil only if the folder cannot be read.
func (s *Store) List() ([]*Session, error) {
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	sessions := []*Session{}
	var broken []error
	for _, e := range entries {
		// This also skips temporary files that a killed program left behind.
		id, ok := strings.CutSuffix(e.Name(), fileExt)
		if !ok {
			continue
		}
		if err := checkID(id); err != nil {
			broken = append(broken, fmt.Errorf("session file %q: %w", e.Name(), err))
			continue
		}
		sess, err := s.read(id)
		if err != nil {
			broken = append(broken, err)
			continue
		}
		sessions = append(sessions, sess)
	}
	slices.SortFunc(sessions, func(a, b *Session) int {
		return cmp.Or(b.Created.Compare(a.Created), cmp.Compare(a.ID, b.ID))
	})
	return sessions, errors.Join(broken...)
}

// Update reads a session, lets change edit it and writes it back, all under the lock
// of that session. If change returns an error, nothing is written and that error comes back.
// The store sets ID, Created and Updated itself. change must not call Update for the same
// session, because that would wait for itself.
func (s *Store) Update(id string, change func(*Session) error) (*Session, error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	// Check first, so that unknown ids do not fill the map of locks.
	if err := s.exists(id); err != nil {
		return nil, err
	}
	defer s.lock(id)()

	sess, err := s.read(id)
	if err != nil {
		return nil, err
	}
	created := sess.Created
	if err := change(sess); err != nil {
		return nil, fmt.Errorf("update session %s: %w", id, err)
	}
	sess.ID, sess.Created, sess.Updated = id, created, now()
	if err := s.write(sess); err != nil {
		return nil, err
	}
	return sess, nil
}

// lock takes the lock of one session and returns the function that releases it.
func (s *Store) lock(id string) (unlock func()) {
	s.mu.Lock()
	l := s.locks[id]
	if l == nil {
		l = new(sync.Mutex)
		s.locks[id] = l
	}
	s.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// path needs an id that checkID accepted.
func (s *Store) path(id string) string { return filepath.Join(s.dir, id+fileExt) }

func (s *Store) exists(id string) error {
	_, err := os.Lstat(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("session %s: %w", id, ErrNotFound)
	}
	if err != nil {
		return fmt.Errorf("look for session %s: %w", id, err)
	}
	return nil
}

func (s *Store) read(id string) (*Session, error) {
	data, err := os.ReadFile(s.path(id))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("session %s: %w", id, ErrNotFound)
	}
	name := id + fileExt
	if err != nil {
		return nil, fmt.Errorf("session file %q: %w", name, err)
	}
	var sess Session
	if err := json.Unmarshal(data, &sess); err != nil {
		return nil, fmt.Errorf("session file %q is broken: %w", name, err)
	}
	if sess.ID != id {
		return nil, fmt.Errorf("session file %q is broken: it holds the id %q", name, sess.ID)
	}
	if sess.Statements == nil { // a file of an older version
		sess.NumberStatements(NoMessage, nil)
	}
	sess.decideOldAnswers()
	return &sess, nil
}

// write replaces the file of a session as a whole: whoever reads it, also after a
// crash, sees the old or the new content and never a part. The caller holds the lock.
// Whatever changed the brief or the repo, its statements are numbered here at the latest, and its checks, its decisions
// without a requirement, its careful details, its plain questions, its recommendations, its groups of questions
// and its notes of open points lapse.
func (s *Store) write(sess *Session) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("write session %s: %w", sess.ID, err)
		}
	}()
	sess.NumberStatements(NoMessage, nil)
	sess.forget(func(p Proof) bool { return p.Repo != sess.Repo }) // the code of another repo proves nothing here
	sess.keepNoRequirement()
	sess.NoteDetails(nil) // drops those that do not count any more
	sess.keepNewestRevisions()
	sess.keepNewestReports()
	sess.keepPlainQuestions()
	sess.keepRecommendations()
	sess.keepSameQuestions() // it goes by the recommendations that are left
	sess.keepPointNotes()
	data, err := json.MarshalIndent(sess, "", "  ")
	if err != nil {
		return err
	}
	// CreateTemp uses mode 0600, and the rename keeps it.
	tmp, err := os.CreateTemp(s.dir, "."+sess.ID+"-*.tmp")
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
		err = os.Rename(tmp.Name(), s.path(sess.ID))
	}
	if err != nil {
		return errors.Join(err, os.Remove(tmp.Name()))
	}
	return syncDir(s.dir)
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

// checkID accepts exactly 16 lowercase hex digits, so an id can never lead out of the folder.
func checkID(id string) error {
	ok := len(id) == 16
	for i := 0; ok && i < len(id); i++ {
		c := id[i]
		ok = '0' <= c && c <= '9' || 'a' <= c && c <= 'f'
	}
	if !ok {
		return fmt.Errorf("%w: %.40q", ErrBadID, id)
	}
	return nil
}

func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("make session id: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// now has no monotonic part, so a time is the same after it was read from the file.
func now() time.Time { return time.Now().UTC().Round(0) }
