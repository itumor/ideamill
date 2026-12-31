package jira

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/itumor/ideamill/internal/tracker/issue"
)

const (
	perPage  = 100
	maxPages = 1000 // a server that never ends must not fill the memory

	// property is the name under which an issue keeps what nobody should see in its text.
	property = "ideamill"
	// linkType is the kind of link that says what must be done first.
	linkType = "Blocks"

	// The search can lag behind, so the numbers after the last known one are looked up one by one,
	// until so many in a row have no issue.
	lateMisses = 3
	maxLate    = 200
)

// hidden is the property of an issue that Ideamill wrote.
type hidden struct {
	Mark string `json:"mark"` // the line that ends the text on other trackers
	Text string `json:"text"` // issue.TextHash of the title and the body that came in
	Sent string `json:"sent"` // sentHash of what was sent to Jira
}

// sentHash identifies a title and a description in the kind of text that Jira has.
func sentHash(title string, description json.RawMessage) string {
	return issue.TextHash(title, samePart(description))
}

type account struct {
	AccountID string `json:"accountId"` // Cloud
	Key       string `json:"key"`       // Data Center
	Name      string `json:"name"`      // Data Center
	Display   string `json:"displayName"`
}

// user turns an account into the number that the other trackers have. The number is only compared.
func (a account) user() issue.User {
	id := a.AccountID
	if id == "" {
		id = a.Key
	}
	if id == "" {
		id = a.Name
	}
	if id == "" {
		return issue.User{}
	}
	sum := sha256.Sum256([]byte(id))
	var number int64
	for _, b := range sum[:7] { // seven bytes always fit, so the number is never negative
		number = number<<8 | int64(b)
	}
	return issue.User{ID: number | 1, Login: a.Display} // never 0, which stands for nobody
}

// wireIssue is an issue as Jira writes it.
type wireIssue struct {
	Key        string                     `json:"key"`
	Fields     map[string]json.RawMessage `json:"fields"` // by id, because that of the epic differs
	Properties map[string]json.RawMessage `json:"properties"`
}

// field decodes a field. One that is missing or null leaves the result empty.
func (w wireIssue) field(id string, result any) { _ = json.Unmarshal(w.Fields[id], result) }

// numberIn returns the number of an issue of the project, or 0 for one of another project.
func numberIn(repo, key string) int {
	digits, ok := strings.CutPrefix(key, issue.JiraKey(repo)+"-")
	n, err := strconv.Atoi(digits)
	if !ok || err != nil || n <= 0 {
		return 0
	}
	return n
}

// issue translates. The ID is the number, because links can name a key.
func (c *Client) issue(repo string, w wireIssue) issue.Issue {
	n := numberIn(repo, w.Key)
	out := issue.Issue{ID: issue.ID(n), Number: n, State: "open", URL: c.base + "/browse/" + w.Key}
	w.field("summary", &out.Title)
	var status struct {
		Category struct {
			Key string `json:"key"`
		} `json:"statusCategory"`
	}
	w.field("status", &status)
	if status.Category.Key == "done" {
		out.State = "closed"
	}
	var creator account
	w.field("creator", &creator) // not the reporter, whom people can change
	out.User = creator.user()
	var labels []string
	w.field("labels", &labels)
	for _, name := range labels {
		out.Labels = append(out.Labels, issue.Label{Name: name})
	}

	description := w.Fields["description"]
	out.Body = plainText(description)
	var h hidden
	_ = json.Unmarshal(w.Properties[property], &h) // people can write there too
	out.Mark = h.Mark
	present := sentHash(out.Title, description)
	if out.Hash = present; h.Sent == present && h.Text != "" {
		out.Hash = h.Text
	}
	return out
}

// isCloud asks the server only once what it is.
func (c *Client) isCloud(ctx context.Context) (bool, error) {
	c.knownMu.Lock()
	defer c.knownMu.Unlock()
	if c.cloud != nil {
		return *c.cloud, nil
	}
	r := request{what: "ask what kind of Jira the server is", method: http.MethodGet, path: "/rest/api/2/serverInfo"}
	var info struct {
		Deployment string `json:"deploymentType"`
	}
	if err := c.do(ctx, r, &info); err != nil {
		return false, err
	}
	if info.Deployment == "" {
		return false, c.fail(r.what, 0, "the answer does not say whether this is Jira Cloud or Data Center; check the address")
	}
	cloud := info.Deployment == "Cloud"
	c.cloud = &cloud
	return cloud, nil
}

// api makes a call of the version of the API that the server has.
func (c *Client) api(ctx context.Context, what, method, path string, body any) (request, error) {
	cloud, err := c.isCloud(ctx)
	if err != nil {
		return request{}, err
	}
	version := "2"
	if cloud {
		version = "3"
	}
	return request{what: what, method: method, path: "/rest/api/" + version + path, body: body}, nil
}

// read makes a call that only reads, and decodes its answer.
func (c *Client) read(ctx context.Context, what, path string, result any) error {
	r, err := c.api(ctx, what, http.MethodGet, path, nil)
	if err != nil {
		return err
	}
	return c.do(ctx, r, result)
}

// check refuses a project that is not on this server.
func (c *Client) check(what, repo string) error {
	if !issue.IsJira(repo) {
		err := errors.New("a project is written " + c.server + "/KEY")
		return c.fail(what, 0, err.Error())
	}
	if at := strings.LastIndex(repo, "/"); !strings.EqualFold(repo[:at], c.server) {
		return c.fail(what, 0, "this Jira server has the projects that are written "+c.server+"/KEY", ErrOtherServer)
	}
	return nil
}

// Viewer returns the owner of the token.
func (c *Client) Viewer(ctx context.Context) (issue.User, error) {
	const what = "read the owner of the token"
	var a account
	if err := c.read(ctx, what, "/myself", &a); err != nil {
		return issue.User{}, err
	}
	u := a.user()
	if u.ID == 0 {
		return issue.User{}, c.fail(what, 0, "the answer of Jira has no account")
	}
	return u, nil
}

// IsPublic reports whether everybody can read the project. Jira does not say so, so the project is asked for a
// second time without the token.
func (c *Client) IsPublic(ctx context.Context, repo string) (bool, error) {
	what := "ask whether everybody can read " + repo
	if err := c.check(what, repo); err != nil {
		return false, err
	}
	key := issue.JiraKey(repo)
	var p struct {
		Key string `json:"key"`
	}
	err := c.read(ctx, what, "/project/"+key, &p)
	if status(err) == http.StatusNotFound {
		return false, c.fail(what, http.StatusNotFound, "the key is wrong, or the token may not read the project", ErrNoRepo)
	}
	if err != nil {
		return false, err
	}
	if p.Key != key { // Jira sends an old key on to the new one
		return false, c.fail(what, 0, fmt.Sprintf("the project has the key %q now", p.Key), ErrNoRepo)
	}

	r, err := c.api(ctx, what, http.MethodGet, "/project/"+key, nil)
	if err != nil {
		return false, err
	}
	r.anonymous = true
	a, err := c.send(ctx, r)
	if s := status(err); s == http.StatusUnauthorized || s == http.StatusForbidden || s == http.StatusNotFound || s >= 300 && s < 400 {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if a.bodyErr != nil {
		return false, c.unreadable(r, a, a.bodyErr)
	}
	p.Key = ""
	// A page that asks to log in is no project.
	return json.Unmarshal(a.body, &p) == nil && p.Key == key, nil
}

func status(err error) int {
	var e *Error
	if errors.As(err, &e) {
		return e.Status
	}
	return 0
}

// wanted are the fields that every read asks for.
const wanted = "summary,description,status,creator,labels"

// GetIssue returns one issue as it is now.
func (c *Client) GetIssue(ctx context.Context, repo string, number int) (issue.Issue, error) {
	w, err := c.wire(ctx, fmt.Sprintf("read %s of %s", Ref(repo, number), repo), repo, number, wanted)
	if err != nil {
		return issue.Issue{}, err
	}
	return c.issue(repo, w), nil
}

func (c *Client) wire(ctx context.Context, what, repo string, number int, fields string) (wireIssue, error) {
	if err := c.checkNumber(what, repo, number); err != nil {
		return wireIssue{}, err
	}
	var w wireIssue
	if err := c.read(ctx, what, "/issue/"+Ref(repo, number)+"?fields="+url.QueryEscape(fields)+"&properties="+property, &w); err != nil {
		return wireIssue{}, err
	}
	if w.Key != Ref(repo, number) {
		// Jira sends the key of a moved issue on to its new one.
		return wireIssue{}, c.fail(what, http.StatusNotFound, fmt.Sprintf("the issue has the key %q now", w.Key))
	}
	return w, nil
}

func (c *Client) checkNumber(what, repo string, number int) error {
	if err := c.check(what, repo); err != nil {
		return err
	}
	if number <= 0 {
		return c.fail(what, 0, "the number of an issue is more than 0")
	}
	return nil
}

// ListIssues returns all issues of the project, open and closed, the oldest first. Before that it reads which
// fields the project wants, so that an *issue.FieldsError comes before anything is written, also in a dry run.
func (c *Client) ListIssues(ctx context.Context, repo string) ([]issue.Issue, error) {
	what := "list the issues of " + repo
	if err := c.check(what, repo); err != nil {
		return nil, err
	}
	if _, err := c.typesOf(ctx, repo); err != nil {
		return nil, err
	}
	found, err := c.search(ctx, what, fmt.Sprintf(`project = "%s" ORDER BY key ASC`, issue.JiraKey(repo)))
	if err != nil {
		return nil, err
	}
	var all []issue.Issue
	last := 0
	for _, w := range found {
		n := numberIn(repo, w.Key)
		if n == 0 {
			return nil, c.fail(what, 0, fmt.Sprintf("the project has another key now: it has the issue %q", w.Key), ErrNoRepo)
		}
		one := c.issue(repo, w)
		if w.Properties == nil && isOurs(one) {
			// This server does not search with properties.
			if w, err = c.wire(ctx, what, repo, n, wanted); err != nil {
				return nil, err
			}
			one = c.issue(repo, w)
		}
		all = append(all, one)
		last = max(last, n)
	}
	// An issue whose creation was not answered can be missing in the index of the search, and would be created twice.
	for n, misses, end := last+1, 0, last+maxLate; misses < lateMisses && n <= end; n++ {
		one, err := c.GetIssue(ctx, repo, n)
		if status(err) == http.StatusNotFound {
			misses++
			continue
		}
		if err != nil {
			return nil, err
		}
		misses = 0
		all = append(all, one)
	}
	return all, nil
}

func isOurs(i issue.Issue) bool {
	for _, label := range i.Labels {
		if strings.HasPrefix(label.Name, "ideamill-") {
			return true
		}
	}
	return false
}

// search returns all issues that a query finds.
func (c *Client) search(ctx context.Context, what, jql string) ([]wireIssue, error) {
	cloud, err := c.isCloud(ctx)
	if err != nil {
		return nil, err
	}
	query := url.Values{"jql": {jql}, "maxResults": {strconv.Itoa(perPage)}, "fields": {wanted}, "properties": {property}}
	path := "/search"
	if cloud {
		path = "/search/jql"
	}
	var all []wireIssue
	for range maxPages {
		var page struct {
			Issues []wireIssue `json:"issues"`
			Next   string      `json:"nextPageToken"` // Cloud; empty on the last page
			Total  *int        `json:"total"`         // Data Center
		}
		if !cloud {
			query.Set("startAt", strconv.Itoa(len(all)))
		}
		if err := c.read(ctx, what, path+"?"+query.Encode(), &page); err != nil {
			return nil, err
		}
		if page.Issues == nil || !cloud && page.Total == nil {
			return nil, c.fail(what, 0, "the answer of Jira is no list of issues")
		}
		all = append(all, page.Issues...)
		if cloud && page.Next == "" || !cloud && (len(page.Issues) == 0 || len(all) >= *page.Total) {
			return all, nil
		}
		query.Set("nextPageToken", page.Next)
		if !cloud {
			query.Del("nextPageToken")
		}
	}
	return nil, c.fail(what, 0, fmt.Sprintf("there are more than %d pages", maxPages))
}

// texts returns the description in the kind of text that the server has, and the property that belongs to it.
func (c *Client) texts(ctx context.Context, title, body string) (description any, properties []any, err error) {
	cloud, err := c.isCloud(ctx)
	if err != nil {
		return nil, nil, err
	}
	text, mark := splitMark(body)
	description = wikiOf(parse(text))
	if cloud {
		description = adfOf(parse(text))
	}
	raw, err := json.Marshal(description)
	if err != nil {
		return nil, nil, fmt.Errorf("jira: encode a description: %w", err)
	}
	value := hidden{Mark: mark, Text: issue.TextHash(title, body), Sent: sentHash(title, raw)}
	return description, []any{map[string]any{"key": property, "value": value}}, nil
}

// CreateIssue creates an issue, with its hidden part in the same call, and returns it with its number.
func (c *Client) CreateIssue(ctx context.Context, repo string, in issue.New) (issue.Issue, error) {
	what := "create an issue in " + repo
	if err := c.check(what, repo); err != nil {
		return issue.Issue{}, err
	}
	if strings.TrimSpace(in.Title) == "" {
		return issue.Issue{}, c.fail(what, 0, "the title is empty")
	}
	t, err := c.typesOf(ctx, repo)
	if err != nil {
		return issue.Issue{}, err
	}
	description, properties, err := c.texts(ctx, in.Title, in.Body)
	if err != nil {
		return issue.Issue{}, err
	}
	fields := map[string]any{
		"project": map[string]string{"key": issue.JiraKey(repo)}, "issuetype": map[string]string{"id": t.ticket},
		"summary": in.Title, "description": description, "labels": append([]string{}, in.Labels...),
	}
	if in.Epic {
		fields["issuetype"] = map[string]string{"id": t.epic}
		if t.epicName != "" {
			fields[t.epicName] = in.Title
		}
	}
	r, err := c.api(ctx, what, http.MethodPost, "/issue", map[string]any{"fields": fields, "properties": properties})
	if err != nil {
		return issue.Issue{}, err
	}
	var made struct {
		Key string `json:"key"`
	}
	if err := c.do(ctx, r, &made); err != nil {
		return issue.Issue{}, err
	}
	n := numberIn(repo, made.Key)
	if n == 0 {
		return issue.Issue{}, c.fail(what, 0, "the answer of Jira has no key, or that of another project", ErrOutcomeUnknown)
	}
	out := issue.Issue{
		ID: issue.ID(n), Number: n, Title: in.Title, Body: in.Body, State: "open", URL: c.base + "/browse/" + made.Key,
		Hash: issue.TextHash(in.Title, in.Body),
	}
	_, out.Mark = splitMark(in.Body)
	for _, name := range in.Labels {
		out.Labels = append(out.Labels, issue.Label{Name: name})
	}
	return out, nil
}

// EditIssue changes title and body of an issue, always both, because the hidden part belongs to both. The status
// of an issue is never changed. The issue that comes back has only what was sent.
func (c *Client) EditIssue(ctx context.Context, repo string, number int, change issue.Change) (issue.Issue, error) {
	what := fmt.Sprintf("change %s of %s", Ref(repo, number), repo)
	if err := c.checkNumber(what, repo, number); err != nil {
		return issue.Issue{}, err
	}
	if change.State != nil {
		return issue.Issue{}, c.fail(what, 0, "Ideamill does not change the status of an issue in Jira")
	}
	if change.Title == nil || change.Body == nil {
		return issue.Issue{}, c.fail(what, 0, "the title and the body are changed together")
	}
	description, properties, err := c.texts(ctx, *change.Title, *change.Body)
	if err != nil {
		return issue.Issue{}, err
	}
	r, err := c.api(ctx, what, http.MethodPut, "/issue/"+Ref(repo, number), map[string]any{
		"fields": map[string]any{"summary": *change.Title, "description": description}, "properties": properties,
	})
	if err != nil {
		return issue.Issue{}, err
	}
	if err := c.do(ctx, r, nil); err != nil {
		return issue.Issue{}, err
	}
	return issue.Issue{
		ID: issue.ID(number), Number: number, Title: *change.Title, Body: *change.Body, State: "open",
		URL: c.base + "/browse/" + Ref(repo, number), Hash: issue.TextHash(*change.Title, *change.Body),
	}, nil
}

// CreateLabel makes no call: a label in Jira is there as soon as an issue has it.
func (c *Client) CreateLabel(_ context.Context, repo string, label issue.Label) error {
	what := fmt.Sprintf("use the label %q in %s", label.Name, repo)
	if err := c.check(what, repo); err != nil {
		return err
	}
	if label.Name == "" || strings.ContainsAny(label.Name, " \t\r\n") {
		return c.fail(what, 0, "the name of a label is not empty and has no space")
	}
	return nil
}

// epicOf returns the key of the epic of an issue as it is now, or "".
func (c *Client) epicOf(ctx context.Context, what, repo string, number int) (key, field string, err error) {
	t, err := c.typesOf(ctx, repo)
	if err != nil {
		return "", "", err
	}
	w, err := c.wire(ctx, what, repo, number, t.parent)
	if err != nil {
		return "", "", err
	}
	if t.parent == "parent" {
		var parent struct {
			Key string `json:"key"`
		}
		w.field(t.parent, &parent)
		return parent.Key, t.parent, nil
	}
	w.field(t.parent, &key)
	return key, t.parent, nil
}

// AddSubIssue puts an issue below its epic. One that a person put below another epic stays there.
func (c *Client) AddSubIssue(ctx context.Context, repo string, parent int, child issue.ID) error {
	number := int(child)
	what := fmt.Sprintf("put %s below the epic %s", Ref(repo, number), Ref(repo, parent))
	if err := c.checkNumber(what, repo, parent); err != nil {
		return err
	}
	present, field, err := c.epicOf(ctx, what, repo, number)
	if err != nil {
		return err
	}
	epic := Ref(repo, parent)
	if present == epic {
		return nil
	}
	if present != "" {
		// Jira would move it without a word.
		return c.fail(what, http.StatusUnprocessableEntity, "it is below "+present+" already: move it in Jira")
	}
	var value any = epic
	if field == "parent" {
		value = map[string]string{"key": epic}
	}
	r, err := c.api(ctx, what, http.MethodPut, "/issue/"+Ref(repo, number), map[string]any{"fields": map[string]any{field: value}})
	if err != nil {
		return err
	}
	return forGood(c.do(ctx, r, nil))
}

// ListSubIssues returns the issues of the project that are below an epic.
func (c *Client) ListSubIssues(ctx context.Context, repo string, number int) ([]issue.Issue, error) {
	what := fmt.Sprintf("list the issues below %s", Ref(repo, number))
	if err := c.checkNumber(what, repo, number); err != nil {
		return nil, err
	}
	t, err := c.typesOf(ctx, repo)
	if err != nil {
		return nil, err
	}
	field := t.parent
	if id, ok := strings.CutPrefix(field, "customfield_"); ok {
		field = "cf[" + id + "]" // its name differs with the language
	}
	found, err := c.search(ctx, what, field+" = "+Ref(repo, number))
	if err != nil {
		return nil, err
	}
	var here []issue.Issue
	for _, w := range found {
		if numberIn(repo, w.Key) != 0 {
			here = append(here, c.issue(repo, w))
		}
	}
	return here, nil
}

// AddBlockedBy links an issue to the one with the number blocker, which must be done first.
func (c *Client) AddBlockedBy(ctx context.Context, repo string, number int, blocker issue.ID) error {
	what := fmt.Sprintf("let %s wait for %s", Ref(repo, number), Ref(repo, int(blocker)))
	if err := c.checkNumber(what, repo, min(number, int(blocker))); err != nil {
		return err
	}
	// Jira reads this as "inwardIssue blocks outwardIssue", see docs/reference/jira-api.md.
	r, err := c.api(ctx, what, http.MethodPost, "/issueLink", map[string]any{
		"type":         map[string]string{"name": linkType},
		"inwardIssue":  map[string]string{"key": Ref(repo, int(blocker))},
		"outwardIssue": map[string]string{"key": Ref(repo, number)},
	})
	if err != nil {
		return err
	}
	return forGood(c.do(ctx, r, nil))
}

// ListBlockedBy returns the issues of the project that must be done before an issue.
func (c *Client) ListBlockedBy(ctx context.Context, repo string, number int) ([]issue.Issue, error) {
	w, err := c.wire(ctx, fmt.Sprintf("list what %s waits for", Ref(repo, number)), repo, number, "issuelinks")
	if err != nil {
		return nil, err
	}
	var links []struct {
		Type struct {
			Name string `json:"name"`
		} `json:"type"`
		Inward *wireIssue `json:"inwardIssue"` // the one that blocks; the other direction has only outwardIssue
	}
	w.field("issuelinks", &links)
	var here []issue.Issue
	for _, link := range links {
		if link.Type.Name == linkType && link.Inward != nil && numberIn(repo, link.Inward.Key) != 0 {
			here = append(here, c.issue(repo, *link.Inward))
		}
	}
	return here, nil
}

// forGood marks a link that Jira refuses however often it is asked: because of a field that is not on the screen,
// or a kind of link that the server does not have.
func forGood(err error) error {
	var e *Error
	if errors.As(err, &e) && (e.Status == http.StatusBadRequest || e.Status == http.StatusNotFound) {
		e.Status = http.StatusUnprocessableEntity
	}
	return err
}
