// Package web holds the files of the page. It is a package because go:embed
// cannot reach a parent folder.
package web

import "embed"

// Files are the files that the browser may load, with index.html at the top.
//
//go:embed *.html *.css *.svg
var Files embed.FS
