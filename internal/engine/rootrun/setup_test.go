package rootrun

import (
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/webauthn/softkey"
)

const (
	rootOrigin = "https://phone.example.ts.net"
	rootRP     = "phone.example.ts.net"
)

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func startHelper(t *testing.T) (string, *softkey.Key) {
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

func offeredKey(name string) roothelper.Key {
	k := softkey.New()
	return roothelper.Key{ID: b64url(k.ID), Name: name, PublicKey: b64url(k.COSE()), RPID: rootRP, Origins: []string{rootOrigin}}
}

// script writes an executable shell script.
func script(t *testing.T, name, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// setupRoot is a Root whose pkexec and fyr-root are scripts: pkexec
// writes its arguments and stdin to files and exits with code.
func setupRoot(t *testing.T, version, pkexec string) (*Root, string) {
	t.Helper()
	dir := t.TempDir()
	return &Root{
		RootSocket: filepath.Join(dir, "none"),
		RootOffers: filepath.Join(dir, roothelper.OffersFile),
		RootBin:    script(t, "fyr-root", "echo '"+version+"'\n"),
		RootPkexec: script(t, "pkexec", "echo \"$@\" > "+dir+"/args; cat > "+dir+"/stdin\n"+pkexec),
		RootPrompt: func() string { return "" },
		RootWrap:   func() []string { return nil },
	}, dir
}

// V0.root-any-host: a key a front offered is added with the password on this
// host's screen; the prompt's command line names the fingerprint, and the
// offer is gone once it is added.
func TestAnOfferedKeyIsAddedWithThePasswordOnThisHostsScreen(t *testing.T) {
	t.Parallel()
	r, dir := setupRoot(t, "fyr-root 1, protocol 1, "+roothelper.ChecksFingerprint, "")
	k := offeredKey("phone")
	if err := r.RootAskAdd(k.ID); err != ErrOffer {
		t.Fatalf("a key that was not offered: %v", err)
	}
	if err := r.RootOffer(k); err != nil {
		t.Fatal(err)
	}
	if err := r.RootOffer(k); err != nil { // again: still one
		t.Fatal(err)
	}
	if err := r.RootAskAdd(k.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the key is added", func() bool { a := r.RootInfo().Ask; return a != nil && a.State == Added })
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if want := "key add " + roothelper.AddArg(roothelper.Fingerprint(k.PublicKey)); !strings.HasSuffix(strings.TrimSpace(string(args)), want) {
		t.Fatalf("pkexec ran %q, want …%q", args, want)
	}
	if in, _ := os.ReadFile(filepath.Join(dir, "stdin")); !strings.Contains(string(in), k.ID) {
		t.Fatalf("stdin %q", in)
	}
	if err := r.RootAskAdd(k.ID); err != ErrOffer {
		t.Fatalf("the offer stayed: %v", err)
	}
}

// A helper from before the fingerprint argument still gets the key; a closed
// prompt says so and leaves the offer.
func TestAClosedPasswordPromptKeepsTheOffer(t *testing.T) {
	t.Parallel()
	r, dir := setupRoot(t, "fyr-root 1, protocol 1", "exit 126\n")
	k := offeredKey("phone")
	if err := r.RootOffer(k); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := r.RootAskAdd(k.ID); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the prompt ends", func() bool { return r.RootInfo().Ask.State != Asking })
		if a := r.RootInfo().Ask; a.State != NotAdded || !strings.Contains(a.Error, "closed") {
			t.Fatalf("ask %+v", a)
		}
	}
	if args, _ := os.ReadFile(filepath.Join(dir, "args")); !strings.HasSuffix(strings.TrimSpace(string(args)), "key add") {
		t.Fatalf("an older helper was given an argument: %q", args)
	}
	if _, err := r.RootForget([]string{k.ID}); err != nil {
		t.Fatal(err)
	}
	if err := r.RootAskAdd(k.ID); err != ErrOffer {
		t.Fatalf("a removed key still waits: %v", err)
	}
}

// Only one prompt stands at a time, and none where no agent can show it.
func TestOnePasswordPromptAtATime(t *testing.T) {
	t.Parallel()
	hold := filepath.Join(t.TempDir(), "go")
	r, _ := setupRoot(t, roothelper.ChecksFingerprint, "while [ ! -e "+hold+" ]; do sleep 0.02; done\n")
	a, b := offeredKey("phone"), offeredKey("tablet")
	for _, k := range []roothelper.Key{a, b} {
		if err := r.RootOffer(k); err != nil {
			t.Fatal(err)
		}
	}
	if err := r.RootAskAdd(a.ID); err != nil {
		t.Fatal(err)
	}
	if err := r.RootAskAdd(a.ID); err != nil {
		t.Fatalf("the same key again: %v", err)
	}
	if err := r.RootAskAdd(b.ID); err == nil {
		t.Fatal("a second prompt opened")
	}
	os.WriteFile(hold, nil, 0o600)
	eventually(t, "the prompt ends", func() bool { return r.RootInfo().Ask.State == Added })
	r.RootPrompt = func() string { return "no polkit authentication agent runs in your session" }
	if err := r.RootAskAdd(b.ID); err == nil || !strings.Contains(err.Error(), "no polkit") {
		t.Fatalf("without an agent: %v", err)
	}
}

func TestRootInfoListsTheHelpersKeys(t *testing.T) {
	t.Parallel()
	sock, k := startHelper(t)
	r := &Root{RootSocket: sock, RootPrompt: func() string { return "no agent" }}
	i := r.RootInfo()
	if !i.Helper || len(i.Keys) != 1 || i.Keys[0].ID != b64url(k.ID) || i.Prompt != "no agent" {
		t.Fatalf("info %+v", i)
	}
	if why := r.RootPromptWhy(); why != "" { // the agent hears that root can run: a passkey approves it
		t.Fatalf("why %q", why)
	}
	if _, err := r.RootForget([]string{b64url(k.ID)}); err != nil {
		t.Fatal(err)
	}
	if i := r.RootInfo(); len(i.Keys) != 0 {
		t.Fatalf("a removed key is still shown: %+v", i)
	}
	if why := r.RootPromptWhy(); why != "no agent" {
		t.Fatalf("why %q", why)
	}
}

// V0.root-run (0051 3): the front's sign-out takes a client's keys out of a
// host's helper; a key it does not hold, or no helper at all, is no error.
func TestRootForgetTakesKeysOutOfTheHelper(t *testing.T) {
	t.Parallel()
	sock, k := startHelper(t)
	r := &Root{RootSocket: sock}
	if n, err := r.RootForget([]string{"unknown", b64url(k.ID)}); err != nil || n != 1 {
		t.Fatalf("removed %d, %v", n, err)
	}
	c, err := roothelper.Dial(sock)
	if err != nil {
		t.Fatal(err)
	}
	if keys, err := c.Keys(); err != nil || len(keys) != 0 {
		t.Fatalf("keys left %+v, %v", keys, err)
	}
	none := &Root{RootSocket: filepath.Join(t.TempDir(), "none")}
	if n, err := none.RootForget([]string{"x"}); err != nil || n != 0 {
		t.Fatalf("no helper: %d, %v", n, err)
	}
}
