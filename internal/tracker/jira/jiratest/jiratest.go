// Package jiratest has a Jira in memory for the tests of other packages, as Cloud or as Data Center. It knows only
// the calls of docs/reference/jira-api.md and was written from the documentation, not from a real server.
package jiratest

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
	"unicode/utf16"
)

const (
	// Key is the key of the only project.
	Key = "SHOP"
	// Owner is the account that the token belongs to.
	Owner = "root"

	epicType, bugType, taskType = "1", "2", "3"
	epicName, epicLink          = "customfield_10011", "customfield_10014"
)

// Issue is an issue of the project.
type Issue struct {
	Number      int
	Type        string // Epic or Task
	Title       string
	Description any    // a text on Data Center, a document in Cloud, or nil
	Status      string // the key of a status category: new, indeterminate or done
	Creator     string
	Labels      []string
	Epic        string // key of the epic, or ""
	EpicName    string
	Properties  map[string]any
}

// Field is what the project says about one more field of a type.
type Field struct {
	Type, ID, Name string // Type is Epic or Task
	Default        bool   // Jira fills it
}

// Server is a Jira with one project, and remembers every call. Change its fields only between calls.
type Server struct {
	URL   string
	Token string // the only one that the Server accepts

	mu     sync.Mutex
	t      testing.TB
	cloud  bool
	Public bool // everybody can read the project
	Issues []*Issue
	// Links has the numbers of two issues: the first blocks the second.
	Links    [][2]int
	Required []Field
	NoBlocks bool // the server has no links of the type Blocks
	Late     int  // how many of the newest issues the search does not find yet
	// NoSearchedProperties is a server that leaves the properties out of a search.
	NoSearchedProperties bool
	Calls                int
	Writes               []string
	// BreakAt is the number of the call that is answered with an error, 0 for none. With Lost it takes effect before.
	BreakAt int
	Lost    bool
}

// New starts a Server that ends with the test.
func New(t testing.TB, cloud bool) *Server {
	t.Helper()
	s := &Server{t: t, cloud: cloud, Token: "fake", NoSearchedProperties: !cloud}
	if cloud {
		s.Token = "fake:fake"
	}
	server := httptest.NewServer(s)
	t.Cleanup(server.Close)
	s.URL = server.URL
	return s
}

// Repo is the name of the project in Ideamill.
func (s *Server) Repo() string { return "jira:" + strings.TrimPrefix(s.URL, "http://") + "/" + Key }

// Text returns the description of an issue as JSON, or as it is if it is a text.
func (i *Issue) Text() string {
	if text, ok := i.Description.(string); ok {
		return text
	}
	out, _ := json.Marshal(i.Description) // it came from JSON
	return string(out)
}

type failure struct {
	status  int
	message string
	fields  map[string]string
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Calls++
	user, password, basic := r.BasicAuth()
	if r.Header.Get("Authorization") == "" {
		s.anonymous(w, r)
		return
	}
	if s.cloud && (!basic || user+":"+password != s.Token) || !s.cloud && r.Header.Get("Authorization") != "Bearer "+s.Token {
		reply(w, http.StatusUnauthorized, map[string]any{"errorMessages": []string{"Client must be authenticated to access this resource."}})
		return
	}
	breaks := s.Calls == s.BreakAt
	if breaks && !s.Lost {
		w.WriteHeader(http.StatusBadGateway)
		return
	}
	result, failed := s.answer(r)
	switch {
	case breaks:
		w.WriteHeader(http.StatusBadGateway)
	case failed != nil:
		reply(w, failed.status, map[string]any{"errorMessages": []string{failed.message}, "errors": failed.fields})
	case result == nil:
		w.WriteHeader(http.StatusNoContent)
	default:
		reply(w, http.StatusOK, result)
	}
}

func (s *Server) anonymous(w http.ResponseWriter, r *http.Request) {
	if r.Method+" "+r.URL.Path != "GET "+s.api()+"/project/"+Key {
		s.t.Errorf("a call without the token: %s %s", r.Method, r.URL.Path)
	}
	if !s.Public {
		reply(w, http.StatusNotFound, map[string]any{"errorMessages": []string{"No project could be found with key 'SHOP'."}})
		return
	}
	reply(w, http.StatusOK, map[string]any{"key": Key})
}

func (s *Server) api() string {
	if s.cloud {
		return "/rest/api/3"
	}
	return "/rest/api/2"
}

func reply(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value) // the client sees what is missing
}

func missing(message string) *failure { return &failure{status: http.StatusNotFound, message: message} }

func (s *Server) answer(r *http.Request) (any, *failure) {
	call := r.Method + " " + r.URL.Path
	if call == "GET /rest/api/2/serverInfo" {
		kind := "Server"
		if s.cloud {
			kind = "Cloud"
		}
		return map[string]any{"baseUrl": s.URL, "deploymentType": kind}, nil
	}
	below, ok := strings.CutPrefix(r.URL.Path, s.api())
	if !ok {
		s.t.Errorf("another version of the API: %s", call)
		return nil, missing("null for uri")
	}
	query := r.URL.Query()
	parts := strings.Split(strings.TrimPrefix(below, "/"), "/")
	if r.Method == http.MethodGet {
		switch {
		case below == "/myself":
			return s.account(Owner), nil
		case below == "/project/"+Key:
			return map[string]any{"key": Key}, nil
		case below == "/issue/createmeta/"+Key+"/issuetypes":
			return s.page(query, "issueTypes", s.types()), nil
		case strings.HasPrefix(below, "/issue/createmeta/"+Key+"/issuetypes/"):
			return s.page(query, "fields", s.fields(parts[len(parts)-1])), nil
		case below == "/search/jql" && s.cloud, below == "/search" && !s.cloud:
			return s.search(query)
		case len(parts) == 2 && parts[0] == "issue":
			if issue := s.issue(parts[1]); issue != nil {
				return s.wire(issue, query, true), nil
			}
			return nil, missing("Issue does not exist or you do not have permission to see it.")
		case parts[0] == "project":
			return nil, missing("No project could be found with that key.")
		}
		s.t.Errorf("an unknown call: %s", call)
		return nil, missing("null for uri")
	}

	var in struct {
		Fields     map[string]any
		Properties []struct {
			Key   string
			Value any
		}
		Type                      map[string]string
		InwardIssue, OutwardIssue map[string]string
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		s.t.Errorf("%s: %v", call, err)
	}
	set := func(issue *Issue) {
		for _, p := range in.Properties {
			issue.Properties[p.Key] = p.Value
		}
	}
	switch {
	case r.Method == http.MethodPost && below == "/issue":
		s.Writes = append(s.Writes, "create")
		issue := &Issue{Number: 1, Status: "new", Creator: Owner, Properties: map[string]any{}}
		if n := len(s.Issues); n > 0 {
			issue.Number = s.Issues[n-1].Number + 1
		}
		if failed := s.fill(issue, in.Fields, true); failed != nil {
			return nil, failed
		}
		set(issue)
		s.Issues = append(s.Issues, issue)
		return map[string]any{"id": strconv.Itoa(10000 + issue.Number), "key": key(issue.Number)}, nil
	case r.Method == http.MethodPut && len(parts) == 2 && parts[0] == "issue":
		s.Writes = append(s.Writes, "edit")
		issue := s.issue(parts[1])
		if issue == nil {
			return nil, missing("Issue does not exist or you do not have permission to see it.")
		}
		if failed := s.fill(issue, in.Fields, false); failed != nil {
			return nil, failed
		}
		set(issue)
		return nil, nil
	case r.Method == http.MethodPost && below == "/issueLink":
		s.Writes = append(s.Writes, "link")
		if in.Type["name"] != "Blocks" || s.NoBlocks {
			return nil, missing("No issue link type with name '" + in.Type["name"] + "' found.")
		}
		blocker, waiting := s.issue(in.InwardIssue["key"]), s.issue(in.OutwardIssue["key"])
		if blocker == nil || waiting == nil || blocker == waiting {
			return nil, missing("Issue does not exist or you do not have permission to see it.")
		}
		if link := [2]int{blocker.Number, waiting.Number}; !slices.Contains(s.Links, link) {
			s.Links = append(s.Links, link)
		}
		return nil, nil
	}
	s.t.Errorf("an unknown call: %s", call)
	return nil, missing("null for uri")
}

func key(number int) string { return fmt.Sprintf("%s-%d", Key, number) }

func (s *Server) issue(name string) *Issue {
	for _, issue := range s.Issues {
		if key(issue.Number) == name {
			return issue
		}
	}
	return nil
}

func (s *Server) account(name string) map[string]any {
	if s.cloud {
		return map[string]any{"accountId": "5b10:" + name, "displayName": name}
	}
	return map[string]any{"key": "JIRAUSER-" + name, "name": name, "displayName": name}
}

// page returns one thing at a time, so that a client that reads only the first page is found out.
func (s *Server) page(query url.Values, name string, all []any) any {
	at, _ := strconv.Atoi(query.Get("startAt"))
	end := min(at+3, len(all))
	if !s.cloud {
		name = "values"
	}
	return map[string]any{name: all[min(at, end):end], "startAt": at, "total": len(all)}
}

func (s *Server) types() []any {
	kind := func(id, name string, level int) any {
		t := map[string]any{"id": id, "name": name, "subtask": level < 0}
		if s.cloud {
			t["hierarchyLevel"] = level
		}
		return t
	}
	return []any{kind("9", "Sub-task", -1), kind(bugType, "Bug", 0), kind(epicType, "Epic", 1), kind(taskType, "Task", 0)}
}

func (s *Server) fields(kind string) []any {
	field := func(id, name string, required, byDefault bool, custom string) any {
		return map[string]any{"fieldId": id, "name": name, "required": required, "hasDefaultValue": byDefault, "schema": map[string]any{"custom": custom}}
	}
	out := []any{
		field("project", "Project", true, false, ""), field("issuetype", "Issue Type", true, false, ""), field("summary", "Summary", true, false, ""),
		field("description", "Description", false, false, ""), field("labels", "Labels", false, false, ""),
		field("reporter", "Reporter", true, false, ""), field("priority", "Priority", true, true, ""),
	}
	name := "Task"
	if kind == epicType {
		name = "Epic"
	}
	if !s.cloud && name == "Epic" {
		out = append(out, field(epicName, "Epic Name", true, false, "com.pyxis.greenhopper.jira:gh-epic-label"))
	}
	if !s.cloud && name == "Task" {
		out = append(out, field(epicLink, "Epic Link", false, false, "com.pyxis.greenhopper.jira:gh-epic-link"))
	}
	for _, f := range s.Required {
		if f.Type == name {
			out = append(out, field(f.ID, f.Name, true, f.Default, ""))
		}
	}
	return out
}

// fill puts the fields of a write into an issue, all or none.
func (s *Server) fill(issue *Issue, in map[string]any, create bool) *failure {
	next := *issue
	refuse := func(field, why string) *failure {
		return &failure{status: http.StatusBadRequest, message: "", fields: map[string]string{field: why}}
	}
	for name, value := range in {
		text, _ := value.(string)
		object, _ := value.(map[string]any)
		switch {
		case name == "project" && create:
			if object["key"] != Key {
				return refuse(name, "valid project is required")
			}
		case name == "issuetype" && create:
			switch object["id"] {
			case epicType:
				next.Type = "Epic"
			case taskType:
				next.Type = "Task"
			default:
				return refuse(name, "valid issue type is required")
			}
		case name == "summary":
			if n := len(utf16.Encode([]rune(text))); n == 0 || n > 255 || strings.Contains(text, "\n") {
				return refuse(name, "Summary must be less than 255 characters.")
			}
			next.Title = text
		case name == "description":
			if s.cloud != (object != nil) {
				return refuse(name, "Operation value must be an Atlassian Document in Cloud, and a string elsewhere")
			}
			if s.cloud {
				CheckDocument(s.t, object)
			}
			next.Description = value
		case name == "labels" && create:
			for _, label := range value.([]any) {
				next.Labels = append(next.Labels, fmt.Sprint(label))
			}
		case name == epicName && !s.cloud:
			next.EpicName = text
		case name == epicLink && !s.cloud, name == "parent" && s.cloud:
			if s.cloud {
				text, _ = object["key"].(string)
			}
			if epic := s.issue(text); epic == nil || epic.Type != "Epic" {
				return refuse(name, "it is no epic")
			}
			next.Epic = text
		default:
			return refuse(name, "Field '"+name+"' cannot be set. It is not on the appropriate screen, or unknown.")
		}
	}
	if next.Title == "" || next.Type == "" || !s.cloud && next.Type == "Epic" && next.EpicName == "" {
		return refuse("summary", "a required field is missing")
	}
	for _, f := range s.Required {
		if create && f.Type == next.Type && !f.Default {
			return refuse(f.ID, f.Name+" is required.")
		}
	}
	*issue = next
	return nil
}

var (
	ofProject = regexp.MustCompile(`^project = "` + Key + `" ORDER BY key ASC$`)
	ofEpic    = regexp.MustCompile(`^(parent|cf\[10014\]) = (` + Key + `-[0-9]+)$`)
)

// search has at most two issues on a page.
func (s *Server) search(query url.Values) (any, *failure) {
	jql := query.Get("jql")
	epic := ofEpic.FindStringSubmatch(jql)
	if !ofProject.MatchString(jql) && (epic == nil || (epic[1] == "parent") != s.cloud) {
		s.t.Errorf("an unknown query: %s", jql)
		return nil, &failure{status: http.StatusBadRequest, message: "Error in the JQL Query"}
	}
	found := []any{}
	for _, issue := range s.Issues[:max(0, len(s.Issues)-s.Late)] {
		if epic == nil || issue.Epic == epic[2] {
			found = append(found, s.wire(issue, query, !s.NoSearchedProperties))
		}
	}
	at, _ := strconv.Atoi(query.Get("startAt") + strings.TrimPrefix(query.Get("nextPageToken"), "page-"))
	end := min(at+2, len(found))
	page := map[string]any{"issues": found[min(at, end):end]}
	if !s.cloud {
		page["total"] = len(found)
	} else if end < len(found) {
		page["nextPageToken"] = fmt.Sprintf("page-%d", end)
	}
	return page, nil
}

// wire writes only the fields that were asked for, as Jira does.
func (s *Server) wire(issue *Issue, query url.Values, properties bool) map[string]any {
	fields := map[string]any{
		"summary": issue.Title, "description": issue.Description, "creator": s.account(issue.Creator), "labels": issue.Labels,
		"status": map[string]any{"name": "somewhere", "statusCategory": map[string]any{"key": issue.Status}},
	}
	if s.cloud {
		fields["parent"] = nil
		if issue.Epic != "" {
			fields["parent"] = map[string]any{"key": issue.Epic}
		}
	} else {
		fields[epicLink] = nil
		if issue.Epic != "" {
			fields[epicLink] = issue.Epic
		}
	}
	// One that leads to an issue of another project, whose number is taken here too.
	links := []any{link("inwardIssue", "OTHER-1", "Blocks"), link("inwardIssue", key(1), "Relates")}
	for _, l := range s.Links {
		if l[1] == issue.Number {
			links = append(links, link("inwardIssue", key(l[0]), "Blocks"))
		}
		if l[0] == issue.Number {
			links = append(links, link("outwardIssue", key(l[1]), "Blocks"))
		}
	}
	fields["issuelinks"] = links
	asked := strings.Split(query.Get("fields"), ",")
	for name := range fields {
		if !slices.Contains(asked, name) {
			delete(fields, name)
		}
	}
	out := map[string]any{"id": strconv.Itoa(10000 + issue.Number), "key": key(issue.Number), "fields": fields}
	if properties {
		found := map[string]any{}
		if name := query.Get("properties"); issue.Properties[name] != nil {
			found[name] = issue.Properties[name]
		}
		out["properties"] = found
	}
	return out
}

func link(direction, other, kind string) any {
	return map[string]any{
		"type":    map[string]any{"name": kind, "inward": "is blocked by", "outward": "blocks"},
		direction: map[string]any{"key": other, "fields": map[string]any{"summary": "other"}},
	}
}

// CheckDocument fails the test unless the value is a document that Jira Cloud accepts.
func CheckDocument(t testing.TB, value map[string]any) {
	t.Helper()
	inside := map[string][]string{ // what may be in a node
		"doc": {"paragraph", "heading", "bulletList", "codeBlock"}, "bulletList": {"listItem"}, "listItem": {"paragraph"},
		"paragraph": {"text"}, "heading": {"text"}, "codeBlock": {"text"}, "text": nil,
	}
	var check func(node map[string]any)
	check = func(node map[string]any) {
		kind, _ := node["type"].(string)
		allowed, known := inside[kind]
		content, _ := node["content"].([]any)
		text, _ := node["text"].(string)
		if !known || (kind == "text") != (text != "") || strings.HasSuffix(kind, "List") && len(content) == 0 {
			t.Errorf("Jira would refuse %v", node)
		}
		for _, part := range content {
			child, _ := part.(map[string]any)
			if name, _ := child["type"].(string); !slices.Contains(allowed, name) {
				t.Errorf("%v is not allowed in a %s", child, kind)
				continue
			}
			check(child)
		}
	}
	if value["type"] != "doc" || value["version"] != 1.0 {
		t.Errorf("no document: %v", value)
	}
	check(value)
}
