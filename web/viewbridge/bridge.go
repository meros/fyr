// Package viewbridge holds the scripts the host puts into the HTML pages it serves in a sandbox: the live view's
// bridge (SPEC 0.5 V0.37) and the viewer's zoom (V0.viewer-zoom). Each .html file is its one source: the host embeds
// it here, and the client's mock (web/src/mock/mock-previews.ts) and the layout test import the same files, so the
// tests drive what the host serves (V0.single-sources).
package viewbridge

import (
	_ "embed"
	"regexp"
	"strings"
)

//go:embed bridge.html
var bridge string

//go:embed zoom.html
var zoom string

// HTML is the bridge: a <script> and a <style>, put first in a view page's <head>.
var HTML = strings.TrimSpace(bridge)

// Zoom tells the viewer about the page's pinch, pan, ctrl+wheel and double tap while it is full screen, so the viewer
// can scale the page the way a browser zooms one (V0.viewer-zoom). Every HTML page the host serves in a sandbox has it.
var Zoom = strings.TrimSpace(zoom)

var (
	headTag    = regexp.MustCompile(`(?i)<head(\s[^>]*)?>`)
	htmlTag    = regexp.MustCompile(`(?i)<html(\s[^>]*)?>`)
	doctypeTag = regexp.MustCompile(`(?i)^\s*<!doctype[^>]*>`)
)

// Prepend puts snippet first in the page's <head>: after <head>, else after <html>, else after the doctype (before it
// the page would lay out in quirks mode), else first.
func Prepend(page, snippet string) string {
	if loc := headTag.FindStringIndex(page); loc != nil {
		return page[:loc[1]] + snippet + page[loc[1]:]
	}
	if loc := htmlTag.FindStringIndex(page); loc != nil {
		return page[:loc[1]] + "<head>" + snippet + "</head>" + page[loc[1]:]
	}
	if loc := doctypeTag.FindStringIndex(page); loc != nil {
		return page[:loc[1]] + snippet + page[loc[1]:]
	}
	return snippet + page
}

// WithZoom is the page with Zoom first in its head.
func WithZoom(page []byte) []byte {
	return []byte(Prepend(string(page), Zoom))
}
