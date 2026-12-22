package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/roothelper"
	"github.com/meros/fyr/internal/webauthn/softkey"
)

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

// setupEngine is an engine whose pkexec and fyr-root are scripts: pkexec
// writes its arguments and stdin to files and exits with code.
func setupEngine(t *testing.T, version, pkexec string) (*Engine, string) {
	t.Helper()
	dir := t.TempDir()
	return &Engine{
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
	e, dir := setupEngine(t, "fyr-root 1, protocol 1, "+roothelper.ChecksFingerprint, "")
	k := offeredKey("phone")
	if err := e.RootAskAdd(k.ID); err != ErrRootOffer {
		t.Fatalf("a key that was not offered: %v", err)
	}
	if err := e.RootOffer(k); err != nil {
		t.Fatal(err)
	}
	if err := e.RootOffer(k); err != nil { // again: still one
		t.Fatal(err)
	}
	if err := e.RootAskAdd(k.ID); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the key is added", func() bool { a := e.RootInfo().Ask; return a != nil && a.State == RootAdded })
	args, _ := os.ReadFile(filepath.Join(dir, "args"))
	if want := "key add " + roothelper.AddArg(roothelper.Fingerprint(k.PublicKey)); !strings.HasSuffix(strings.TrimSpace(string(args)), want) {
		t.Fatalf("pkexec ran %q, want …%q", args, want)
	}
	if in, _ := os.ReadFile(filepath.Join(dir, "stdin")); !strings.Contains(string(in), k.ID) {
		t.Fatalf("stdin %q", in)
	}
	if err := e.RootAskAdd(k.ID); err != ErrRootOffer {
		t.Fatalf("the offer stayed: %v", err)
	}
}

// A helper from before the fingerprint argument still gets the key; a closed
// prompt says so and leaves the offer.
func TestAClosedPasswordPromptKeepsTheOffer(t *testing.T) {
	t.Parallel()
	e, dir := setupEngine(t, "fyr-root 1, protocol 1", "exit 126\n")
	k := offeredKey("phone")
	if err := e.RootOffer(k); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := e.RootAskAdd(k.ID); err != nil {
			t.Fatal(err)
		}
		eventually(t, "the prompt ends", func() bool { return e.RootInfo().Ask.State != RootAsking })
		if a := e.RootInfo().Ask; a.State != RootNotAdded || !strings.Contains(a.Error, "closed") {
			t.Fatalf("ask %+v", a)
		}
	}
	if args, _ := os.ReadFile(filepath.Join(dir, "args")); !strings.HasSuffix(strings.TrimSpace(string(args)), "key add") {
		t.Fatalf("an older helper was given an argument: %q", args)
	}
	if _, err := e.RootForget([]string{k.ID}); err != nil {
		t.Fatal(err)
	}
	if err := e.RootAskAdd(k.ID); err != ErrRootOffer {
		t.Fatalf("a removed key still waits: %v", err)
	}
}

// Only one prompt stands at a time, and none where no agent can show it.
func TestOnePasswordPromptAtATime(t *testing.T) {
	t.Parallel()
	hold := filepath.Join(t.TempDir(), "go")
	e, _ := setupEngine(t, roothelper.ChecksFingerprint, "while [ ! -e "+hold+" ]; do sleep 0.02; done\n")
	a, b := offeredKey("phone"), offeredKey("tablet")
	for _, k := range []roothelper.Key{a, b} {
		if err := e.RootOffer(k); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.RootAskAdd(a.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.RootAskAdd(a.ID); err != nil {
		t.Fatalf("the same key again: %v", err)
	}
	if err := e.RootAskAdd(b.ID); err == nil {
		t.Fatal("a second prompt opened")
	}
	os.WriteFile(hold, nil, 0o600)
	eventually(t, "the prompt ends", func() bool { return e.RootInfo().Ask.State == RootAdded })
	e.RootPrompt = func() string { return "no polkit authentication agent runs in your session" }
	if err := e.RootAskAdd(b.ID); err == nil || !strings.Contains(err.Error(), "no polkit") {
		t.Fatalf("without an agent: %v", err)
	}
}

func TestRootInfoListsTheHelpersKeys(t *testing.T) {
	t.Parallel()
	sock, k := rootHelper(t)
	e := &Engine{RootSocket: sock, RootPrompt: func() string { return "no agent" }}
	i := e.RootInfo()
	if !i.Helper || len(i.Keys) != 1 || i.Keys[0].ID != b64url(k.ID) || i.Prompt != "no agent" {
		t.Fatalf("info %+v", i)
	}
	if why := e.RootPromptWhy(); why != "" { // the agent hears that root can run: a passkey approves it
		t.Fatalf("why %q", why)
	}
	if _, err := e.RootForget([]string{b64url(k.ID)}); err != nil {
		t.Fatal(err)
	}
	if i := e.RootInfo(); len(i.Keys) != 0 {
		t.Fatalf("a removed key is still shown: %+v", i)
	}
	if why := e.RootPromptWhy(); why != "no agent" {
		t.Fatalf("why %q", why)
	}
}
