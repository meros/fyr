package roothelper

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"time"
)

// ErrNoHelper: no helper answers on the socket, or it speaks another
// version. fyrd then keeps the pkexec way (0051 1).
var ErrNoHelper = errors.New("no fyr-root helper of protocol version 1")

// Client is one connection to the helper, as the owner's user.
type Client struct {
	c      net.Conn
	r      *bufio.Reader
	Helper string // the helper's id
}

// Dial connects to the helper at path and reads its Hello.
func Dial(path string) (*Client, error) {
	c, err := net.DialTimeout("unix", path, 5*time.Second)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrNoHelper, err)
	}
	return newClient(c)
}

func newClient(c net.Conn) (*Client, error) {
	cl := &Client{c: c, r: bufio.NewReaderSize(c, maxLine)}
	c.SetReadDeadline(time.Now().Add(10 * time.Second))
	var h Hello
	if err := cl.recv(&h); err != nil {
		c.Close()
		return nil, err
	}
	c.SetReadDeadline(time.Time{})
	if h.FyrRoot != Version {
		c.Close()
		return nil, fmt.Errorf("%w (it speaks %d)", ErrNoHelper, h.FyrRoot)
	}
	cl.Helper = h.Helper
	return cl, nil
}

// Close closes the connection; while a script runs, that stops it.
func (c *Client) Close() error { return c.c.Close() }

func (c *Client) send(m Msg) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	_, err = c.c.Write(append(b, '\n'))
	return err
}

func (c *Client) recv(v any) error {
	line, err := c.r.ReadSlice('\n')
	if err != nil {
		return fmt.Errorf("%w: %v", ErrNoHelper, err)
	}
	var e struct {
		Error string `json:"error"`
	}
	if json.Unmarshal(line, &e) == nil && e.Error != "" {
		return errors.New("fyr-root: " + e.Error)
	}
	return json.Unmarshal(line, v)
}

// Keys lists the helper's keys in force. It closes the client.
func (c *Client) Keys() ([]KeyInfo, error) {
	defer c.Close()
	if err := c.send(Msg{Op: "keys"}); err != nil {
		return nil, err
	}
	var r Reply
	err := c.recv(&r)
	return r.Keys, err
}

// Remove takes a key out of force. It closes the client.
func (c *Client) Remove(idOrName string) error {
	defer c.Close()
	if err := c.send(Msg{Op: "remove", ID: idOrName}); err != nil {
		return err
	}
	var r Reply
	return c.recv(&r)
}

// Pending is a request the helper keeps, waiting for its assertion.
type Pending struct {
	c         *Client
	Challenge []byte
	Digest    string
	Expires   time.Time
	Keys      []KeyInfo
}

// Begin sends the request and returns the challenge the passkey must sign.
func (c *Client) Begin(req Request) (*Pending, error) {
	if err := c.send(Msg{Op: "run", Run: &req}); err != nil {
		c.Close()
		return nil, err
	}
	var r Reply
	if err := c.recv(&r); err != nil {
		c.Close()
		return nil, err
	}
	ch, err := b64.DecodeString(r.Challenge)
	if err != nil || len(ch) != 32 {
		c.Close()
		return nil, errors.New("fyr-root: a challenge that is not 32 bytes")
	}
	return &Pending{c: c, Challenge: ch, Digest: r.Digest, Expires: time.Unix(r.Expires, 0), Keys: r.Keys}, nil
}

// Close drops the request, or stops the script when it runs.
func (p *Pending) Close() error { return p.c.Close() }

// Approve sends the assertion. When the helper accepts it, out gets the
// script's output as it comes and Approve returns its exit code. It closes
// the client.
func (p *Pending) Approve(a Assertion, out func(string)) (int, error) {
	defer p.c.Close()
	if err := p.c.send(Msg{Op: "assert", Assertion: &a}); err != nil {
		return -1, err
	}
	var r Reply
	if err := p.c.recv(&r); err != nil {
		return -1, err
	}
	if !r.OK {
		return -1, errors.New("fyr-root: the assertion was not accepted")
	}
	for {
		var r Reply
		if err := p.c.recv(&r); err != nil {
			return -1, err
		}
		if r.Out != "" && out != nil {
			out(r.Out)
		}
		if r.Exit != nil {
			return *r.Exit, nil
		}
	}
}
