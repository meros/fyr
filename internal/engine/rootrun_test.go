package engine

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/webauthn/softkey"
)

const (
	rootOrigin = "https://phone.example.ts.net"
	rootRP     = "phone.example.ts.net"
)

// rootHelper serves fyr-root's protocol on a real socket as this user, with
// one key added.
func rootHelper(t *testing.T) (string, *softkey.Key) {
	t.Helper()
	if runtime.GOOS != "linux" {
		t.Skip("fyr-root is Linux only")
	}
	dir, err := os.MkdirTemp("", "fyrroot")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { l.Close() })
	st := roothelper.Store{Dir: filepath.Join(dir, "state")}
	k := softkey.New()
	if err := st.Add(roothelper.Key{ID: b64url(k.ID), Name: "phone", PublicKey: b64url(k.COSE()), RPID: rootRP, Origins: []string{rootOrigin}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	srv := &roothelper.Server{Store: st, Owner: os.Getuid(), Path: os.Getenv("PATH")}
	go func() {
		for {
			c, err := l.Accept()
			if err != nil {
				return
			}
			uid, _ := roothelper.PeerUID(c.(*net.UnixConn))
			go srv.Serve(c, uid)
		}
	}()
	return sock, k
}

func assertionArgs(r softkey.Response) map[string]any {
	return map[string]any{"id": r.ID, "clientDataJSON": r.ClientDataJSON, "authenticatorData": r.AuthenticatorData, "signature": r.Signature}
}

// V0.root-run (decision 0051 2): a Run as root card approved with a passkey
// runs through the root helper, once, and never through pkexec. The token is
// good for one press; a passkey approves only a root card; an answer the
// helper refuses runs nothing.
func TestARootCardApprovedWithAPasskeyRunsThroughTheHelperOnly(t *testing.T) {
	t.Parallel()
	sock, key := rootHelper(t)
	h := newHarness(t, time.Minute)
	h.e.RootSocket = sock
	var pkexec atomic.Int32
	h.e.LiveScripts = func(ctx context.Context, dir string, a []string, out func(string)) (string, int, error) {
		pkexec.Add(1)
		return "", 0, nil
	}
	id := h.create("x")
	h.wait(id, "done", state(core.Done))
	if out, isErr := callAs(t, h.e, id, "run_request", map[string]any{"command": "echo approved; echo $HOME", "why": "Check root", "root": true}); isErr {
		t.Fatalf("request: %s", out)
	}
	th, _ := h.e.Thread(id)
	o := findOffer(th.Offers, "run-1")

	if _, err := h.e.RootBegin(id, "thread", "run-1", "stale"); err == nil {
		t.Fatal("a stale digest got a challenge")
	}
	ch, err := h.e.RootBegin(id, "thread", "run-1", o.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if len(ch.Keys) != 1 || ch.Keys[0].RPID != rootRP {
		t.Fatalf("keys %+v", ch.Keys)
	}
	raw, _ := b64dec(ch.Challenge)
	ans := assertionArgs(key.Get(raw, rootOrigin, rootRP))
	if r := h.cmdID("p1", "action.run", id, core.Args{"on": "thread", "action": "run-1", "digest": o.Digest, "rootToken": ch.Token, "assertion": ans}); !r.OK {
		t.Fatalf("press: %+v", r)
	}
	eventually(t, "the run ends", func() bool {
		th, _ := h.e.Thread(id)
		r := lastRun(th.Runs, "run-1")
		return r != nil && !r.Running
	})
	th, _ = h.e.Thread(id)
	r := lastRun(th.Runs, "run-1")
	if !r.OK || !strings.Contains(r.Output, "approved\n/root") {
		t.Fatalf("run %+v", r)
	}
	if pkexec.Load() != 0 {
		t.Fatal("an approved press ran the pkexec way")
	}
	// The token is used up: the same answer again runs nothing.
	time.Sleep(core.PressTwice)
	if r := h.cmdID("p2", "action.run", id, core.Args{"on": "thread", "action": "run-1", "digest": o.Digest, "rootToken": ch.Token, "assertion": ans, "again": true}); !r.OK {
		t.Fatalf("press: %+v", r)
	}
	eventually(t, "the second press fails", func() bool {
		th, _ := h.e.Thread(id)
		r := lastRun(th.Runs, "run-1")
		return r != nil && !r.Running && !r.OK && strings.Contains(r.Output, "approval ended")
	})
	// An answer the helper refuses (another key) runs nothing.
	ch2, err := h.e.RootBegin(id, "thread", "run-1", o.Digest)
	if err != nil {
		t.Fatal(err)
	}
	raw2, _ := b64dec(ch2.Challenge)
	time.Sleep(core.PressTwice)
	if r := h.cmdID("p3", "action.run", id, core.Args{"on": "thread", "action": "run-1", "digest": o.Digest, "rootToken": ch2.Token, "assertion": assertionArgs(softkey.New().Get(raw2, rootOrigin, rootRP)), "again": true}); !r.OK {
		t.Fatalf("press: %+v", r)
	}
	eventually(t, "the refused press fails", func() bool {
		th, _ := h.e.Thread(id)
		r := lastRun(th.Runs, "run-1")
		return r != nil && !r.Running && !r.OK && strings.Contains(r.Output, "not one of this helper's keys")
	})
	if pkexec.Load() != 0 {
		t.Fatal("a refused approval fell back to pkexec")
	}
	// A card that is not root gets no challenge, and a passkey's answer on it
	// is refused before anything runs.
	if out, isErr := callAs(t, h.e, id, "run_request", map[string]any{"command": "echo plain", "why": "Not root"}); isErr {
		t.Fatalf("request: %s", out)
	}
	th, _ = h.e.Thread(id)
	var plain *core.ActionSpec
	for i := range th.Offers {
		if th.Offers[i].Request && !th.Offers[i].Root {
			plain = &th.Offers[i]
		}
	}
	if plain == nil {
		t.Fatalf("offers %+v", th.Offers)
	}
	if _, err := h.e.RootBegin(id, "thread", plain.ID, plain.Digest); err == nil {
		t.Fatal("a card that is not root got a challenge")
	}
	if r := h.cmdID("p4", "action.run", id, core.Args{"on": "thread", "action": plain.ID, "digest": plain.Digest, "rootToken": ch.Token, "assertion": ans}); r.OK {
		t.Fatalf("a plain card took a root approval: %+v", r)
	}
	if pkexec.Load() != 0 {
		t.Fatal("the plain card ran")
	}
}

func TestRootBeginWithoutAHelperKeepsPkexec(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	h.e.RootSocket = filepath.Join(t.TempDir(), "none")
	id := h.create("x")
	h.wait(id, "done", state(core.Done))
	callAs(t, h.e, id, "run_request", map[string]any{"command": "true", "why": "x", "root": true})
	th, _ := h.e.Thread(id)
	o := findOffer(th.Offers, "run-1")
	if _, err := h.e.RootBegin(id, "thread", "run-1", o.Digest); err != ErrNoRootHelper {
		t.Fatalf("got %v", err)
	}
}

func lastRun(rs []core.ActionRun, action string) *core.ActionRun {
	for i := len(rs) - 1; i >= 0; i-- {
		if rs[i].Action == action {
			return &rs[i]
		}
	}
	return nil
}

func b64dec(s string) ([]byte, error) { return base64RawURL.DecodeString(s) }

// V0.root-run (0051 3): the front's sign-out takes a client's keys out of a
// host's helper; a key it does not hold, or no helper at all, is no error.
func TestRootForgetTakesKeysOutOfTheHelper(t *testing.T) {
	t.Parallel()
	sock, k := rootHelper(t)
	e := &Engine{RootSocket: sock}
	if n, err := e.RootForget([]string{"unknown", b64url(k.ID)}); err != nil || n != 1 {
		t.Fatalf("removed %d, %v", n, err)
	}
	c, err := roothelper.Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	if keys, err := c.Keys(); err != nil || len(keys) != 0 {
		t.Fatalf("keys left %+v, %v", keys, err)
	}
	none := &Engine{RootSocket: filepath.Join(t.TempDir(), "none")}
	if n, err := none.RootForget([]string{"x"}); err != nil || n != 0 {
		t.Fatalf("no helper: %d, %v", n, err)
	}
}
