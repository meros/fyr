package roothelper

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
)

// The helper stops a script when its client's connection closes. A relay is a
// small process that holds that connection instead of fyrd, so the script goes
// on while Fyr restarts (V0.update-waits-for-work). It has no right of its
// own: the helper checks the passkey's answer it carries as it would fyrd's.

// File is a copy of the pending request's connection for a relay.
func (p *Pending) File() (*os.File, error) {
	uc, ok := p.c.c.(*net.UnixConn)
	if !ok || p.c.r.Buffered() > 0 {
		return nil, errors.New("fyr-root: this connection cannot be handed over")
	}
	return uc.File()
}

// Relay sends the assertion on in over the helper's connection conn, writes
// the script's output to out and returns its exit code.
func Relay(conn *os.File, in io.Reader, out io.Writer) int {
	fail := func(err error) int {
		fmt.Fprintf(out, "\n%v\n", err)
		return 255
	}
	var a Assertion
	if err := json.NewDecoder(in).Decode(&a); err != nil {
		return fail(err)
	}
	c, err := net.FileConn(conn)
	if err != nil {
		return fail(err)
	}
	conn.Close()
	p := &Pending{c: &Client{c: c, r: bufio.NewReaderSize(c, maxLine)}}
	exit, err := p.Approve(a, func(s string) { io.WriteString(out, s) })
	if err != nil {
		return fail(err)
	}
	return exit
}
