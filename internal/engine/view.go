package engine

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/web/viewbridge"
)

// viewBridge is put at the top of every view page (SPEC 0.5 V0.37). It
// speaks the MCP Apps message names with the host page: state arrives as
// ui/notifications/state, a press leaves as ui/message, the height as
// ui/notifications/size-changed. The page reads window.fyr.state, calls
// fyr.onState(fn), fyr.send(text) and fyr.run(id); an element with
// data-send="text" sends on a click, one with data-action="id" runs the
// view's action with that id (V0.60, ui/action), and data-text="a.b" shows
// that state field. A pressed
// data-send element shows feedback at once (busy, then Sent or Not sent),
// whatever the page itself does (V0.37). Its one source is web/viewbridge/bridge.html,
// which the client's mock serves too (V0.single-sources).
var viewBridge = viewbridge.HTML

// viewPage wraps a fragment in the Fyr theme and puts the bridge first.
func viewPage(html string) string {
	if !strings.Contains(strings.ToLower(html), "<html") {
		html = themePage("Live view", html)
	}
	return viewbridge.Prepend(html, viewBridge)
}

// ViewOff refuses a view tool while the thread's live view is off (see
// tools.viewHost).
func (e *Engine) ViewOff(th string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if t := e.threads[th]; t != nil && t.ViewOn() {
		return nil
	}
	return errors.New("the live view is off in this thread; only the owner turns it on, and Fyr tells you when they do")
}

// PublishView stores the live view's page once by content and publishes it
// with state (V0.37); it returns the page's id.
func (e *Engine) PublishView(th, html string, state map[string]any) (string, error) {
	if e.Attach == nil {
		return "", errors.New("Fyr has no attachment store")
	}
	sum := sha256.Sum256([]byte(html))
	id, err := e.storeOnce("view:"+hex.EncodeToString(sum[:]), func() (string, error) {
		m, err := e.Attach.Save("view.html", "text/html", strings.NewReader(viewPage(html)))
		return m.ID, err
	})
	if err != nil {
		return "", err
	}
	if _, err := e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindViewPublish, Thread: th, Args: core.ViewPublishArgs{PageID: id, State: state}}); err != nil {
		return "", err
	}
	return id, nil
}
