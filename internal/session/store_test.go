package session

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/plan"
)

func open(t *testing.T, data string) *Store {
	t.Helper()
	s, err := NewStore(data)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func create(t *testing.T, s *Store, title string) *Session {
	t.Helper()
	sess, err := s.Create(title, "guided", "")
	if err != nil {
		t.Fatal(err)
	}
	return sess
}

// requireFilled fails for every zero field, so that a new field cannot be forgotten in the test.
func requireFilled(t *testing.T, path string, v reflect.Value) {
	t.Helper()
	if v.IsZero() || v.Kind() == reflect.Slice && v.Len() == 0 {
		t.Errorf("%s is empty: fill it in this test", path)
		return
	}
	switch v.Kind() {
	case reflect.Pointer:
		requireFilled(t, path, v.Elem())
	case reflect.Slice:
		for i := range v.Len() {
			requireFilled(t, fmt.Sprintf("%s[%d]", path, i), v.Index(i))
		}
	case reflect.Struct:
		if v.Type() == reflect.TypeFor[time.Time]() {
			return
		}
		for i := range v.NumField() {
			requireFilled(t, path+"."+v.Type().Field(i).Name, v.Field(i))
		}
	}
}

func TestReopenKeepsEveryField(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made, err := s.Create("Ideas", "assisted", "owner/name")
	if err != nil {
		t.Fatal(err)
	}
	if made.Stage != StageInterview || made.Mode != "assisted" || made.Repo != "owner/name" {
		t.Errorf("created session is wrong: %+v", made)
	}
	if got, err := open(t, data).Get(made.ID); err != nil || !reflect.DeepEqual(got, made) {
		t.Fatalf("after create: got %+v, %v\nwant %+v", got, err, made)
	}

	want, err := s.Update(made.ID, func(x *Session) error {
		x.Title = "Ideas <b>&\n\"ä\" 💡"
		x.Stage = StagePlanned
		x.Archived = true
		x.Messages = []Message{
			{Role: "person", Text: "I want a list", At: now()},
			{Role: "ideamill", Text: "For whom?", At: now()},
		}
		x.Questions = []Question{{ID: "q1", Title: "Users", Text: "Who?", Recommended: "Only you"}}
		x.Brief = Brief{
			Problem: "problem", Users: "users", Outcome: "outcome",
			InScope: []string{"in"}, OutOfScope: []string{"out"}, Constraints: []string{"constraint"},
			Decisions:   []Decision{{What: "what", Why: "why"}},
			Assumptions: []string{"assumption"}, Risks: []string{"risk"},
			Terms: []Term{{Name: "name", Meaning: "meaning"}},
		}
		x.Plan = &plan.Plan{
			Summary:    "summary",
			Milestones: []plan.Milestone{{Key: "m1", Title: "title", Goal: "goal"}},
			Epics:      []plan.Epic{{Key: "e1", Title: "title", Goal: "goal", Milestone: "m1"}},
			Tickets: []plan.Ticket{{
				Key: "t1", Epic: "e1", Title: "title", Goal: "goal",
				Build: []string{"build"}, Acceptance: []string{"acceptance"}, Tests: []string{"test"},
				NotIn: []string{"not in"}, After: []string{"t0"}, Risk: "low",
				Open: []string{"open"}, Covers: []string{"in"},
			}},
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	requireFilled(t, "Session", reflect.ValueOf(*want))

	got, err := open(t, data).Get(made.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestLeftoverTempFileIsIgnored(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	want := create(t, s, "kept")
	// What a program leaves that was killed while it wrote.
	left := filepath.Join(s.dir, "."+want.ID+"-123.tmp")
	if err := os.WriteFile(left, []byte(`{"id":"`+want.ID+`","ti`), 0o600); err != nil {
		t.Fatal(err)
	}

	s = open(t, data)
	list, err := s.List()
	if err != nil || len(list) != 1 || !reflect.DeepEqual(list[0], want) {
		t.Errorf("list: got %+v, %v", list, err)
	}
	if got, err := s.Get(want.ID); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("get: got %+v, %v", got, err)
	}
	if _, err := s.Update(want.ID, func(x *Session) error { x.Title = "new"; return nil }); err != nil {
		t.Errorf("update: %v", err)
	}
}

func TestConcurrentUpdates(t *testing.T) {
	const writers = 20
	s := open(t, t.TempDir())
	id := create(t, s, "shared").ID

	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := range writers {
		wg.Go(func() {
			<-start
			_, err := s.Update(id, func(x *Session) error {
				x.Messages = append(x.Messages, Message{Role: "person", Text: fmt.Sprint(i), At: now()})
				return nil
			})
			if err != nil {
				t.Errorf("update %d: %v", i, err)
			}
			// A reader never sees half a file.
			if _, err := s.List(); err != nil {
				t.Errorf("list: %v", err)
			}
		})
	}
	close(start)
	wg.Wait()

	got, err := s.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, m := range got.Messages {
		seen[m.Text] = true
	}
	if len(got.Messages) != writers || len(seen) != writers {
		t.Errorf("got %d messages, %d different, want %d", len(got.Messages), len(seen), writers)
	}
}

func TestBadIDTouchesNoFile(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	outside := filepath.Join(data, "x.json")
	const content = `{"id":"../x","title":"outside"}`
	if err := os.WriteFile(outside, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	// Without the folder every access to a file gives another error than ErrBadID.
	if err := os.Remove(s.dir); err != nil {
		t.Fatal(err)
	}

	for _, id := range []string{
		"", ".", "..", "../x", "/etc/passwd", `..\x`,
		"0123456789abcde", "0123456789abcdef0", "0123456789ABCDEF", "0123456789abcdeg",
		"../../0123456789", "0123456789abcde/", "0123456789abcde\x00", "0123456789abcdef\n",
	} {
		t.Run(fmt.Sprintf("%q", id), func(t *testing.T) {
			if _, err := s.Get(id); !errors.Is(err, ErrBadID) {
				t.Errorf("get: got %v, want ErrBadID", err)
			}
			_, err := s.Update(id, func(*Session) error {
				t.Error("the update function was called")
				return nil
			})
			if !errors.Is(err, ErrBadID) {
				t.Errorf("update: got %v, want ErrBadID", err)
			}
		})
	}

	if got, err := os.ReadFile(outside); err != nil || string(got) != content {
		t.Errorf("file outside the folder changed: %q, %v", got, err)
	}
	if _, err := os.Stat(s.dir); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("session folder was touched: %v", err)
	}
}

func TestBrokenFileIsNamedAndOthersList(t *testing.T) {
	s := open(t, t.TempDir())
	first, second := create(t, s, "first"), create(t, s, "second")
	broken := map[string]string{
		"00000000000000aa.json": `{"id":"00000000000000aa","title":`,
		"00000000000000bb.json": ``,
		"00000000000000cc.json": `{"id":"` + first.ID + `"}`,
		"notes.json":            `{}`,
	}
	for name, content := range broken {
		if err := os.WriteFile(filepath.Join(s.dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	list, err := s.List()
	if err == nil {
		t.Fatal("broken files were not reported")
	}
	for name := range broken {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error does not name %s: %v", name, err)
		}
	}
	if strings.Contains(err.Error(), second.ID) {
		t.Errorf("error names a good file: %v", err)
	}
	if len(list) != 2 {
		t.Errorf("got %d sessions, want 2", len(list))
	}

	const id = "00000000000000aa"
	if _, err := s.Get(id); err == nil || !strings.Contains(err.Error(), id+".json") {
		t.Errorf("get does not name the broken file: %v", err)
	}
	if _, err := s.Update(id, func(*Session) error { return nil }); err == nil {
		t.Error("a broken file was updated")
	}
	if got, err := os.ReadFile(filepath.Join(s.dir, id+".json")); err != nil || string(got) != broken[id+".json"] {
		t.Errorf("broken file changed: %q, %v", got, err)
	}
}

func TestFileModes(t *testing.T) {
	data := filepath.Join(t.TempDir(), "data")
	dir := filepath.Join(data, "sessions")
	// A folder that was open to others before is closed.
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	s := open(t, data)
	id := create(t, s, "private").ID
	check := func(path string, want fs.FileMode) {
		t.Helper()
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if got := info.Mode().Perm(); got != want {
			t.Errorf("%s has mode %o, want %o", path, got, want)
		}
	}
	check(dir, 0o700)
	check(s.path(id), 0o600)
	if _, err := s.Update(id, func(*Session) error { return nil }); err != nil {
		t.Fatal(err)
	}
	check(s.path(id), 0o600)

	fresh := open(t, filepath.Join(t.TempDir(), "new"))
	check(fresh.dir, 0o700)
}

func TestListNewestFirst(t *testing.T) {
	s := open(t, t.TempDir())
	if list, err := s.List(); err != nil || list == nil || len(list) != 0 {
		t.Errorf("empty folder: got %v, %v", list, err)
	}
	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, x := range []struct {
		id  string
		day int
	}{{"00000000000000aa", 1}, {"00000000000000bb", 3}, {"00000000000000cc", 2}} {
		if err := s.write(&Session{ID: x.id, Created: base.AddDate(0, 0, x.day)}); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.List()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, x := range list {
		got = append(got, x.ID)
	}
	if want := []string{"00000000000000bb", "00000000000000cc", "00000000000000aa"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestFailedUpdateChangesNothing(t *testing.T) {
	s := open(t, t.TempDir())
	want := create(t, s, "old")
	stop := errors.New("stop")
	_, err := s.Update(want.ID, func(x *Session) error {
		x.Title = "new"
		return stop
	})
	if !errors.Is(err, stop) {
		t.Errorf("got %v, want the error of the function", err)
	}
	if got, err := s.Get(want.ID); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, %v\nwant %+v", got, err, want)
	}
}

func TestUpdateKeepsIDAndCreated(t *testing.T) {
	s := open(t, t.TempDir())
	old := create(t, s, "one")
	got, err := s.Update(old.ID, func(x *Session) error {
		x.ID, x.Created, x.Updated = "../x", time.Time{}, time.Time{}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got.ID != old.ID || !got.Created.Equal(old.Created) || got.Updated.Before(old.Updated) {
		t.Errorf("got %+v, want id and created of %+v", got, old)
	}
}

func TestMissingSession(t *testing.T) {
	s := open(t, t.TempDir())
	const id = "0123456789abcdef"
	if _, err := s.Get(id); !errors.Is(err, ErrNotFound) {
		t.Errorf("get: got %v, want ErrNotFound", err)
	}
	if _, err := s.Update(id, func(*Session) error { return nil }); !errors.Is(err, ErrNotFound) {
		t.Errorf("update: got %v, want ErrNotFound", err)
	}
}
