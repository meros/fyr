//go:build linux && cgo

// fyr-desktop is Fyr's Linux app (decision 0038, #461): Fyr in its own
// window, signed in through the owner socket, a tray item (Open, New
// thread, Open in Browser, Pause or Resume, Show Log, Quit) and the desktop's own
// notifications for what would be a push.
//
//	fyr-desktop [-background | -quick] [-data DIR] [-unit fyr.service] [-icon PNG]
//
// Its logic is internal/desktop; the GTK side is shell.go.
package main

/*
#include <glib.h>
*/
import "C"

import (
	"context"
	"flag"
	"log"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/meros/fyr/internal/desktop"
	"github.com/meros/fyr/internal/session"
)

type app struct {
	owner     desktop.Owner
	svc       desktop.Service
	nixos     bool
	logFile   string
	prefsPath string

	mu     sync.Mutex
	saveMu sync.Mutex
	prefs  desktop.Prefs
	origin atomic.Value // string: the origin the window signed in to

	signin    desktop.Signin
	notes     desktop.Notifications
	offline   atomic.Bool // the window's last load failed: load again when fyrd answers
	feedOK    atomic.Bool // fyrd's feed answers now
	running   atomic.Bool // fyrd's unit runs, as the tray last read it
	installed atomic.Bool // fyrd's systemd unit is installed
	refresh   chan struct{}
	tokenMu   sync.Mutex
	tokens    map[int][3]string // a notification sent (key, ref, state), by token, until the server gives its id
	device    *desktop.Device
	nextTok   int
	started   sync.Once
	stopFeed  context.CancelFunc
	win       *desktop.Chrome
	quick     *desktop.Quick
	key       *desktop.QuickKey
	waiting   desktop.Waiting // what needs the owner, as fyrd last said (mu)
	dark      atomic.Bool     // the desktop prefers dark, as last read
}

// chromium is the Chromium the package bundles (flake.nix sets it with -X);
// without it the app looks for one on PATH.
var chromium string

var the *app

func main() {
	log.SetFlags(log.LstdFlags)
	// a session that sets GTK_THEME to a dark theme made the window report
	// prefers-color-scheme: dark whatever the desktop's colour scheme is. Without it Chromium follows the desktop's
	// setting (the portal's colour scheme), light or dark.
	os.Unsetenv("GTK_THEME")
	home, _ := os.UserHomeDir()
	data := flag.String("data", filepath.Join(home, ".local", "share", "fyr"), "Fyr's data directory")
	unit := flag.String("unit", "fyr.service", "fyrd's systemd unit")
	icon := flag.String("icon", defaultIcon(), "the app's icon (PNG)")
	background := flag.Bool("background", false, "start in the tray without the window (autostart)")
	quick := flag.Bool("quick", false, "open quick entry, in the running app when there is one")
	browser := flag.String("chromium", "", "the Chromium that draws the window (default: the bundled one, else one on PATH)")
	flag.Parse()

	cfg, _ := os.UserConfigDir()
	state := filepath.Join(home, ".local", "share", "fyr-desktop")
	if x := os.Getenv("XDG_DATA_HOME"); x != "" {
		state = filepath.Join(x, "fyr-desktop")
	}
	the = &app{
		owner:     desktop.Owner{Socket: session.SocketPath(*data, session.OwnerSocket)},
		svc:       desktop.Service{Unit: *unit},
		nixos:     desktop.NixOS(),
		logFile:   filepath.Join(*data, "daemon.log"),
		prefsPath: filepath.Join(cfg, "fyr", "desktop.json"),
		refresh:   make(chan struct{}, 1),
		tokens:    map[int][3]string{},
	}
	the.prefs = desktop.LoadPrefs(the.prefsPath)
	the.origin.Store(the.prefs.Origin)
	exe := *browser
	if exe == "" {
		exe = desktop.FindChromium(chromium)
	}
	if exe == "" {
		log.Fatal("fyr-desktop: no Chromium found; install chromium or pass -chromium")
	}
	the.win = &desktop.Chrome{
		Exec:       exe,
		Profile:    filepath.Join(state, "chromium"),
		Size:       the.prefs.Window,
		Origin:     the.originNow,
		SignedOut:  the.signedOut,
		Session:    func(have, ua string) (string, error) { return the.owner.Session(the.originNow(), have, ua) },
		LoadFailed: the.loadFailed,
		External:   shellOpenURI,
		Bridge:     the.bridge,
		Confirm:    the.confirm,
		Bounds:     the.windowSize,
		SignedIn:   func(c string) { the.device.SignedIn(c) },
	}
	the.quick = &desktop.Quick{Owner: the.owner, Endpoint: the.endpoint, Remembered: the.prefs.QuickProject, Save: func(ref string) {
		the.setPrefs(func(p *desktop.Prefs) { p.QuickProject = ref })
	}}
	the.key = &desktop.QuickKey{Desktop: os.Getenv("XDG_CURRENT_DESKTOP"), Press: the.openQuick,
		Load: func() bool { the.mu.Lock(); defer the.mu.Unlock(); return the.prefs.QuickKey },
		Save: func(on bool) { the.setPrefs(func(p *desktop.Prefs) { p.QuickKey = on }) }}
	os.Exit(shellRun(*icon, *background, *quick))
}

// defaultIcon is the icon the package installs next to the binary
// (share/icons/hicolor/512x512/apps), else none.
func defaultIcon() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	p := filepath.Join(filepath.Dir(exe), "..", "share", "icons", "hicolor", "512x512", "apps", "io.github.meros.Fyr.png")
	if _, err := os.Stat(p); err != nil {
		return ""
	}
	return filepath.Clean(p)
}

// start runs once, when GTK is up in the first instance.
func (a *app) start() {
	ctx, cancel := context.WithCancel(context.Background())
	a.stopFeed = cancel
	go a.watchService(ctx)
	go func() { a.dark.Store(desktop.PrefersDark()) }()
	a.key.Start(ctx)
	quickBuild()
	host, _ := os.Hostname()
	a.device = &desktop.Device{Owner: a.owner, Name: "Fyr app on " + host,
		Load: func() (string, bool) {
			a.mu.Lock()
			defer a.mu.Unlock()
			return a.prefs.Endpoint, a.prefs.PushOff
		},
		Save: func(ep string, off bool) {
			a.mu.Lock()
			if a.prefs.Endpoint == ep && a.prefs.PushOff == off {
				a.mu.Unlock()
				return
			}
			a.prefs.Endpoint, a.prefs.PushOff = ep, off
			a.mu.Unlock()
			a.persist()
		},
		Show: a.show, Up: a.feedUp,
		Waiting: func(w desktop.Waiting) {
			a.mu.Lock()
			a.waiting = w
			a.mu.Unlock()
		}}
	go a.device.Run(ctx)
	if o := a.originNow(); o == "" {
		go a.signIn() // the window opens on the first link
	}
}

// persist writes the newest prefs. Saves are one at a time and each writes
// what holds when it runs, so a slow save of an older copy never wins.
func (a *app) persist() {
	a.saveMu.Lock()
	defer a.saveMu.Unlock()
	a.mu.Lock()
	p := a.prefs
	a.mu.Unlock()
	if err := p.Save(a.prefsPath); err != nil {
		log.Printf("fyr-desktop: %v", err)
	}
}

// setPrefs changes the prefs and writes them.
func (a *app) setPrefs(change func(*desktop.Prefs)) {
	a.mu.Lock()
	change(&a.prefs)
	a.mu.Unlock()
	a.persist()
}

func (a *app) originNow() string { s, _ := a.origin.Load().(string); return s }

// signIn loads a one-time link from the owner socket.
func (a *app) signIn() {
	u, err := a.owner.Once()
	if err != nil {
		log.Printf("fyr-desktop: sign in: %v", err)
		a.offline.Store(true)
		a.win.Load(offlinePage("Nothing answers on "+a.owner.Socket+".", a.installed.Load()))
		return
	}
	if o := desktop.OriginOf(u); o != "" && o != a.originNow() {
		a.origin.Store(o)
		a.mu.Lock()
		a.prefs.Origin = o
		a.mu.Unlock()
		a.persist()
	}
	a.offline.Store(false)
	a.win.Load(u)
}

// feedUp: fyrd answers again (a start, a restart, an update). A window that
// failed to load loads again.
func (a *app) feedUp(up bool) {
	a.feedOK.Store(up)
	if up && a.offline.Load() {
		a.offline.Store(false)
		if o := a.originNow(); o != "" {
			a.win.Load(o + "/")
		} else {
			go a.signIn()
		}
	}
	a.poke()
}

func (a *app) show(n desktop.Notice) {
	p := a.notes.Plan(n)
	a.tokenMu.Lock()
	a.nextTok++
	tok := a.nextTok
	a.tokens[tok] = [3]string{p.Key, p.Ref, n.State}
	a.tokenMu.Unlock()
	shellNotify(tok, p.Summary, p.Body, p.Urgency, p.Replaces)
}

func (a *app) clearSummaries() {
	for _, id := range a.notes.Stale("", "summary") {
		shellCloseNotification(id)
	}
}

func (a *app) poke() {
	select {
	case a.refresh <- struct{}{}:
	default:
	}
}

// watchService keeps the tray's status line and Pause/Resume in step with
// the unit, and does at start what desktop.Service.Ensure says.
func (a *app) watchService(ctx context.Context) {
	if _, err := a.svc.Ensure(a.nixos); err != nil {
		log.Printf("fyr-desktop: %v", err)
	}
	t := time.NewTicker(10 * time.Second)
	defer t.Stop()
	for {
		st := a.svc.State()
		a.running.Store(st.Running())
		a.installed.Store(st.Installed)
		label := "Resume"
		if st.Running() {
			label = "Pause"
		}
		shellStatus(st.Words(), label, st.Installed)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-a.refresh:
		}
	}
}

const (
	menuOpen = iota
	menuBrowser
	menuPause
	menuLog
	menuQuit
	menuQuick
)

func (a *app) menu(item int) {
	switch item {
	case menuOpen:
		a.clearSummaries()
		a.win.Show("")
	case menuQuick:
		a.openQuick("")
	case menuBrowser:
		go func() {
			u, err := a.owner.Once()
			if err != nil {
				if o := a.originNow(); o != "" {
					shellOpenURI(o + "/")
					return
				}
				log.Printf("fyr-desktop: open in browser: %v", err)
				shellError("Fyr does not answer", err.Error())
				return
			}
			shellOpenURI(u)
		}()
	case menuPause:
		if a.running.Load() {
			shellConfirmPause()
			return
		}
		go func() {
			if err := a.svc.Resume(); err != nil {
				log.Printf("fyr-desktop: %v", err)
				shellError("Could not resume Fyr", err.Error())
			}
			a.poke()
		}()
	case menuLog:
		if _, err := os.Stat(a.logFile); err != nil {
			shellError("No log file yet", "Fyr has not written a log file at "+a.logFile+" yet.")
			return
		}
		shellOpenFile(desktop.FileURI(a.logFile))
	case menuQuit:
		if a.stopFeed != nil {
			a.stopFeed()
		}
		go func() {
			a.win.Quit()
			shellQuit()
		}()
	}
}

//export goPauseConfirmed
func goPauseConfirmed() {
	go func() {
		if err := the.svc.Pause(); err != nil {
			log.Printf("fyr-desktop: %v", err)
			shellError("Could not pause Fyr", err.Error())
		}
		the.poke()
	}()
}

//export goStartup
func goStartup() { the.started.Do(the.start) }

//export goActivate
func goActivate() {
	the.clearSummaries()
	go the.win.Show("")
}

//export goActivationToken
func goActivationToken(token *C.char) { the.win.ActivationToken(C.GoString(token)) }

// signedOut: the window's main page answered 401. It asks the owner socket for
// a new link, at most once in desktop.Signin's gap; inside it the signed-out
// page shows.
func (a *app) signedOut() bool {
	if !a.signin.Allow(time.Now()) {
		return false
	}
	go a.signIn()
	return true
}

func (a *app) loadFailed() {
	a.offline.Store(true)
	// fyrd answers on its socket but not where the window looked: it moved to
	// another port. A new link carries the new origin.
	if a.feedOK.Load() && a.signin.Allow(time.Now()) {
		go a.signIn()
		return
	}
	a.win.Load(offlinePage("Nothing answers at "+a.originNow()+".", a.installed.Load()))
}

func (a *app) windowSize(g desktop.Geometry) {
	a.mu.Lock()
	if g.Maximized { // keep the size and position to come back to
		g.Width, g.Height, g.Left, g.Top = a.prefs.Window.Width, a.prefs.Window.Height, a.prefs.Window.Left, a.prefs.Window.Top
	}
	a.prefs.Window = g
	a.mu.Unlock()
	a.persist()
}

//export goMenu
func goMenu(item C.int) { the.menu(int(item)) }

//export goNotified
func goNotified(token C.int, id C.guint32) {
	the.tokenMu.Lock()
	rs, ok := the.tokens[int(token)]
	delete(the.tokens, int(token))
	the.tokenMu.Unlock()
	if ok && id != 0 {
		the.notes.PostedKey(rs[0], rs[1], rs[2], uint32(id))
	}
}

//export goNotifyAction
func goNotifyAction(id C.guint32, action *C.char) {
	ref, ok := the.notes.Clicked(uint32(id))
	if !ok {
		return // another app's
	}
	the.openRef(ref)
}

// endpoint is the app's native device, "" while its notifications are off.
func (a *app) endpoint() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.prefs.PushOff {
		return ""
	}
	return a.prefs.Endpoint
}

// openPath shows the window on a page of Fyr.
func (a *app) openPath(path string) {
	if o := a.originNow(); o != "" {
		go a.win.Show(o + path)
	} else {
		go a.win.Show("")
	}
}

// openRef shows the window on a thread's card, the inbox for "".
func (a *app) openRef(ref string) { a.openPath(desktop.OpenPath(ref)) }

//export goNotifyClosed
func goNotifyClosed(id C.guint32) { the.notes.Closed(uint32(id)) }

// confirm answers the page's {op: "confirm"}: the owner
// socket confirms the window's session, so approving or adding a device and
// pairing a host work in the app with no passkey. A phone confirms with its
// passkey instead; the app's web view has none to use, and the machine's own
// socket is the owner (the owner's choice).
func (a *app) confirm(cookie string) (any, error) {
	until, err := a.owner.Confirm(cookie)
	if err != nil {
		return nil, err
	}
	return map[string]any{"ok": true, "until": until}, nil
}

// bridge answers the page's fyrPush message (web/src/pwa/pwa.ts): turning on
// stores the device on the owner socket. The window answers only Fyr's own
// page in its main frame.
func (a *app) bridge(m []byte) (any, error) {
	if r, ok := a.key.Bridge(context.Background(), m); ok {
		return r, nil
	}
	return a.device.Bridge(m, func(threadID, state string) {
		for _, id := range a.notes.Stale(threadID, state) {
			shellCloseNotification(id)
		}
	})
}
