package roothelper

import (
	"bufio"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
)

// SystemPath is the PATH a script runs with when the helper is given none:
// the system's, never the owner's (0051 2.5).
const SystemPath = "/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

// Server is one helper process. Under systemd's Accept=yes each connection
// is its own process, so a Server serves one connection; tests serve many.
type Server struct {
	Store Store
	// Owner is the one uid whose connections are served (0051 1).
	Owner int
	// Path is the PATH of the scripts; empty is SystemPath.
	Path string
	// Log writes the journal lines; nil is the standard logger (stderr,
	// which the unit sends to the journal).
	Log *log.Logger
	// Now is the clock; nil is time.Now.
	Now func() time.Time
	// StopGrace is how long a stopped script has between SIGTERM and
	// SIGKILL; 0 is 5 s.
	StopGrace time.Duration
}

func (s *Server) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Server) logf(format string, a ...any) {
	l := s.Log
	if l == nil {
		l = log.Default()
	}
	l.Printf(format, a...)
}

// conn is one connection's line reader and writer.
type conn struct {
	c  net.Conn
	r  *bufio.Reader
	mu sync.Mutex
}

func (c *conn) send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.c.Write(append(b, '\n'))
	return err
}

func (c *conn) read() (Msg, error) {
	var m Msg
	line, err := c.r.ReadSlice('\n')
	if errors.Is(err, bufio.ErrBufferFull) {
		return m, errors.New("a line is too long")
	}
	if err != nil {
		return m, err
	}
	dec := json.NewDecoder(strings.NewReader(string(line)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, fmt.Errorf("not a message: %v", err)
	}
	return m, nil
}

// Serve serves one connection from peer uid. It closes c.
func (s *Server) Serve(c net.Conn, uid int) {
	defer c.Close()
	cn := &conn{c: c, r: bufio.NewReaderSize(c, maxLine)}
	fail := func(format string, a ...any) {
		msg := fmt.Sprintf(format, a...)
		s.logf("refused: %s", msg)
		cn.send(Reply{Error: msg})
	}
	if uid != s.Owner {
		fail("uid %d is not the owner's", uid)
		return
	}
	id, err := s.Store.HelperID()
	if err != nil {
		fail("state: %v", err)
		return
	}
	if cn.send(Hello{FyrRoot: Version, Helper: id}) != nil {
		return
	}
	// Nothing waits longer than a challenge lives before the script runs.
	c.SetReadDeadline(s.now().Add(ChallengeTTL + 10*time.Second))
	m, err := cn.read()
	if err != nil {
		if !errors.Is(err, io.EOF) {
			fail("%v", err)
		}
		return
	}
	switch m.Op {
	case "keys":
		ks, err := s.Store.List()
		if err != nil {
			fail("keys: %v", err)
			return
		}
		if ks == nil {
			ks = []KeyInfo{}
		}
		cn.send(Reply{OK: true, Keys: ks})
	case "remove":
		k, err := s.Store.Remove(m.ID)
		if err != nil {
			fail("remove: %v", err)
			return
		}
		s.logf("removed key %s (%s) at the owner's request", k.ID, k.Name)
		cn.send(Reply{OK: true})
	case "run":
		if m.Run == nil {
			fail("run without a request")
			return
		}
		helper, _ := hex.DecodeString(id)
		s.run(cn, helper, *m.Run, fail)
	default:
		fail("unknown op %q", m.Op)
	}
}

// run is 0051 2: keep the request, make the challenge, check the one
// assertion, drop the challenge, run the kept request.
func (s *Server) run(cn *conn, helper []byte, req Request, fail func(string, ...any)) {
	if err := req.Check(); err != nil {
		fail("%v", err)
		return
	}
	// The request is copied: nothing the client sends later can change it.
	kept := Request{Argv: append([]string(nil), req.Argv...), Dir: req.Dir, TimeoutSec: req.TimeoutSec}
	digest := kept.Digest()
	nonce := make([]byte, 32)
	if _, err := rand.Read(nonce); err != nil {
		fail("nonce: %v", err)
		return
	}
	expires := s.now().Add(ChallengeTTL).Truncate(time.Second)
	chal := Challenge(helper, nonce, expires, digest)
	ks, err := s.Store.List()
	if err != nil {
		fail("keys: %v", err)
		return
	}
	if len(ks) == 0 {
		fail("this helper has no keys; add one at the machine with fyr root key add")
		return
	}
	if cn.send(Reply{Challenge: b64.EncodeToString(chal), Digest: hex.EncodeToString(digest[:]), Expires: expires.Unix(), Keys: ks}) != nil {
		return
	}
	m, err := cn.read()
	if err != nil {
		if !errors.Is(err, io.EOF) {
			fail("%v", err)
		}
		return
	}
	if m.Op != "assert" || m.Assertion == nil {
		fail("expected an assertion, got %q", m.Op)
		return
	}
	// One try: this connection reads no second assertion, and the challenge
	// lives only in this process, which ends with the connection.
	if !s.now().Before(expires) {
		fail("the challenge expired")
		return
	}
	who, err := s.Store.verify(*m.Assertion, chal)
	if err != nil {
		fail("digest %x: %v", digest, err)
		return
	}
	s.logf("approved digest=%x key=%s name=%q dir=%s argv=%q", digest, who.ID, who.Name, kept.Dir, kept.Argv)
	cn.c.SetReadDeadline(time.Time{})
	if cn.send(Reply{OK: true}) != nil {
		return
	}
	exit := s.exec(cn, kept)
	s.logf("ran digest=%x key=%s exit=%d", digest, who.ID, exit)
	cn.send(Reply{Exit: &exit})
}

// exec runs the kept request as this process's user (root), with a fixed
// environment and the system's PATH, streams its output, and stops it when
// the time limit ends or the client closes the connection.
func (s *Server) exec(cn *conn, req Request) int {
	path := s.Path
	if path == "" {
		path = SystemPath
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Duration(req.TimeoutSec)*time.Second)
	defer cancel()
	// The client's next byte or its close stops the script.
	go func() {
		var b [1]byte
		cn.r.Read(b[:])
		cancel()
	}()
	argv0 := req.Argv[0]
	if !strings.Contains(argv0, "/") {
		p, err := lookPath(argv0, path)
		if err != nil {
			cn.send(Reply{Out: err.Error() + "\n"})
			return 127
		}
		argv0 = p
	}
	cmd := exec.Command(argv0, req.Argv[1:]...)
	cmd.Args[0] = req.Argv[0]
	cmd.Dir = req.Dir
	cmd.Env = []string{"PATH=" + path, "HOME=/root", "USER=root", "LOGNAME=root", "SHELL=/bin/sh", "LANG=C.UTF-8"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	pr, pw, err := os.Pipe()
	if err != nil {
		cn.send(Reply{Out: err.Error() + "\n"})
		return -1
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		pw.Close()
		pr.Close()
		cn.send(Reply{Out: err.Error() + "\n"})
		return 127
	}
	pw.Close()
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			grace := s.StopGrace
			if grace == 0 {
				grace = 5 * time.Second
			}
			syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
			select {
			case <-done:
			case <-time.After(grace):
				syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
			}
		case <-done:
		}
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := pr.Read(buf)
		if n > 0 {
			cn.send(Reply{Out: string(buf[:n])})
		}
		if err != nil {
			break
		}
	}
	pr.Close()
	err = cmd.Wait()
	close(done)
	if ctx.Err() == context.DeadlineExceeded {
		cn.send(Reply{Out: "\nstopped after the time limit\n"})
	}
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
			return 128 + int(ws.Signal())
		}
		return ee.ExitCode()
	case err != nil:
		return -1
	}
	return 0
}

// lookPath finds name in path, not in this process's PATH.
func lookPath(name, path string) (string, error) {
	for _, d := range strings.Split(path, ":") {
		if d == "" || d[0] != '/' {
			continue
		}
		p := d + "/" + name
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() && fi.Mode()&0o111 != 0 {
			return p, nil
		}
	}
	return "", fmt.Errorf("%s: not found in %s", name, path)
}
