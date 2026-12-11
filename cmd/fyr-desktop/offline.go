//go:build linux && cgo

package main

import (
	"html"
	"net/url"
)

// offlinePage is what the window shows while fyrd does not answer; it loads
// Fyr again by itself when fyrd's feed comes back (app.feedUp).
func offlinePage(why string, installed bool) string {
	hint := "This window opens Fyr as soon as it is back. Start Fyr with <code>fyr</code> to reconnect."
	if installed {
		hint = "This window opens Fyr as soon as it is back. Resume in the tray menu starts it."
	}
	return "data:text/html;charset=utf-8," + url.PathEscape(`<!doctype html><meta charset="utf-8"><meta name="color-scheme" content="light dark"><title>Fyr</title>
<style>body{font:15px/1.5 system-ui,sans-serif;margin:0;display:grid;place-items:center;height:100vh;color:#1f1b16;background:#f9f6f1}
@media (prefers-color-scheme:dark){body{color:#eee8e0;background:#161412}p{color:#a39b92}code{background:#211e1b;color:#eee8e0}}
div{max-width:30em;padding:24px}h2{font-size:18px;font-weight:600;margin:0 0 10px}p{color:#6e665e;margin:.6em 0}
code{font:13px ui-monospace,monospace;padding:2px 6px;border-radius:6px;background:#f3eee7;color:#1f1b16}</style>
<div><h2>Fyr is not answering</h2><p>`+html.EscapeString(why)+`</p>
<p>`+hint+`</p></div>`)
}
