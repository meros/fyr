package viewbridge

import (
	"strings"
	"testing"
)

// V0.viewer-zoom: a script goes first in the page's head, never before its doctype (the page would lay out in quirks
// mode) and never into a <header>.
func TestPrepend(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"<!doctype html><html><head><title>t</title></head></html>", "<!doctype html><html><head>S<title>t</title></head></html>"},
		{"<HTML lang=en><HEAD data-x=1><title>t</title>", "<HTML lang=en><HEAD data-x=1>S<title>t</title>"},
		{"<html lang=en><body><header>h</header></body></html>", "<html lang=en><head>S</head><body><header>h</header></body></html>"},
		{"<!doctype html><meta charset=utf-8><p>x", "<!doctype html>S<meta charset=utf-8><p>x"},
		{"  <!DOCTYPE html>\n<p>x", "  <!DOCTYPE html>S\n<p>x"},
		{"<p>x</p><header>h</header>", "S<p>x</p><header>h</header>"},
	} {
		if got := Prepend(c.in, "S"); got != c.want {
			t.Errorf("Prepend(%q)\n got %q\nwant %q", c.in, got, c.want)
		}
	}
	if !strings.HasPrefix(Zoom, "<script>") || !strings.HasSuffix(Zoom, "</script>") {
		t.Fatalf("the zoom script is not one <script>: %.40q", Zoom)
	}
}
