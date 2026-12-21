package roothelper

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/meros/fyr/internal/webauthn/softkey"
)

const (
	origin = "https://phone.example.ts.net"
	rpID   = "phone.example.ts.net"
	owner  = 1000
)

// rig is a helper with one key added, served over in-memory pipes.
type rig struct {
	t    *testing.T
	srv  *Server
	key  *softkey.Key
	logs *bytes.Buffer
	mu   sync.Mutex
	now  time.Time
	dir  string // a work folder for the scripts
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, key: softkey.New(), logs: &bytes.Buffer{}, now: time.Unix(1_800_000_000, 0), dir: t.TempDir()}
	r.srv = &Server{
		Store:     Store{Dir: filepath.Join(t.TempDir(), "state"), Fixed: filepath.Join(t.TempDir(), "keys.json")},
		Owner:     owner,
		Path:      os.Getenv("PATH"),
		Log:       log.New(&lockedBuf{b: r.logs, mu: &r.mu}, "", 0),
		Now:       func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.now },
		StopGrace: 200 * time.Millisecond,
	}
	if err := r.srv.Store.Add(r.keyRecord(r.key, "phone"), r.now); err != nil {
		t.Fatal(err)
	}
	return r
}

type lockedBuf struct {
	b  *bytes.Buffer
	mu *sync.Mutex
}

func (w *lockedBuf) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (r *rig) log() string { r.mu.Lock(); defer r.mu.Unlock(); return r.logs.String() }

func (r *rig) advance(d time.Duration) { r.mu.Lock(); r.now = r.now.Add(d); r.mu.Unlock() }

func (r *rig) keyRecord(k *softkey.Key, name string) Key {
	return Key{ID: b64.EncodeToString(k.ID), Name: name, PublicKey: b64.EncodeToString(k.COSE()), RPID: rpID, Origins: []string{origin}}
}

// dial serves one connection from uid and returns the client end.
func (r *rig) dial(uid int) (*Client, error) {
	a, b := net.Pipe()
	go r.srv.Serve(a, uid)
	return newClient(b)
}

func (r *rig) client() *Client {
	r.t.Helper()
	c, err := r.dial(owner)
	if err != nil {
		r.t.Fatal(err)
	}
	return c
}

func (r *rig) req(script string) Request {
	return Request{Argv: []string{"sh", "-c", script}, Dir: r.dir, TimeoutSec: 30}
}

func assertion(resp softkey.Response) Assertion {
	return Assertion{ID: resp.ID, ClientDataJSON: resp.ClientDataJSON, AuthenticatorData: resp.AuthenticatorData, Signature: resp.Signature}
}

// approve runs script through a challenge signed by sign.
func (r *rig) approve(script string, sign func(chal []byte) softkey.Response) (string, int, error) {
	r.t.Helper()
	p, err := r.client().Begin(r.req(script))
	if err != nil {
		return "", -1, err
	}
	var out strings.Builder
	exit, err := p.Approve(assertion(sign(p.Challenge)), func(s string) { out.WriteString(s) })
	return out.String(), exit, err
}

func (r *rig) good(chal []byte) softkey.Response { return r.key.Get(chal, origin, rpID) }

func TestOnePasskeyApprovalRunsTheKeptScriptOnce(t *testing.T) {
	r := newRig(t)
	out, exit, err := r.approve("echo hello; echo $PWD; exit 3", r.good)
	if err != nil {
		t.Fatal(err)
	}
	if exit != 3 || out != "hello\n"+r.dir+"\n" {
		t.Fatalf("exit %d, out %q", exit, out)
	}
	if l := r.log(); !strings.Contains(l, "approved digest=") || !strings.Contains(l, "exit=3") || !strings.Contains(l, `name="phone"`) {
		t.Fatalf("journal:\n%s", l)
	}
}

func TestTheChallengeCoversTheHelperTheRequestAndTheExpiry(t *testing.T) {
	d1 := Request{Argv: []string{"sh", "-c", "true"}, Dir: "/", TimeoutSec: 30}.Digest()
	for _, other := range []Request{
		{Argv: []string{"sh", "-c", "true "}, Dir: "/", TimeoutSec: 30},
		{Argv: []string{"sh", "-c", "true"}, Dir: "/tmp", TimeoutSec: 30},
		{Argv: []string{"sh", "-c", "true"}, Dir: "/", TimeoutSec: 31},
		{Argv: []string{"sh -c", "true"}, Dir: "/", TimeoutSec: 30},
	} {
		if other.Digest() == d1 {
			t.Fatalf("%+v has the digest of the first request", other)
		}
	}
	h, n, at := []byte("helper-a"), []byte("nonce"), time.Unix(100, 0)
	c := Challenge(h, n, at, d1)
	for i, o := range [][]byte{
		Challenge([]byte("helper-b"), n, at, d1),
		Challenge(h, []byte("nonce2"), at, d1),
		Challenge(h, n, at.Add(time.Second), d1),
		Challenge(h, n, at, Request{Argv: []string{"x"}, Dir: "/", TimeoutSec: 1}.Digest()),
	} {
		if bytes.Equal(o, c) {
			t.Fatalf("variant %d makes the same challenge", i)
		}
	}
}

func TestAssertionsThatDoNotProveTheOwnerApprovedThisScriptAreRefused(t *testing.T) {
	r := newRig(t)
	stranger := softkey.New()
	cases := map[string]func(chal []byte) softkey.Response{
		"a key the helper does not have": func(chal []byte) softkey.Response { return stranger.Get(chal, origin, rpID) },
		"another origin":                 func(chal []byte) softkey.Response { return r.key.Get(chal, "https://evil.example", rpID) },
		"another RP ID":                  func(chal []byte) softkey.Response { return r.key.Get(chal, origin, "example.ts.net") },
		"another challenge": func(chal []byte) softkey.Response {
			return r.key.Get(append([]byte{chal[0] ^ 1}, chal[1:]...), origin, rpID)
		},
		"a create, not a get": func(chal []byte) softkey.Response {
			return r.key.GetWith(softkey.ClientData("webauthn.create", chal, origin), rpID)
		},
		"no user verification": func(chal []byte) softkey.Response {
			r.key.NoUV = true
			defer func() { r.key.NoUV = false }()
			return r.good(chal)
		},
		"no user present": func(chal []byte) softkey.Response {
			r.key.NoUP = true
			defer func() { r.key.NoUP = false }()
			return r.good(chal)
		},
		"a signature that was changed": func(chal []byte) softkey.Response {
			resp := r.good(chal)
			sig, _ := b64.DecodeString(resp.Signature)
			sig[len(sig)-1] ^= 1
			resp.Signature = b64.EncodeToString(sig)
			return resp
		},
		"a counter that went back": func(chal []byte) softkey.Response {
			r.key.Count = 0
			return r.good(chal)
		},
	}
	// One good run first, so the counter is above 0.
	if _, _, err := r.approve("true", r.good); err != nil {
		t.Fatal(err)
	}
	r.key.Count = 5
	if _, _, err := r.approve("true", r.good); err != nil {
		t.Fatal(err)
	}
	for name, sign := range cases {
		marker := filepath.Join(r.dir, "ran")
		_, _, err := r.approve("touch "+marker, sign)
		t.Logf("%s: %v", name, err)
		if err == nil {
			t.Errorf("%s: approved", name)
		}
		if _, serr := os.Stat(marker); serr == nil {
			t.Errorf("%s: the script ran", name)
			os.Remove(marker)
		}
		r.key.Count = 10 // ahead of what the helper keeps
	}
}

func TestAnAssertionIsGoodForItsOneRequestOnly(t *testing.T) {
	r := newRig(t)
	// A replay: the same assertion, sent for a second request.
	p1, err := r.client().Begin(r.req("echo one"))
	if err != nil {
		t.Fatal(err)
	}
	resp := r.good(p1.Challenge)
	if _, err := p1.Approve(assertion(resp), nil); err != nil {
		t.Fatal(err)
	}
	p2, err := r.client().Begin(r.req("echo two"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p2.Approve(assertion(resp), nil); err == nil {
		t.Fatal("a replayed assertion ran a second script")
	}
	// Two requests at once: the assertion for one does not run the other.
	pa, _ := r.client().Begin(r.req("echo a"))
	pb, _ := r.client().Begin(r.req("echo b"))
	defer pa.Close()
	if _, err := pb.Approve(assertion(r.good(pa.Challenge)), nil); err == nil {
		t.Fatal("an assertion over one request ran another")
	}
}

func TestTheHelperRunsTheRequestItKeptNotOneSentLater(t *testing.T) {
	r := newRig(t)
	a, b := net.Pipe()
	go r.srv.Serve(a, owner)
	br := bufio.NewReader(b)
	line := func() Reply {
		t.Helper()
		l, err := br.ReadBytes('\n')
		if err != nil {
			t.Fatal(err)
		}
		var rep Reply
		json.Unmarshal(l, &rep)
		return rep
	}
	send := func(v any) {
		j, _ := json.Marshal(v)
		b.Write(append(j, '\n'))
	}
	line() // hello
	send(Msg{Op: "run", Run: &Request{Argv: []string{"sh", "-c", "echo kept"}, Dir: r.dir, TimeoutSec: 30}})
	ch := line()
	chal, _ := b64.DecodeString(ch.Challenge)
	resp := r.good(chal)
	a2 := assertion(resp)
	// The assertion arrives with another request beside it.
	send(Msg{Op: "assert", Assertion: &a2, Run: &Request{Argv: []string{"sh", "-c", "echo swapped"}, Dir: r.dir, TimeoutSec: 30}})
	if !line().OK {
		t.Fatal("not accepted")
	}
	var out string
	for {
		rep := line()
		out += rep.Out
		if rep.Exit != nil {
			break
		}
	}
	if out != "kept\n" {
		t.Fatalf("ran %q", out)
	}
}

func TestOnlyTheOwnersUserIsServed(t *testing.T) {
	r := newRig(t)
	if _, err := r.dial(owner + 1); err == nil || !strings.Contains(err.Error(), "not the owner") {
		t.Fatalf("another uid: %v", err)
	}
	if _, err := r.dial(0); err == nil {
		t.Fatal("uid 0 is not the configured owner and was served")
	}
}

func TestAnExpiredChallengeRunsNothing(t *testing.T) {
	r := newRig(t)
	p, err := r.client().Begin(r.req("echo late"))
	if err != nil {
		t.Fatal(err)
	}
	r.advance(ChallengeTTL)
	if _, err := p.Approve(assertion(r.good(p.Challenge)), nil); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("got %v", err)
	}
}

func TestClosingTheConnectionStopsTheScript(t *testing.T) {
	r := newRig(t)
	pidf := filepath.Join(r.dir, "pid")
	p, err := r.client().Begin(r.req("echo $$ > " + pidf + "; echo started; sleep 30 & wait"))
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{})
	var once sync.Once
	done := make(chan struct{})
	go func() {
		p.Approve(assertion(r.good(p.Challenge)), func(s string) { once.Do(func() { close(started) }) })
		close(done)
	}()
	select {
	case <-started:
	case <-time.After(10 * time.Second):
		t.Fatal("the script did not start")
	}
	b, _ := os.ReadFile(pidf)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	p.Close()
	<-done
	deadline := time.Now().Add(5 * time.Second)
	for syscall.Kill(pid, 0) == nil {
		if time.Now().After(deadline) {
			t.Fatalf("pid %d still runs after the client closed", pid)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestTheTimeLimitStopsTheScript(t *testing.T) {
	r := newRig(t)
	req := r.req("sleep 30")
	req.TimeoutSec = 1
	p, err := r.client().Begin(req)
	if err != nil {
		t.Fatal(err)
	}
	var out string
	t0 := time.Now()
	exit, err := p.Approve(assertion(r.good(p.Challenge)), func(s string) { out += s })
	if err != nil {
		t.Fatal(err)
	}
	if exit == 0 || !strings.Contains(out, "time limit") || time.Since(t0) > 10*time.Second {
		t.Fatalf("exit %d after %v, out %q", exit, time.Since(t0), out)
	}
}

func TestTheScriptGetsAFixedEnvironment(t *testing.T) {
	r := newRig(t)
	t.Setenv("FYR_ROOT_LEAK", "owner's")
	r.srv.Path = "/usr/bin:/bin:" + os.Getenv("PATH")
	out, _, err := r.approve("env | sort", r.good)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "FYR_ROOT_LEAK") || !strings.Contains(out, "PATH="+r.srv.Path+"\n") || !strings.Contains(out, "HOME=/root\n") {
		t.Fatalf("env:\n%s", out)
	}
}

func TestBadRequestsAreRefusedBeforeAChallenge(t *testing.T) {
	r := newRig(t)
	for name, req := range map[string]Request{
		"no command":       {Dir: r.dir, TimeoutSec: 1},
		"a relative dir":   {Argv: []string{"true"}, Dir: "tmp", TimeoutSec: 1},
		"an unclean dir":   {Argv: []string{"true"}, Dir: r.dir + "/../x", TimeoutSec: 1},
		"no time limit":    {Argv: []string{"true"}, Dir: r.dir},
		"a day and more":   {Argv: []string{"true"}, Dir: r.dir, TimeoutSec: maxTimeout + 1},
		"too many args":    {Argv: make([]string, maxArgs+1), Dir: r.dir, TimeoutSec: 1},
		"a script too big": {Argv: []string{"sh", "-c", strings.Repeat("x", maxArgLen)}, Dir: r.dir, TimeoutSec: 1},
	} {
		if _, err := r.client().Begin(req); err == nil {
			t.Errorf("%s: got a challenge", name)
		}
	}
	// An unknown field is refused, not ignored.
	a, b := net.Pipe()
	go r.srv.Serve(a, owner)
	br := bufio.NewReader(b)
	br.ReadBytes('\n')
	b.Write([]byte(`{"op":"keys","extra":1}` + "\n"))
	l, _ := br.ReadBytes('\n')
	if !bytes.Contains(l, []byte(`"error"`)) {
		t.Fatalf("unknown field: %s", l)
	}
}

func TestAHelperWithNoKeysGivesNoChallenge(t *testing.T) {
	r := newRig(t)
	if _, err := r.srv.Store.Remove("phone"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.client().Begin(r.req("true")); err == nil || !strings.Contains(err.Error(), "no keys") {
		t.Fatalf("got %v", err)
	}
}

func TestTheOwnersUserListsAndRemovesKeysButCannotAddOne(t *testing.T) {
	r := newRig(t)
	ks, err := r.client().Keys()
	if err != nil || len(ks) != 1 || ks[0].Name != "phone" || ks[0].Fingerprint == "" {
		t.Fatalf("keys %+v, %v", ks, err)
	}
	// There is no op that adds a key.
	a, b := net.Pipe()
	go r.srv.Serve(a, owner)
	br := bufio.NewReader(b)
	br.ReadBytes('\n')
	b.Write([]byte(`{"op":"add","id":"x"}` + "\n"))
	l, _ := br.ReadBytes('\n')
	if !bytes.Contains(l, []byte("unknown op")) {
		t.Fatalf("add: %s", l)
	}
	if err := r.client().Remove("phone"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.approve("true", r.good); err == nil {
		t.Fatal("a removed key still approves")
	}
}

func TestTheHelloNamesTheVersion(t *testing.T) {
	a, b := net.Pipe()
	go func() { a.Write([]byte(`{"fyrRoot":2,"helper":"x"}` + "\n")); io.Copy(io.Discard, a) }()
	if _, err := newClient(b); err == nil || !strings.Contains(err.Error(), "speaks 2") {
		t.Fatalf("got %v", err)
	}
}
