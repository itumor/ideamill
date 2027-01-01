// Package web holds the files of the page. It is a package because go:embed
// cannot reach a parent folder.
package web

import "embed"

// Files are the files that the browser may load, with index.html at the top.
// The modules are named one by one, because *.mjs would also serve the tests.
//
//go:embed *.html *.css *.svg app.mjs backlog.mjs code.mjs conversation.mjs design.mjs doubles.mjs feedback.mjs interview.mjs lessons.mjs newrepo.mjs notes.mjs plan.mjs planchanges.mjs progress.mjs publish.mjs quality.mjs recorder.mjs release.mjs repo.mjs requirements.mjs sessions.mjs specification.mjs trace.mjs voice.mjs watch.mjs wav.mjs words.mjs worklet.mjs writespec.mjs
var Files embed.FS
