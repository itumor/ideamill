package gitlab

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/itumor/ideamill/internal/tracker/issue"
)

func TestLimit(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	for _, tt := range []struct {
		name   string
		header map[string]string
		times  int // how often the server refuses
		waits  []time.Duration
		fails  bool
	}{
		{"seconds", map[string]string{"Retry-After": "7"}, 1, []time.Duration{7 * time.Second}, false},
		{"zero", map[string]string{"Retry-After": "0"}, 2, []time.Duration{time.Second, time.Second}, false},
		{"reset", map[string]string{"RateLimit-Reset": "1700000020"}, 1, []time.Duration{20 * time.Second}, false},
		{"nothing said", nil, 1, []time.Duration{time.Minute}, false},
		{"too long", map[string]string{"Retry-After": "3600"}, 1, nil, true},
		{"never ends", map[string]string{"Retry-After": "40"}, 9, []time.Duration{40 * time.Second}, true},
	} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			calls++
			if calls > tt.times {
				io.WriteString(w, `{"iid": 1}`)
				return
			}
			for name, value := range tt.header {
				w.Header().Set(name, value)
			}
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		c, err := New("fake", WithBaseURL(server.URL), WithWritePause(0))
		if err != nil {
			t.Fatal(err)
		}
		var waits []time.Duration
		c.now = func() time.Time { return now }
		c.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
		_, err = c.CreateIssue(t.Context(), strings.TrimPrefix(server.URL, "http://")+"/a/b", issue.New{Title: "a"})
		if errors.Is(err, ErrLimit) != tt.fails || (err != nil) != tt.fails || errors.Is(err, ErrOutcomeUnknown) || !reflect.DeepEqual(waits, tt.waits) {
			t.Errorf("%s: waited %v, got %v", tt.name, waits, err)
		}
		server.Close()
	}
}

func TestPauseBetweenWrites(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"iid": 1}`) }))
	defer server.Close()
	c, err := New("fake", WithBaseURL(server.URL))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1_700_000_000, 0)
	var waits []time.Duration
	c.now = func() time.Time { return now }
	c.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
	for range 2 {
		if _, err := c.CreateIssue(t.Context(), strings.TrimPrefix(server.URL, "http://")+"/a/b", issue.New{Title: "a"}); err != nil {
			t.Fatal(err)
		}
	}
	if !reflect.DeepEqual(waits, []time.Duration{time.Second}) {
		t.Errorf("waited %v", waits)
	}
}
