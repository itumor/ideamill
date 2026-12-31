// Package gitlabtest has a GitLab in memory for the tests of other packages. It knows only the calls of
// docs/reference/gitlab-api.md and was written from the documentation, not from a real server.
package gitlabtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

const (
	// Token is the only token that the Server accepts.
	Token = "fake-gitlab"
	// Path is the path of the only project.
	Path = "group/subgroup/project"

	projectID = 77
	ownerID   = 5
)

// Issue is an issue of the project.
type Issue struct {
	Number int
	Title  string
	Body   string
	State  string // opened or closed
	Author int64
	Labels []string
}

// Server is a GitLab with one project, and remembers every call. Change its fields only between calls.
type Server struct {
	URL string

	mu         sync.Mutex
	t          testing.TB
	Visibility string
	Issues     []*Issue
	Labels     []string
	// GroupLabels belong to a group above the project, so the project cannot have them too.
	GroupLabels []string
	Links       [][2]int // numbers of two issues, the smaller first
	Calls       int
	Writes      []string
	// BreakAt is the number of the call that is answered with an error, 0 for none. With Lost it takes effect before.
	BreakAt int
	Lost    bool
}

// New starts a Server that ends with the test.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{t: t, Visibility: "private"}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

// Repo is the name of the project in Ideamill.
func (s *Server) Repo() string { return strings.TrimPrefix(s.URL, "http://") + "/" + Path }

// quickAction finds a line that GitLab takes as a command.
var quickAction = regexp.MustCompile(`(?m)^\s*/[a-z]`)

type failure struct {
	status  int
	message any
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Calls++
	if r.Header.Get("PRIVATE-TOKEN") != Token {
		reply(w, http.StatusUnauthorized, map[string]any{"message": "401 Unauthorized"})
		return
	}
	breaks := s.Calls == s.BreakAt
	if breaks && !s.Lost {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	status := http.StatusOK
	if r.Method == http.MethodPost {
		status = http.StatusCreated
	}
	result, failed := s.answer(r)
	switch {
	case breaks:
		w.WriteHeader(http.StatusBadGateway)
	case failed != nil:
		reply(w, failed.status, map[string]any{"message": failed.message})
	default:
		reply(w, status, result)
	}
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value) // the client sees what is missing
}

func (s *Server) answer(r *http.Request) (any, *failure) {
	path := r.URL.EscapedPath()
	if r.Method+" "+path == "GET /api/v4/user" {
		return map[string]any{"id": ownerID, "username": "root"}, nil
	}
	below, ok := strings.CutPrefix(path, "/api/v4/projects/"+url.PathEscape(Path))
	if !ok {
		return nil, &failure{http.StatusNotFound, "404 Project Not Found"}
	}
	in := map[string]string{}
	if r.Method != http.MethodGet {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			s.t.Errorf("%s %s: %v", r.Method, path, err)
		}
	}
	parts := strings.Split(strings.TrimPrefix(below, "/"), "/")
	var issue *Issue
	if len(parts) > 1 && parts[0] == "issues" {
		if issue = s.issue(parts[1]); issue == nil {
			return nil, &failure{http.StatusNotFound, "404 Issue Not Found"}
		}
		parts[1] = "N"
	}
	call := r.Method + " " + strings.Join(parts, "/")
	switch call {
	case "GET ":
		return map[string]any{"id": projectID, "visibility": s.Visibility, "path_with_namespace": Path}, nil
	case "GET issues":
		return s.page(r.URL.Query())
	case "GET issues/N":
		return s.wire(issue), nil
	case "GET issues/N/links":
		// One that leads to an issue of another project, whose number is taken here too.
		out := []any{map[string]any{"iid": 1, "id": 1, "project_id": projectID + 1, "title": "elsewhere", "state": "opened"}}
		for _, link := range s.Links {
			if at := slices.Index(link[:], issue.Number); at >= 0 {
				out = append(out, s.wire(s.issue(strconv.Itoa(link[1-at]))))
			}
		}
		return out, nil
	}
	s.Writes = append(s.Writes, call)
	switch call {
	case "POST issues":
		if failed := s.check(in); failed != nil {
			return nil, failed
		}
		issue = &Issue{Number: 1, State: "opened", Author: ownerID, Title: in["title"], Body: in["description"], Labels: strings.Split(in["labels"], ",")}
		if n := len(s.Issues); n > 0 {
			issue.Number = s.Issues[n-1].Number + 1
		}
		s.Issues = append(s.Issues, issue)
		return s.wire(issue), nil
	case "PUT issues/N":
		if failed := s.check(in); failed != nil {
			return nil, failed
		}
		issue.Title, issue.Body = in["title"], in["description"]
		return s.wire(issue), nil
	case "POST labels":
		name := in["name"]
		if slices.Contains(s.Labels, name) {
			return nil, &failure{http.StatusConflict, "Label already exists"}
		}
		if slices.Contains(s.GroupLabels, name) {
			return nil, &failure{http.StatusBadRequest, map[string]any{"title": []string{"already exists at group level for group. Please choose another one."}}}
		}
		if !strings.HasPrefix(in["color"], "#") {
			return nil, &failure{http.StatusBadRequest, map[string]any{"color": []string{"must be a valid color code"}}}
		}
		s.Labels = append(s.Labels, name)
		return map[string]any{"name": name}, nil
	case "POST issues/N/links":
		other := s.issue(in["target_issue_iid"])
		if in["target_project_id"] != Path || other == nil || other == issue {
			return nil, &failure{http.StatusNotFound, "No matching issue found. Make sure that you are adding a valid issue URL."}
		}
		if in["link_type"] != "relates_to" {
			return nil, &failure{http.StatusForbidden, "Blocked issues not available for current license"}
		}
		link := [2]int{min(issue.Number, other.Number), max(issue.Number, other.Number)}
		if slices.Contains(s.Links, link) {
			return nil, &failure{http.StatusConflict, "Issue(s) already assigned"}
		}
		s.Links = append(s.Links, link)
		return map[string]any{}, nil
	}
	s.t.Errorf("an unknown call: %s %s", r.Method, path)
	return nil, &failure{http.StatusNotFound, "404 Not Found"}
}

func (s *Server) issue(number string) *Issue {
	for _, issue := range s.Issues {
		if strconv.Itoa(issue.Number) == number {
			return issue
		}
	}
	return nil
}

func (s *Server) check(in map[string]string) *failure {
	if n := utf8.RuneCountInString(in["title"]); n == 0 || n > 255 {
		return &failure{http.StatusBadRequest, map[string]any{"title": []string{fmt.Sprintf("has %d characters", n)}}}
	}
	if found := quickAction.FindString(in["description"]); found != "" {
		s.t.Errorf("the text starts the quick action %q", found)
	}
	return nil
}

// page returns the oldest issues first, as the client must ask for.
func (s *Server) page(query url.Values) (any, *failure) {
	if query.Get("state") != "all" || query.Get("scope") != "all" || query.Get("sort") != "asc" {
		s.t.Errorf("the issues are listed with %v", query)
	}
	size, _ := strconv.Atoi(query.Get("per_page"))
	page, _ := strconv.Atoi(query.Get("page"))
	if size < 1 || page < 1 {
		return nil, &failure{http.StatusBadRequest, "page is invalid"}
	}
	out := []any{}
	for i := (page - 1) * size; i < min(page*size, len(s.Issues)); i++ {
		out = append(out, s.wire(s.Issues[i]))
	}
	return out, nil
}

func (s *Server) wire(issue *Issue) map[string]any {
	return map[string]any{
		"id": 1000 + issue.Number, "iid": issue.Number, "project_id": projectID, "title": issue.Title, "description": issue.Body,
		"state": issue.State, "labels": issue.Labels, "author": map[string]any{"id": issue.Author, "username": "somebody"},
		"web_url": fmt.Sprintf("%s/%s/-/issues/%d", s.URL, Path, issue.Number),
	}
}
