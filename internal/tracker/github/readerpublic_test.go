package github

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The card of a Quick start asks with a Reader, which cannot write and needs no token.
func TestReaderSaysWhoCanRead(t *testing.T) {
	for _, tt := range []struct {
		name, body, token string
		status            int
		public, fail      bool
	}{
		{"public without a token", `{"private": false}`, "", 200, true, false},
		{"private", `{"private": true}`, testToken, 200, false, false},
		{"not said", `{}`, testToken, 200, false, true},
		{"not there", `{"message": "Not Found"}`, "", 404, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || (r.Header.Get("Authorization") != "") != (tt.token != "") {
					t.Errorf("%s with the header %q", r.Method, r.Header.Get("Authorization"))
				}
				answerWith(tt.status, tt.body)(w, r)
			}))
			defer server.Close()
			reader, err := NewReader(tt.token, WithBaseURL(server.URL))
			if err != nil {
				t.Fatal(err)
			}
			public, err := reader.IsPublic(t.Context(), testRepo)
			if public != tt.public || (err != nil) != tt.fail || errors.Is(err, ErrNoRepo) != (tt.status == 404) {
				t.Errorf("got %v, %v", public, err)
			}
		})
	}
}
