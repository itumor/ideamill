package github

import (
	"errors"
	"net/http"
	"testing"
)

func TestRepoIsPublic(t *testing.T) {
	for _, tt := range []struct {
		name, body   string
		status       int
		public, fail bool
	}{
		{"public", `{"private": false}`, 200, true, false},
		{"private", `{"private": true}`, 200, false, false},
		{"internal", `{"private": true, "visibility": "internal"}`, 200, false, false},
		{"missing field", `{"default_branch": "main"}`, 200, false, true},
		{"null", `{"private": null}`, 200, false, true},
		{"no JSON", `hello`, 200, false, true},
		{"not there", `{"message": "Not Found"}`, 404, false, true},
		{"broken", ``, 500, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, _ := start(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/repos/octo/demo" {
					t.Errorf("%s %s", r.Method, r.URL.Path)
				}
				answerWith(tt.status, tt.body)(w, r)
			})
			got, err := c.IsPublic(t.Context(), testRepo)
			if got != tt.public || (err != nil) != tt.fail {
				t.Errorf("got %v, %v", got, err)
			}
			if errors.Is(err, ErrNoRepo) != (tt.status == 404) {
				t.Errorf("error %v", err)
			}
		})
	}
	c, _ := start(t, func(http.ResponseWriter, *http.Request) { t.Error("a bad name was sent") })
	if _, err := c.IsPublic(t.Context(), "octo/.."); err == nil {
		t.Error("a bad name has no error")
	}
}
