package main

// SPEC V0.180 (#261): a refusal through the owner socket prints its error field, not
// the HTTP status line.

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/session"
)

func TestOwnerCallPrintsTheErrorField(t *testing.T) {
	data, err := os.MkdirTemp("", "fyrcli")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(data)
	ln, err := net.Listen("unix", session.SocketPath(data, session.OwnerSocket))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		w.Write([]byte(`{"error":"the install that made the invite refused (403): that invite is not open"}`))
	})}
	go srv.Serve(ln)
	defer srv.Close()
	_, err = ownerCall(data, "POST", "/pair/join", map[string]string{"code": "x"})
	if err == nil {
		t.Fatal("no error")
	}
	if got := err.Error(); got != "the install that made the invite refused (403): that invite is not open" {
		t.Errorf("printed %q", got)
	}
}

func TestOwnerCallWithoutAnErrorFieldNamesTheStatus(t *testing.T) {
	data, _ := os.MkdirTemp("", "fyrcli")
	defer os.RemoveAll(data)
	ln, err := net.Listen("unix", session.SocketPath(data, session.OwnerSocket))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	})}
	go srv.Serve(ln)
	defer srv.Close()
	_, err = ownerCall(data, "GET", "/x", nil)
	if err == nil || !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("printed %v", err)
	}
}

// V0.owner-without-tailnet (#197): `fyr auth owner [LOGIN]` reads and sets the
// Tailscale owner login over the owner socket.
func TestAuthOwnerCommand(t *testing.T) {
	data, err := os.MkdirTemp("", "fyrcli")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(data)
	ln, err := net.Listen("unix", session.SocketPath(data, session.OwnerSocket))
	if err != nil {
		t.Fatal(err)
	}
	var saved string
	mux := http.NewServeMux()
	mux.HandleFunc("GET /auth/owner", func(w http.ResponseWriter, r *http.Request) {
		src := ""
		if saved != "" {
			src = "roster"
		}
		json.NewEncoder(w).Encode(map[string]any{"ownerLogin": saved, "source": src, "rosterOwner": saved})
	})
	mux.HandleFunc("POST /auth/owner", func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Login string }
		json.NewDecoder(r.Body).Decode(&b)
		saved = b.Login
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "ownerLogin": saved, "source": "roster", "rosterOwner": saved})
	})
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	defer srv.Close()

	if err := authCommand("auth", []string{"-data", data, "owner"}); err != nil {
		t.Fatalf("get empty: %v", err)
	}
	if err := authCommand("auth", []string{"-data", data, "owner", "owner@example.com"}); err != nil {
		t.Fatalf("set: %v", err)
	}
	if saved != "owner@example.com" {
		t.Fatalf("saved=%q", saved)
	}
	if err := authCommand("auth", []string{"-data", data, "owner"}); err != nil {
		t.Fatalf("get set: %v", err)
	}
	if err := authCommand("auth", []string{"-data", data, "owner", "a", "b"}); err == nil {
		t.Fatal("extra arg accepted")
	}
}

func TestCLIHelpAndUnknownSubcommand(t *testing.T) {
	for _, flag := range []string{"--help", "-h", "help"} {
		var out, errBuf bytes.Buffer
		handled, code := runSubcommand([]string{flag}, &out, &errBuf)
		if !handled || code != 0 || errBuf.Len() != 0 {
			t.Fatalf("%s: handled=%v code=%d err=%q", flag, handled, code, errBuf.String())
		}
		for _, sub := range []string{"open", "auth", "device", "host", "pair", "rotate-key", "install", "version"} {
			if !strings.Contains(out.String(), sub) {
				t.Errorf("%s output missing %q", flag, sub)
			}
		}
	}

	var out, errBuf bytes.Buffer
	handled, code := runSubcommand([]string{"nonexistent"}, &out, &errBuf)
	if !handled || code != 2 {
		t.Fatalf("unknown subcommand: handled=%v code=%d", handled, code)
	}
	if !strings.Contains(errBuf.String(), `unknown command "nonexistent"`) || strings.Contains(errBuf.String(), "202") {
		t.Fatalf("unexpected error output: %q", errBuf.String())
	}

	out.Reset()
	errBuf.Reset()
	handled, code = runSubcommand([]string{"open", "-not-a-flag"}, &out, &errBuf)
	if !handled || code != 2 || !strings.Contains(errBuf.String(), "flag provided but not defined") {
		t.Fatalf("invalid flag: handled=%v code=%d err=%q", handled, code, errBuf.String())
	}
	if strings.Count(errBuf.String(), "flag provided but not defined") != 1 {
		t.Fatalf("duplicate flag error: %q", errBuf.String())
	}
}

func TestOwnerCallStripsSyntheticURL(t *testing.T) {
	_, err := ownerCall(filepath.Join(t.TempDir(), "missing"), "GET", "/auth/status", nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if strings.Contains(err.Error(), "http://owner") {
		t.Fatalf("synthetic URL leaked: %v", err)
	}
	if !strings.Contains(err.Error(), "does not answer") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestStatusDevicesAndPlatformHints(t *testing.T) {
	var buf bytes.Buffer
	writeStatus(&buf, map[string]any{
		"ownerLogin":  "owner@example.com",
		"ownerSource": "roster",
	})
	got := buf.String()
	if !strings.Contains(got, "sign-in  always required") || strings.Contains(got, "observe") {
		t.Fatalf("status wording wrong: %q", got)
	}

	buf.Reset()
	printDevices(&buf, map[string]any{"devices": []any{}})
	if strings.TrimSpace(buf.String()) != "No signed-in devices." {
		t.Fatalf("empty devices: %q", buf.String())
	}

	buf.Reset()
	printDevices(&buf, map[string]any{"devices": []any{
		map[string]any{"id": "d_1", "how": "local", "name": "Chrome on Linux", "lastSeen": "2026-05-01T10:15:30.123456Z"},
	}})
	if strings.Contains(buf.String(), "T10:15:30.123456Z") || !strings.Contains(buf.String(), "last used 2026-05-01") {
		t.Fatalf("device timestamp not formatted cleanly: %q", buf.String())
	}

	if s := formatConfigChanged("config changed; restart fyrd to apply", "linux"); !strings.Contains(s, "systemctl reload fyr") {
		t.Fatalf("linux hint missing: %q", s)
	}
	if s := formatConfigChanged("config changed; restart fyrd to apply", "darwin"); strings.Contains(s, "systemctl") {
		t.Fatalf("darwin leaked systemctl hint: %q", s)
	}
}

func TestPairInviteSubstitutesCode(t *testing.T) {
	data, err := os.MkdirTemp("", "fyrpair")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(data)
	ln, err := net.Listen("unix", session.SocketPath(data, session.OwnerSocket))
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{"code": "ABCD-EFGH"})
	})}
	go srv.Serve(ln)
	defer srv.Close()

	old := os.Stdout
	rd, wr, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout = wr
	callErr := pairCommand(data, "", nil)
	wr.Close()
	os.Stdout = old
	if callErr != nil {
		t.Fatalf("pairCommand: %v", callErr)
	}
	var out bytes.Buffer
	out.ReadFrom(rd)
	if !strings.Contains(out.String(), "fyr pair ABCD-EFGH") || strings.Contains(out.String(), "fyr pair CODE") {
		t.Fatalf("pair output did not substitute code: %q", out.String())
	}
}

// V0.observe-gone: fyr auth observe says what to do instead, without asking fyrd,
// and fails; fyr auth enforce has nothing to do.
func TestAuthObserveSaysItIsGone(t *testing.T) {
	err := authCommand("auth", []string{"observe", "-data", t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "fyr open") || !strings.Contains(err.Error(), "removed") {
		t.Fatalf("observe: %v", err)
	}
	if err := authCommand("auth", []string{"enforce", "-data", t.TempDir()}); err != nil {
		t.Fatalf("enforce: %v", err)
	}
}
