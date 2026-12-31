// Package web carries the page's files so they travel with the binary.
package web

import "embed"

// FS holds the page and its assets.
//
//go:embed index.html app.js style.css
var FS embed.FS
