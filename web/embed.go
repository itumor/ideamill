// Package web holds the files of the page. It is a package because go:embed
// cannot reach a parent folder.
package web

import "embed"

// Files are the files that the browser may load, with index.html at the top.
// The modules are named one by one, because *.mjs would also serve the tests.
// A new module gets a line of its own at its place in the alphabet, so that two
// changes that each add a module do not touch the same line.
//
//go:embed *.html
//go:embed *.css
//go:embed *.svg
//go:embed app.mjs
//go:embed backlog.mjs
//go:embed bold.mjs
//go:embed code.mjs
//go:embed conversation.mjs
//go:embed decisions.mjs
//go:embed design.mjs
//go:embed details.mjs
//go:embed doubles.mjs
//go:embed draft.mjs
//go:embed feedback.mjs
//go:embed frontdoor.mjs
//go:embed interview.mjs
//go:embed lessons.mjs
//go:embed newrepo.mjs
//go:embed norequirement.mjs
//go:embed notes.mjs
//go:embed parts.mjs
//go:embed plan.mjs
//go:embed planchanges.mjs
//go:embed progress.mjs
//go:embed publish.mjs
//go:embed quality.mjs
//go:embed quick.mjs
//go:embed quickbuild.mjs
//go:embed quickpage.mjs
//go:embed quickvoice.mjs
//go:embed recorder.mjs
//go:embed release.mjs
//go:embed repo.mjs
//go:embed requirements.mjs
//go:embed revisions.mjs
//go:embed roadmap.mjs
//go:embed roadmappage.mjs
//go:embed sessions.mjs
//go:embed settle.mjs
//go:embed specification.mjs
//go:embed speech.mjs
//go:embed step.mjs
//go:embed trace.mjs
//go:embed voice.mjs
//go:embed watch.mjs
//go:embed wav.mjs
//go:embed words.mjs
//go:embed worklet.mjs
//go:embed writespec.mjs
var Files embed.FS
