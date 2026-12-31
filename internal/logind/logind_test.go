package logind

import (
	"bufio"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/godbus/dbus/v5"
	"github.com/godbus/dbus/v5/prop"
)

// bus starts a private dbus-daemon for the test and returns its address.
func bus(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("dbus-daemon")
	if err != nil {
		t.Skip("no dbus-daemon on PATH")
	}
	dir := t.TempDir()
	conf := filepath.Join(dir, "bus.conf")
	sock := filepath.Join(dir, "bus")
	os.WriteFile(conf, []byte(`<!DOCTYPE busconfig PUBLIC "-//freedesktop//DTD D-Bus Bus Configuration 1.0//EN" "http://www.freedesktop.org/standards/dbus/1.0/busconfig.dtd">
<busconfig><type>session</type><listen>unix:path=`+sock+`</listen><auth>EXTERNAL</auth>
<policy context="default"><allow send_destination="*" eavesdrop="true"/><allow eavesdrop="true"/><allow own="*"/></policy></busconfig>`), 0o600)
	cmd := exec.Command(bin, "--config-file="+conf, "--nofork", "--print-address=1")
	out, _ := cmd.StdoutPipe()
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cmd.Process.Kill(); cmd.Wait() })
	line, err := bufio.NewReader(out).ReadString('\n')
	if err != nil {
		t.Fatalf("dbus-daemon address: %v", err)
	}
	return strings.TrimSpace(line)
}

// fake is logind on the test's bus: Inhibit hands out the write end of a
// pipe whose read end the test keeps, so it sees when every copy is closed.
type fake struct {
	conn    *dbus.Conn
	mu      sync.Mutex
	pipes   []*os.File // read ends, one per Inhibit
	mine    []*os.File // the fake's own write ends, closed once sent
	display bool
	session *prop.Properties
}

const (
	userPath    = dbus.ObjectPath("/org/freedesktop/login1/user/_1000")
	sessionPath = dbus.ObjectPath("/org/freedesktop/login1/session/_31")
)

func (f *fake) Inhibit(what, who, why, mode string) (dbus.UnixFD, *dbus.Error) {
	if what != "sleep" || mode != "delay" {
		return 0, dbus.MakeFailedError(errors.New("want a delay inhibitor for sleep"))
	}
	r, w, err := os.Pipe()
	if err != nil {
		return 0, dbus.MakeFailedError(err)
	}
	f.mu.Lock()
	f.pipes = append(f.pipes, r)
	f.mine = append(f.mine, w)
	f.mu.Unlock()
	return dbus.UnixFD(w.Fd()), nil
}

func (f *fake) GetUser(uid uint32) (dbus.ObjectPath, *dbus.Error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, w := range f.mine { // the reply with the fd went out before this call
		w.Close()
	}
	f.mine = nil
	return userPath, nil
}

func newFake(t *testing.T, addr string, display bool) *fake {
	t.Helper()
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	f := &fake{conn: conn, display: display}
	if err := conn.Export(f, Path, Manager); err != nil {
		t.Fatal(err)
	}
	disp := struct {
		ID   string
		Path dbus.ObjectPath
	}{"", "/"}
	if display {
		disp.ID, disp.Path = "31", sessionPath
	}
	if _, err := prop.Export(conn, userPath, prop.Map{userIface: {"Display": {Value: disp, Emit: prop.EmitTrue}}}); err != nil {
		t.Fatal(err)
	}
	f.session, err = prop.Export(conn, sessionPath, prop.Map{Session: {"LockedHint": {Value: false, Writable: true, Emit: prop.EmitTrue}}})
	if err != nil {
		t.Fatal(err)
	}
	if r, err := conn.RequestName(Dest, dbus.NameFlagDoNotQueue); err != nil || r != dbus.RequestNameReplyPrimaryOwner {
		t.Fatalf("own %s: %v %v", Dest, r, err)
	}
	return f
}

func (f *fake) pipe(i int) *os.File {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i >= len(f.pipes) {
		return nil
	}
	return f.pipes[i]
}

// released says the inhibitor i was let go by everyone within d.
func released(t *testing.T, r *os.File, d time.Duration) bool {
	t.Helper()
	r.SetReadDeadline(time.Now().Add(d))
	_, err := r.Read(make([]byte, 1))
	return errors.Is(err, io.EOF)
}

type lockSeen struct{ locked, known bool }

func TestSleepWakeAndLock(t *testing.T) {
	addr := bus(t)
	f := newFake(t, addr, true)
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()

	sleeping := make(chan chan struct{}, 1)
	resumed := make(chan struct{}, 1)
	locks := make(chan lockSeen, 8)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- Watch(ctx, conn, Handler{
			Sleep: func() {
				goOn := make(chan struct{})
				sleeping <- goOn
				<-goOn // the freeze takes its time; logind must wait for it
			},
			Resume: func() { resumed <- struct{}{} },
			Lock:   func(l, k bool) { locks <- lockSeen{l, k} },
			Logf:   t.Logf,
		})
	}()
	if got := <-locks; got != (lockSeen{false, true}) {
		t.Fatalf("first lock %+v, want unlocked and known", got)
	}
	first := f.pipe(0)
	if first == nil {
		t.Fatal("no inhibitor taken")
	}

	f.conn.Emit(Path, Manager+".PrepareForSleep", true)
	var goOn chan struct{}
	select {
	case goOn = <-sleeping:
	case <-time.After(5 * time.Second):
		t.Fatal("Sleep not called")
	}
	if released(t, first, 200*time.Millisecond) {
		t.Fatal("the inhibitor was let go before the freeze finished")
	}
	close(goOn)
	if !released(t, first, 5*time.Second) {
		t.Fatal("the inhibitor was not let go after the freeze")
	}

	f.conn.Emit(Path, Manager+".PrepareForSleep", false)
	select {
	case <-resumed:
	case <-time.After(5 * time.Second):
		t.Fatal("Resume not called")
	}
	deadline := time.Now().Add(5 * time.Second)
	for f.pipe(1) == nil && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if f.pipe(1) == nil {
		t.Fatal("no inhibitor taken again after the wake")
	}
	<-locks // the session read again at the wake

	f.session.SetMust(Session, "LockedHint", true)
	select {
	case got := <-locks:
		if got != (lockSeen{true, true}) {
			t.Fatalf("lock %+v, want locked", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("LockedHint change not heard")
	}

	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Watch ended with %v", err)
	}
	if !released(t, f.pipe(1), 5*time.Second) {
		t.Fatal("the inhibitor outlived the watch")
	}
}

func TestNoDisplaySessionIsUnknown(t *testing.T) {
	addr := bus(t)
	newFake(t, addr, false)
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	locks := make(chan lockSeen, 2)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Watch(ctx, conn, Handler{Lock: func(l, k bool) { locks <- lockSeen{l, k} }})
	select {
	case got := <-locks:
		if got.known {
			t.Fatalf("lock %+v, want unknown", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no lock state told")
	}
}

func TestNoLogindIsAnError(t *testing.T) {
	addr := bus(t)
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := Watch(ctx, conn, Handler{Sleep: func() {}}); err == nil || errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Watch without logind: %v, want an error at once", err)
	}
}

// The Linux app hears the lock and holds no sleep up.
func TestTheLockAloneTakesNoInhibitor(t *testing.T) {
	addr := bus(t)
	f := newFake(t, addr, true)
	conn, err := dbus.Connect(addr)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	locks := make(chan lockSeen, 8)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go Watch(ctx, conn, Handler{Lock: func(l, k bool) { locks <- lockSeen{l, k} }})
	next := func() lockSeen {
		select {
		case l := <-locks:
			return l
		case <-time.After(5 * time.Second):
			t.Fatal("no lock")
			return lockSeen{}
		}
	}
	if l := next(); l != (lockSeen{false, true}) {
		t.Fatalf("%+v", l)
	}
	f.session.SetMust(Session, "LockedHint", true)
	if l := next(); l != (lockSeen{true, true}) {
		t.Fatalf("%+v", l)
	}
	if f.pipe(0) != nil {
		t.Fatal("an inhibitor was taken")
	}
}
