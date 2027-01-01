package demo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	maxRequest = 4 << 20
	firstID    = 9000 // the id of an issue is not its number, as on GitHub
	ownerID    = 1

	headerTimeout = 10 * time.Second
	stopTimeout   = 5 * time.Second
)

// Issue is an issue of the GitHub in memory.
type Issue struct {
	Number    int
	ID        int64
	Title     string
	Body      string
	State     string // open or closed
	Labels    []string
	SubIssues []int // numbers
	BlockedBy []int // numbers of the issues that must be done first
	created   time.Time
	labelled  []labelled
}

type labelled struct {
	name string
	at   time.Time
}

// Write is a call that changed something, in the order of the calls.
type Write struct {
	Method string
	Path   string   // below the repo, such as /issues/3/labels
	Issue  int      // number of the issue that was created or changed, 0 if it is about none
	Child  int      // number of the sub-issue that was added to Issue, otherwise 0
	Labels []string // that were added to Issue
}

// GitHub is a GitHub with one repo that lives in memory. It knows the calls of docs/reference/github-api.md that the way
// from an idea to tickets needs. It is safe for concurrent use.
type GitHub struct {
	mux *http.ServeMux

	mu      sync.Mutex
	issues  []*Issue // issue n stands at n-1
	labels  map[string]bool
	writes  []Write
	headers map[string]bool // the values of Authorization that arrived
	git     *gitStore
}

// NewGitHub returns a GitHub with the repo Repo, its files and one old issue.
func NewGitHub() *GitHub {
	g := &GitHub{mux: http.NewServeMux(), labels: map[string]bool{}, headers: map[string]bool{}, git: newGitStore(repoFiles())}
	g.add("Print the list of plants", "People want to hang it up in the kitchen.", nil)
	g.routes()
	return g
}

// Start serves the GitHub on a free port of 127.0.0.1 and returns its address. stop ends it and must be called.
func (g *GitHub) Start(ctx context.Context) (address string, stop func() error, err error) {
	ln, err := new(net.ListenConfig).Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, fmt.Errorf("start the GitHub in memory: %w", err)
	}
	srv := &http.Server{Handler: g, ReadHeaderTimeout: headerTimeout}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(ln) }()
	stop = func() error {
		end, cancel := context.WithTimeout(context.WithoutCancel(ctx), stopTimeout)
		defer cancel()
		err := srv.Shutdown(end)
		if err != nil {
			err = errors.Join(err, srv.Close())
		}
		if served := <-done; !errors.Is(served, http.ErrServerClosed) {
			err = errors.Join(err, served)
		}
		if err != nil {
			return fmt.Errorf("stop the GitHub in memory: %w", err)
		}
		return nil
	}
	return "http://" + ln.Addr().String(), stop, nil
}

// Issues returns a copy of all issues, by number.
func (g *GitHub) Issues() []Issue {
	g.mu.Lock()
	defer g.mu.Unlock()
	var all []Issue
	for _, i := range g.issues {
		one := *i
		one.Labels, one.SubIssues, one.BlockedBy = slices.Clone(i.Labels), slices.Clone(i.SubIssues), slices.Clone(i.BlockedBy)
		one.labelled = nil
		all = append(all, one)
	}
	return all
}

// Writes returns what was written, in order.
func (g *GitHub) Writes() []Write {
	g.mu.Lock()
	defer g.mu.Unlock()
	return slices.Clone(g.writes)
}

// Authorizations returns each value of the header Authorization that arrived, once.
func (g *GitHub) Authorizations() []string {
	g.mu.Lock()
	defer g.mu.Unlock()
	var all []string
	for value := range g.headers {
		all = append(all, value)
	}
	slices.Sort(all)
	return all
}

func (g *GitHub) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	defer g.mu.Unlock()
	token := r.Header.Get("Authorization")
	if token != "" {
		g.headers[token] = true
	}
	// A page of another website cannot send this header without being asked first, so it can write nothing here.
	if r.Method != http.MethodGet && token == "" {
		refuse(w, http.StatusUnauthorized, "Requires authentication")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxRequest)
	g.mux.ServeHTTP(w, r)
}

// routes registers the calls. ServeHTTP holds the lock while one of them runs.
func (g *GitHub) routes() {
	g.mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { refuse(w, http.StatusNotFound, "Not Found") })
	g.mux.HandleFunc("GET /user", func(w http.ResponseWriter, _ *http.Request) { answer(w, http.StatusOK, owner()) })

	g.handle("GET", "", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]any{"id": 1, "full_name": Repo, "default_branch": defaultBranch, "private": false})
	})
	g.handle("GET", "/languages", func(w http.ResponseWriter, _ *http.Request) { answer(w, http.StatusOK, map[string]int{"Go": 1200}) })
	g.handle("GET", "/issues", g.listIssues)
	g.handle("POST", "/issues", g.createIssue)
	g.handle("POST", "/labels", g.createLabel)
	g.handleIssue("GET", "", func(w http.ResponseWriter, _ *http.Request, i *Issue) { answer(w, http.StatusOK, view(i)) })
	g.handleIssue("PATCH", "", g.editIssue)
	g.handleIssue("POST", "/labels", g.addLabels)
	g.handleIssue("GET", "/timeline", timeline)
	g.handleIssue("GET", "/sub_issues", func(w http.ResponseWriter, r *http.Request, i *Issue) { g.listOf(w, r, i.SubIssues) })
	g.handleIssue("POST", "/sub_issues", g.addSubIssue)
	g.handleIssue("GET", "/dependencies/blocked_by", func(w http.ResponseWriter, r *http.Request, i *Issue) { g.listOf(w, r, i.BlockedBy) })
	g.handleIssue("POST", "/dependencies/blocked_by", g.addBlockedBy)
	g.gitRoutes()
}

// handle registers a call below the repo. Every other repo does not exist.
func (g *GitHub) handle(method, below string, h http.HandlerFunc) {
	g.mux.HandleFunc(method+" /repos/{owner}/{name}"+below, func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.PathValue("owner")+"/"+r.PathValue("name"), Repo) {
			refuse(w, http.StatusNotFound, "Not Found")
			return
		}
		h(w, r)
	})
}

func (g *GitHub) handleIssue(method, below string, h func(http.ResponseWriter, *http.Request, *Issue)) {
	g.handle(method, "/issues/{number}"+below, func(w http.ResponseWriter, r *http.Request) {
		n, err := strconv.Atoi(r.PathValue("number"))
		if err != nil || n < 1 || n > len(g.issues) {
			refuse(w, http.StatusNotFound, "Not Found")
			return
		}
		h(w, r, g.issues[n-1])
	})
}

// wrote remembers a write that was carried out.
func (g *GitHub) wrote(r *http.Request, one Write) {
	one.Method, one.Path = r.Method, strings.TrimPrefix(r.URL.Path, "/repos/"+r.PathValue("owner")+"/"+r.PathValue("name"))
	g.writes = append(g.writes, one)
}

func (g *GitHub) add(title, body string, labels []string) *Issue {
	n := len(g.issues) + 1
	i := &Issue{Number: n, ID: int64(firstID + n), Title: title, Body: body, State: "open", created: time.Now().UTC()}
	i.label(labels)
	g.issues = append(g.issues, i)
	return i
}

func (i *Issue) label(names []string) {
	for _, name := range names {
		if !slices.ContainsFunc(i.Labels, func(has string) bool { return strings.EqualFold(has, name) }) {
			i.Labels = append(i.Labels, name)
			i.labelled = append(i.labelled, labelled{name, time.Now().UTC()})
		}
	}
}

func (g *GitHub) byID(id int64) *Issue {
	for _, i := range g.issues {
		if i.ID == id {
			return i
		}
	}
	return nil
}

func (g *GitHub) listIssues(w http.ResponseWriter, r *http.Request) {
	all := []any{}
	for _, i := range slices.Backward(g.issues) { // the newest first
		if r.URL.Query().Get("state") == "all" || i.State == "open" {
			all = append(all, view(i))
		}
	}
	page(w, r, all)
}

func (g *GitHub) listOf(w http.ResponseWriter, r *http.Request, numbers []int) {
	all := []any{}
	for _, n := range numbers {
		all = append(all, view(g.issues[n-1]))
	}
	page(w, r, all)
}

func (g *GitHub) createIssue(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title, Body string
		Labels      []string
	}
	if !read(w, r, &in) {
		return
	}
	if strings.TrimSpace(in.Title) == "" {
		refuse(w, http.StatusUnprocessableEntity, "title is missing")
		return
	}
	i := g.add(in.Title, in.Body, in.Labels)
	g.wrote(r, Write{Issue: i.Number, Labels: in.Labels})
	answer(w, http.StatusCreated, view(i))
}

func (g *GitHub) editIssue(w http.ResponseWriter, r *http.Request, i *Issue) {
	var in struct{ Title, Body, State *string }
	if !read(w, r, &in) {
		return
	}
	for _, one := range []struct{ field, value *string }{{&i.Title, in.Title}, {&i.Body, in.Body}, {&i.State, in.State}} {
		if one.value != nil {
			*one.field = *one.value
		}
	}
	g.wrote(r, Write{Issue: i.Number})
	answer(w, http.StatusOK, view(i))
}

func (g *GitHub) createLabel(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	if !read(w, r, &in) {
		return
	}
	name := strings.ToLower(in.Name)
	if n := utf8.RuneCountInString(name); n == 0 || n > 50 {
		refuse(w, http.StatusUnprocessableEntity, "Validation Failed")
		return
	}
	if g.labels[name] {
		answer(w, http.StatusUnprocessableEntity, map[string]any{
			"message": "Validation Failed", "errors": []any{map[string]string{"resource": "Label", "code": "already_exists", "field": "name"}},
		})
		return
	}
	g.labels[name] = true
	g.wrote(r, Write{})
	answer(w, http.StatusCreated, in)
}

func (g *GitHub) addLabels(w http.ResponseWriter, r *http.Request, i *Issue) {
	var in struct{ Labels []string }
	if !read(w, r, &in) {
		return
	}
	i.label(in.Labels)
	g.wrote(r, Write{Issue: i.Number, Labels: in.Labels})
	answer(w, http.StatusOK, view(i)["labels"])
}

func (g *GitHub) addSubIssue(w http.ResponseWriter, r *http.Request, parent *Issue) {
	var in struct {
		ID int64 `json:"sub_issue_id"`
	}
	if !read(w, r, &in) {
		return
	}
	child := g.byID(in.ID)
	if child == nil {
		refuse(w, http.StatusNotFound, "Not Found")
		return
	}
	if child == parent || slices.ContainsFunc(g.issues, func(i *Issue) bool { return slices.Contains(i.SubIssues, child.Number) }) {
		refuse(w, http.StatusUnprocessableEntity, "Sub-issue may only have one parent")
		return
	}
	parent.SubIssues = append(parent.SubIssues, child.Number)
	g.wrote(r, Write{Issue: parent.Number, Child: child.Number})
	answer(w, http.StatusCreated, view(parent))
}

func (g *GitHub) addBlockedBy(w http.ResponseWriter, r *http.Request, i *Issue) {
	var in struct {
		ID int64 `json:"issue_id"`
	}
	if !read(w, r, &in) {
		return
	}
	blocker := g.byID(in.ID)
	if blocker == nil {
		refuse(w, http.StatusNotFound, "Not Found")
		return
	}
	if blocker == i || slices.Contains(i.BlockedBy, blocker.Number) {
		refuse(w, http.StatusUnprocessableEntity, "Validation Failed")
		return
	}
	i.BlockedBy = append(i.BlockedBy, blocker.Number)
	g.wrote(r, Write{Issue: i.Number})
	answer(w, http.StatusCreated, view(i))
}

func timeline(w http.ResponseWriter, r *http.Request, i *Issue) {
	all := []any{}
	for _, l := range i.labelled {
		all = append(all, map[string]any{"event": "labeled", "created_at": l.at, "actor": owner(), "label": map[string]string{"name": l.name}})
	}
	page(w, r, all)
}

func owner() map[string]any {
	return map[string]any{"id": ownerID, "login": "demo", "type": "User"}
}

// view is an issue as GitHub sends it.
func view(i *Issue) map[string]any {
	labels := []map[string]string{}
	for _, name := range i.Labels {
		labels = append(labels, map[string]string{"name": name})
	}
	return map[string]any{
		"id": i.ID, "number": i.Number, "title": i.Title, "body": i.Body, "state": i.State, "labels": labels, "user": owner(),
		"html_url": fmt.Sprintf("https://github.com/%s/issues/%d", Repo, i.Number), "created_at": i.created, "updated_at": i.created,
	}
}

// page answers with the part of the list that the query asks for.
func page(w http.ResponseWriter, r *http.Request, all []any) {
	size, n := queryNumber(r.URL.Query(), "per_page", 30), queryNumber(r.URL.Query(), "page", 1)
	from := min((n-1)*size, len(all))
	answer(w, http.StatusOK, all[from:min(from+size, len(all))])
}

func queryNumber(q url.Values, name string, usual int) int {
	n, err := strconv.Atoi(q.Get(name))
	if err != nil || n < 1 || n > 10_000 {
		return usual
	}
	return n
}

func read(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		refuse(w, http.StatusBadRequest, "Problems parsing JSON")
		return false
	}
	return true
}

func refuse(w http.ResponseWriter, status int, message string) {
	answer(w, status, map[string]string{"message": message})
}

func answer(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v) // an error means that the caller is gone
}
