package openspec

import (
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/itumor/ideamill/internal/plan"
	"github.com/itumor/ideamill/internal/session"
)

// technical is the technical design of a plan with the code that it rests on. Without a design it writes nothing.
type technical struct {
	design *plan.Design
	code   session.DesignCode
}

// writeContext adds the current state, which stands below Context.
func (t technical) writeContext(d *document) { t.writeParts(d, plan.TopicCurrentState) }

// writeDecisions adds the technical decisions, the other parts and the topics that do not apply, below Decisions.
func (t technical) writeDecisions(d *document) {
	if t.design == nil {
		return
	}
	var items []string
	for _, one := range t.design.Decisions {
		text := block(one.What)
		if text == "" {
			continue
		}
		if why := inline(one.Why); why != "" {
			text += " Why: " + why
		}
		if others := prefixed("", one.Alternatives); len(others) > 0 {
			text += " Not taken: " + strings.Join(others, "; ")
		}
		if links := t.links(one.Evidence); links != "" {
			text += " Code: " + links
		}
		items = append(items, text)
	}
	if len(items) > 0 {
		d.line("### Technical Decisions")
		d.list(items)
	}
	for _, topic := range plan.AllTopics() {
		if !slices.Contains([]string{plan.TopicCurrentState, plan.TopicMigration, plan.TopicRollback}, topic) {
			t.writeParts(d, topic)
		}
	}
	var skipped []string
	for _, one := range t.design.NotNeeded {
		if why := inline(one.Why); why != "" && slices.Contains(plan.AllTopics(), one.Topic) {
			skipped = append(skipped, title(one.Topic)+": "+why)
		}
	}
	if len(skipped) > 0 {
		d.line("### Topics That Do Not Apply")
		d.list(skipped)
	}
}

// writeEnd adds the migration with the way back, and what nobody answered yet, each if there is something to say.
func (t technical) writeEnd(d *document, brief session.Brief, p plan.Plan) {
	if t.design == nil {
		return
	}
	way := document{}
	t.writeParts(&way, plan.TopicMigration, plan.TopicRollback)
	if len(way.blocks) > 0 {
		d.line("## Migration Plan")
		d.blocks = append(d.blocks, way.blocks...)
	}
	open := blocks(brief.OpenPoints())
	for _, one := range p.Tickets {
		open = append(open, prefixed("`"+one.Key+"`: ", one.Open)...)
	}
	if len(open) > 0 {
		d.line("## Open Questions")
		d.list(open)
	}
}

// writeParts adds the parts about these topics, each with a heading of its own.
func (t technical) writeParts(d *document, topics ...string) {
	if t.design == nil {
		return
	}
	for _, topic := range topics {
		for _, part := range t.design.Parts {
			if part.Topic != topic || oneLine(part.Text) == "" {
				continue
			}
			d.line("### " + title(topic))
			d.paragraphs(part.Text)
			if links := t.links(part.Evidence); links != "" {
				d.line("Code: " + links)
			}
		}
	}
}

// title returns the heading of one of plan.AllTopics: "Data And States".
func title(topic string) string {
	words := strings.Fields(plan.TopicName(topic))
	for i, word := range words {
		words[i] = strings.ToUpper(word[:1]) + word[1:]
	}
	return strings.Join(words, " ")
}

// paragraphs writes each line of the text as a block of its own. Lines that start with "- " become a list.
func (d *document) paragraphs(text string) {
	var items []string
	flush := func() { d.list(items); items = nil }
	for line := range strings.Lines(text) {
		if item, ok := strings.CutPrefix(strings.TrimSpace(line), "- "); ok {
			if item = block(item); item != "" {
				items = append(items, item)
			}
			continue
		}
		if line = block(line); line != "" {
			flush()
			d.line(line)
		}
	}
	flush()
}

var (
	repoName  = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	commitSum = regexp.MustCompile(`^[0-9a-f]{7,64}$`)
	inLink    = regexp.MustCompile("[][\\\\`*_]")
)

// links names file, line and commit of the evidence with these numbers. Numbers that are not known are left out.
func (t technical) links(ids []string) string {
	var out []string
	for _, e := range t.code.Evidence {
		if !slices.Contains(ids, e.ID) {
			continue
		}
		text := inLink.ReplaceAllString(inline(e.File), `\$0`) + fmt.Sprintf(", line %d", e.Line)
		if !repoName.MatchString(t.code.Repo) || !commitSum.MatchString(t.code.Commit) {
			out = append(out, text)
			continue
		}
		parts := strings.Split(e.File, "/")
		for i, part := range parts {
			parts[i] = strings.NewReplacer("(", "%28", ")", "%29").Replace(url.PathEscape(part))
		}
		out = append(out, fmt.Sprintf("[%s, commit %s](https://github.com/%s/blob/%s/%s#L%d)",
			text, t.code.Commit[:7], t.code.Repo, t.code.Commit, strings.Join(parts, "/"), e.Line))
	}
	return strings.Join(out, ", ")
}
