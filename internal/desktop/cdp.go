package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/meros/fyr/internal/cdp"
)

// V0.desktop-chromium: the app drives its Chromium window over the DevTools
// protocol on --remote-debugging-pipe (internal/cdp, V0.cdp-client). This
// file is the window's way of calling it: every call waits 10 s at most, and
// a pipe that ended means the owner closed the window.

// errCDPClosed: the browser went away (the owner closed the window).
var errCDPClosed = errors.New("the window is closed")

// callTimeout bounds one call's wait for its answer.
const callTimeout = 10 * time.Second

type cdpConn struct{ *cdp.Conn }

// newCDP reads r until it ends; see cdp.New.
func newCDP(r io.Reader, w io.Writer, onEvent func(cdp.Msg)) *cdpConn {
	return &cdpConn{cdp.New(r, w, onEvent)}
}

// call sends one command and waits for its answer (10 s at most); out, when
// not nil, takes the result.
func (c *cdpConn) call(session, method string, params any, out any) error {
	ctx, cancel := context.WithTimeout(context.Background(), callTimeout)
	defer cancel()
	r, err := c.Call(ctx, session, method, params)
	switch {
	case errors.Is(err, cdp.ErrClosed):
		return errCDPClosed
	case errors.Is(err, context.DeadlineExceeded):
		return fmt.Errorf("%s: no answer in 10 s", method)
	case err != nil:
		return err
	}
	if out != nil && len(r) > 0 {
		return json.Unmarshal(r, out)
	}
	return nil
}

// send is a call whose answer nobody waits for; an error is only logged by
// the caller's choice, so it is dropped here.
func (c *cdpConn) send(session, method string, params any) {
	go func() { _ = c.call(session, method, params, nil) }()
}
