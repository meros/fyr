package desktop

import (
	"encoding/json"
	"github.com/meros/fyr/internal/fsutil"
	"log"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Geometry is the window's size and position, restored at the next start.
type Geometry struct {
	Left      *int `json:"left,omitempty"`
	Top       *int `json:"top,omitempty"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximized bool `json:"maximized,omitempty"`
}

// Equal reports whether g and o hold the same window geometry values.
func (g Geometry) Equal(o Geometry) bool {
	eqPtr := func(a, b *int) bool {
		if a == nil || b == nil {
			return a == b
		}
		return *a == *b
	}
	return g.Width == o.Width && g.Height == o.Height && g.Maximized == o.Maximized &&
		eqPtr(g.Left, o.Left) && eqPtr(g.Top, o.Top)
}

// DefaultGeometry is the first window's size.
var DefaultGeometry = Geometry{Width: 1280, Height: 820}

// Prefs is what the app remembers between starts, in
// ~/.config/fyr/desktop.json: the window's size and the origin it last
// signed in to, so a start loads the app with the session it has and asks
// for a one-time link only when it has none that works.
type Prefs struct {
	Window Geometry `json:"window"`
	Origin string   `json:"origin,omitempty"`
	// Endpoint is this app's native push device (POST /push/native), kept
	// so its settings survive restarts; PushOff: the owner turned the
	// device's notifications off in Settings.
	Endpoint string `json:"endpoint,omitempty"`
	PushOff  bool   `json:"pushOff,omitempty"`
	// QuickProject is the project of the last quick entry; QuickKey: the owner
	// turned its key on.
	QuickProject string `json:"quickProject,omitempty"`
	QuickKey     bool   `json:"quickKey,omitempty"`
}

// LoadPrefs reads path; a missing or broken file gives the defaults.
func LoadPrefs(path string) Prefs {
	p := Prefs{Window: DefaultGeometry}
	if b, err := os.ReadFile(path); err == nil {
		json.Unmarshal(b, &p)
	}
	if p.Window.Width < 400 || p.Window.Height < 300 {
		p.Window = DefaultGeometry
	}
	if !strings.HasPrefix(p.Endpoint, NativePrefix) {
		p.Endpoint = ""
	}
	return p
}

// Save writes p to path through a temporary file.
func (p Prefs) Save(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(p, "", "  ")
	// 0o644 as before: window geometry and the endpoint, not a secret.
	return fsutil.WriteAtomic(path, b, 0o644)
}

// OriginOf is the scheme://host:port of a link, "" when it has none.
func OriginOf(link string) string {
	u, err := url.Parse(link)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// AllowedExternalURI reports whether link uses a URI scheme allowed to be
// handed to the desktop's external launcher: http, https (with a host), or
// mailto. Dangerous schemes (file:, ssh:, smb:, custom handlers) are rejected.
func AllowedExternalURI(link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != ""
	case "mailto":
		return true
	}
	return false
}

// OpenWith starts program with link as its one argument, for a desktop where
// the browser comes forward only for a link that carries an activation token
// (V0.desktop-open-links). No shell reads the link. The error says that program
// did not start; what it says when it fails later goes to the log.
func OpenWith(program, link string) error {
	cmd := exec.Command(program, link)
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		if err := cmd.Wait(); err != nil {
			log.Printf("fyr-desktop: %s: %v", program, err)
		}
	}()
	return nil
}

// FileURI returns a properly percent-encoded file:// URI for path.
func FileURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return (&url.URL{Scheme: "file", Path: filepath.ToSlash(path)}).String()
}

// External reports whether a link the page follows leaves Fyr for the
// default browser/external handler: any http(s) link off Fyr's origin, or
// mailto:. Other schemes (file:, ssh:, smb:, custom handlers) are not handed
// to the desktop launcher. Fyr's own pages, about:, data: and blob: stay.
func External(origin, link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != "" && (origin == "" || !strings.EqualFold(u.Scheme+"://"+u.Host, origin))
	case "mailto":
		return true
	}
	return false
}

// ChildWindow reports whether a page that asked for a window of its own
// (target=_blank, window.open) gets one in the app: a Fyr page, as a preview
// does, and the empty, about:, data: and blob: pages a script makes for
// itself. Every other link goes to the default browser:
// the window closes such a page when Chromium attaches it, or stops its first
// load off Fyr (chrome.go).
func ChildWindow(origin, link string) bool {
	u, err := url.Parse(link)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
		return u.Host != "" && !External(origin, link)
	case "", "about", "data", "blob":
		return true
	}
	return false
}

// OpenPath is the page a click on a notification opens: the thread, as a
// tap on a push does (/?open=), or the inbox for a push about no
// thread.
func OpenPath(ref string) string {
	if ref == "" {
		return "/"
	}
	return "/?open=" + url.QueryEscape(ref)
}

// pagePath is the page of a push or a row: its own url when it names a page of
// Fyr, else its thread.
func pagePath(u, ref string) string {
	if strings.HasPrefix(u, "/") && !strings.HasPrefix(u, "//") && !strings.HasPrefix(u, "/\\") {
		return u
	}
	return OpenPath(ref)
}

// Signin decides when a signed-out window asks the owner socket for a new
// link: at once the first time, then not again within Gap, so a front
// that refuses the link (a revoked device, enforce mode without the owner
// way) shows its signed-out page instead of looping.
type Signin struct {
	Gap  time.Duration // default 30 s
	mu   sync.Mutex
	last time.Time
}

// Allow reports whether a new link may be asked for at now.
func (s *Signin) Allow(now time.Time) bool {
	gap := s.Gap
	if gap == 0 {
		gap = 30 * time.Second
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.last.IsZero() && now.Sub(s.last) < gap {
		return false
	}
	s.last = now
	return true
}
