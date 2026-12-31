package jira

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"time"
)

func TestLimit(t *testing.T) {
	for _, tt := range []struct {
		name  string
		after string // of the header Retry-After
		times int    // how often the server refuses
		waits []time.Duration
		fails bool
	}{
		{"seconds", "7", 1, []time.Duration{7 * time.Second}, false},
		{"zero", "0", 2, []time.Duration{time.Second, time.Second}, false},
		{"nothing said", "", 1, []time.Duration{time.Minute}, false},
		{"too long", "3600", 1, nil, true},
		{"never ends", "40", 9, []time.Duration{40 * time.Second}, true},
	} {
		calls := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if calls++; calls > tt.times {
				io.WriteString(w, `{"deploymentType": "Cloud"}`)
				return
			}
			w.Header().Set("Retry-After", tt.after)
			w.WriteHeader(http.StatusTooManyRequests)
		}))
		c, err := New("fake", WithBaseURL(server.URL))
		if err != nil {
			t.Fatal(err)
		}
		var waits []time.Duration
		c.sleep = func(_ context.Context, d time.Duration) error { waits = append(waits, d); return nil }
		_, err = c.isCloud(t.Context())
		if errors.Is(err, ErrLimit) != tt.fails || (err != nil) != tt.fails || !reflect.DeepEqual(waits, tt.waits) {
			t.Errorf("%s: waited %v, got %v", tt.name, waits, err)
		}
		server.Close()
	}
}
