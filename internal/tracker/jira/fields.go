package jira

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/tracker/issue"
)

// types is what a project wants of an epic and of a ticket.
type types struct {
	epic, ticket string // ids of the types of issues
	parent       string // id of the field with the epic of a ticket
	epicName     string // id of the field with the short name of an epic, or ""
}

const (
	// The kinds of the fields that Jira Software adds. Their ids differ on each server.
	customEpicLink = "com.pyxis.greenhopper.jira:gh-epic-link"
	customEpicName = "com.pyxis.greenhopper.jira:gh-epic-label"

	pageOfFields = 50
)

type issueType struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Plain   string `json:"untranslatedName"` // Cloud
	Subtask bool   `json:"subtask"`
	Level   *int   `json:"hierarchyLevel"` // Cloud: 1 for epics, 0 for what is below them
}

func (t issueType) is(name string) bool {
	return strings.EqualFold(t.Name, name) || strings.EqualFold(t.Plain, name)
}

type field struct {
	ID         string `json:"fieldId"`
	Name       string `json:"name"`
	Required   bool   `json:"required"`
	HasDefault bool   `json:"hasDefaultValue"`
	Schema     struct {
		Custom string `json:"custom"`
	} `json:"schema"`
}

// typesOf reads once which types of issues a project has and which fields they want. Those that Ideamill cannot fill
// are named in an *issue.FieldsError.
func (c *Client) typesOf(ctx context.Context, repo string) (*types, error) {
	key := issue.JiraKey(repo)
	c.knownMu.Lock()
	known := c.types[key]
	c.knownMu.Unlock()
	if known != nil {
		return known, nil
	}
	cloud, err := c.isCloud(ctx)
	if err != nil {
		return nil, err
	}
	what := "read which fields " + repo + " wants"
	base := "/issue/createmeta/" + key + "/issuetypes"
	all, err := pages(ctx, c, what, base, func(p metaPage[issueType]) []issueType { return p.IssueTypes })
	if status(err) == http.StatusNotFound {
		return nil, c.fail(what, http.StatusNotFound, "the key is wrong, or the token may not create issues in the project", ErrNoRepo)
	}
	if err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, c.fail(what, http.StatusForbidden, "the token may not create issues in the project")
	}

	epic, ticket := choose(all)
	refused := &issue.FieldsError{Repo: repo}
	if epic == nil {
		refused.Fields = append(refused.Fields, `the project has no type "Epic"`)
	}
	if ticket == nil {
		refused.Fields = append(refused.Fields, `the project has no type for tickets, such as "Task"`)
	}
	if len(refused.Fields) > 0 {
		return nil, refused
	}
	found := &types{epic: epic.ID, ticket: ticket.ID}
	if cloud {
		found.parent = "parent"
	}
	for _, t := range []*issueType{epic, ticket} {
		fields, err := pages(ctx, c, what, base+"/"+t.ID, func(p metaPage[field]) []field { return p.Fields })
		if err != nil {
			return nil, err
		}
		filled := []string{"project", "issuetype", "summary", "description", "labels", "reporter"} // Jira fills the last one
		for _, f := range fields {
			switch {
			case t == epic && f.Schema.Custom == customEpicName:
				found.epicName = f.ID
				filled = append(filled, f.ID)
			case t == ticket && !cloud && f.Schema.Custom == customEpicLink:
				found.parent = f.ID
			}
		}
		for _, f := range fields {
			if f.Required && !f.HasDefault && !slices.Contains(filled, f.ID) {
				refused.Fields = append(refused.Fields, fmt.Sprintf("%q is required for the type %q", shorten(f.Name), shorten(t.Name)))
			}
		}
		for _, name := range []string{"summary", "description", "labels"} {
			if !slices.ContainsFunc(fields, func(f field) bool { return f.ID == name }) {
				refused.Fields = append(refused.Fields, fmt.Sprintf("%q is missing in the type %q", name, shorten(t.Name)))
			}
		}
	}
	if found.parent == "" {
		refused.Fields = append(refused.Fields, fmt.Sprintf("%q is missing in the type %q", "Epic Link", shorten(ticket.Name)))
	}
	if len(refused.Fields) > 0 {
		return nil, refused
	}
	c.knownMu.Lock()
	defer c.knownMu.Unlock()
	c.types[key] = found
	return found, nil
}

// choose finds the type of an epic and that of a ticket.
func choose(all []issueType) (epic, ticket *issueType) {
	level := func(t issueType, want int) bool { return t.Level == nil || *t.Level == want }
	for i, t := range all {
		if t.Subtask {
			continue
		}
		if t.is("Epic") || t.Level != nil && *t.Level == 1 && epic == nil {
			epic = &all[i]
		}
	}
	best := 0
	for i, t := range all {
		if t.Subtask || &all[i] == epic || !level(t, 0) {
			continue
		}
		score := 1 // the first one, whatever its name
		switch {
		case t.is("Task"):
			score = 3
		case t.is("Story"):
			score = 2
		}
		if score > best {
			ticket, best = &all[i], score
		}
	}
	return epic, ticket
}

// metaPage is a page of types or fields. Cloud names the list after what is in it, Data Center calls it values.
type metaPage[T any] struct {
	IssueTypes []T   `json:"issueTypes"`
	Fields     []T   `json:"fields"`
	Values     []T   `json:"values"`
	Total      int   `json:"total"`
	Last       *bool `json:"isLast"`
}

func pages[T any](ctx context.Context, c *Client, what, path string, named func(metaPage[T]) []T) ([]T, error) {
	var all []T
	for range maxPages {
		var page metaPage[T]
		if err := c.read(ctx, what, fmt.Sprintf("%s?startAt=%d&maxResults=%d", path, len(all), pageOfFields), &page); err != nil {
			return nil, err
		}
		items := append(named(page), page.Values...)
		all = append(all, items...)
		unsaid := page.Last == nil && page.Total == 0 && len(items) < pageOfFields
		if len(items) == 0 || unsaid || page.Last != nil && *page.Last || page.Total > 0 && len(all) >= page.Total {
			return all, nil
		}
	}
	return nil, c.fail(what, 0, fmt.Sprintf("there are more than %d pages", maxPages))
}
