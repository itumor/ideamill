package session

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestReopenKeepsPublication(t *testing.T) {
	data := t.TempDir()
	s := open(t, data)
	made := create(t, s, "Ideas")
	want, err := s.Update(made.ID, func(x *Session) error {
		x.Approvals["abc"] = now()
		x.Issues["list"] = Issue{Repo: "octo/demo", Number: 7, ID: 1 << 40, Hash: "old", Sending: "new"}
		x.Issues["pending"] = Issue{Repo: "octo/demo", Sending: "new"}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for key, at := range want.Approvals {
		requireFilled(t, "Approvals."+key, reflect.ValueOf(at))
	}
	requireFilled(t, "Issues.list", reflect.ValueOf(want.Issues["list"]))

	got, err := open(t, data).Get(made.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Approvals) != 1 || len(got.Issues) != 2 || !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestOlderFileWithoutPublication(t *testing.T) {
	s := open(t, t.TempDir())
	id := create(t, s, "old").ID
	file, err := os.ReadFile(s.path(id))
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(file, &fields); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"approvals", "issues"} {
		if strings.TrimSpace(string(fields[name])) != "{}" {
			t.Errorf("a new session has %s %s, want an empty object", name, fields[name])
		}
		delete(fields, name)
	}
	if file, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.path(id), file, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(id); err != nil {
		t.Fatal(err)
	}
	got, err := s.Update(id, func(x *Session) error {
		x.Approvals = map[string]time.Time{"abc": now()}
		return nil
	})
	if err != nil || len(got.Approvals) != 1 {
		t.Errorf("got %+v, %v", got, err)
	}
}
