package desktop

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/session"
)

// Quick entry (decision 0057, V0.linux-quick-entry): start a thread from
// anywhere with one key. The window is GTK (cmd/fyr-desktop/quick.go); this is
// what it holds and sends.

// QuickProject is a project a quick entry may start in (GET /quick/projects).
type QuickProject struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Host   string `json:"host"`
	Online bool   `json:"online"`
	Last   bool   `json:"last"`
}

// ProjectLabels is each project's line in the chooser: its name, the host
// when there are several, and that the host is offline.
func ProjectLabels(ps []QuickProject) []string {
	hosts := map[string]bool{}
	for _, p := range ps {
		hosts[p.Host] = true
	}
	out := make([]string, len(ps))
	for i, p := range ps {
		switch {
		case !p.Online:
			out[i] = p.Name + " · " + p.Host + " is offline"
		case len(hosts) > 1:
			out[i] = p.Name + " · " + p.Host
		default:
			out[i] = p.Name
		}
	}
	return out
}

// WaitingRow is one thing that needs the owner, in the inbox's own words.
type WaitingRow struct {
	Ref     string `json:"ref"`
	Title   string `json:"title"`
	Move    string `json:"move"`
	Subject string `json:"subject"`
	URL     string `json:"url"` // a workspace's own page
}

// Path is the page of Fyr the row opens.
func (r WaitingRow) Path() string {
	if strings.HasPrefix(r.URL, "/") && !strings.HasPrefix(r.URL, "//") {
		return r.URL
	}
	return OpenPath(r.Ref)
}

// Waiting is what needs the owner now: how many, how many threads work, and
// the first rows.
type Waiting struct {
	Count   int          `json:"count"`
	Working int          `json:"working"`
	Rows    []WaitingRow `json:"rows"`
}

// WaitingWords says how many things wait.
func WaitingWords(n int) string {
	switch n {
	case 0:
		return "Nothing waits for you"
	case 1:
		return "1 waits for you"
	}
	return fmt.Sprintf("%d wait for you", n)
}

// maxQuickImage bounds one picture, so that all of them fit in the 25 MB
// fyrd takes, base64 included.
const (
	maxQuickImage  = 9 << 19 // 4.5 MB
	maxQuickImages = 4
)

var errNoFyrd = errors.New("Fyr is not answering.")

// Quick is the quick entry: its text, pictures and project. It outlives the
// window, so closing the window keeps them.
type Quick struct {
	Owner Owner
	// Endpoint is the app's own (POST /push/native): the thread starts as the
	// client the app's window is signed in as.
	Endpoint func() string
	// Remembered is the project of the last entry, kept between starts; Save
	// is told a new one.
	Remembered string
	Save       func(ref string)

	mu       sync.Mutex
	text     string
	images   [][]byte
	projects []QuickProject
	choice   string // the owner's own choice since the last entry, "" for none
	id       string // the entry's commandId, new once the entry differs
}

// Refresh reads the projects.
func (q *Quick) Refresh() error {
	resp, err := q.Owner.client(5 * time.Second).Get("http://owner" + session.OwnerPathQuickProjects)
	if err != nil {
		return errNoFyrd
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return errors.New("This Fyr cannot start a thread from here yet. It can after its next update.")
	}
	var ps []QuickProject
	if resp.StatusCode != 200 || json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&ps) != nil {
		return errors.New("Fyr could not list the projects.")
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	q.projects = ps
	return nil
}

// Projects is the list as last read.
func (q *Quick) Projects() []QuickProject {
	q.mu.Lock()
	defer q.mu.Unlock()
	return append([]QuickProject(nil), q.projects...)
}

func (q *Quick) find(ref string) (QuickProject, bool) {
	for _, p := range q.projects {
		if ref != "" && p.Ref == ref {
			return p, true
		}
	}
	return QuickProject{}, false
}

// project is the chosen one: the owner's choice, else the last entry's, else
// the one the front used last, else the first that can start.
func (q *Quick) project() (QuickProject, bool) {
	for _, ref := range []string{q.choice, q.Remembered} {
		if p, ok := q.find(ref); ok {
			return p, true
		}
	}
	for _, p := range q.projects {
		if p.Last {
			return p, true
		}
	}
	for _, p := range q.projects {
		if p.Online {
			return p, true
		}
	}
	if len(q.projects) > 0 {
		return q.projects[0], true
	}
	return QuickProject{}, false
}

// Project is the chosen project's ref, "" when there is none.
func (q *Quick) Project() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	p, _ := q.project()
	return p.Ref
}

// Choose is the owner's choice of project.
func (q *Quick) Choose(ref string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.choice != ref {
		q.choice, q.id = ref, ""
	}
}

// SetText keeps what is written.
func (q *Quick) SetText(s string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.text != s {
		q.text, q.id = s, ""
	}
}

// Text is what is written.
func (q *Quick) Text() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.text
}

// AddImage adds a PNG from the clipboard.
func (q *Quick) AddImage(png []byte) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	switch {
	case len(png) > maxQuickImage:
		return errors.New("That picture is too large. The limit is 4.5 MB.")
	case len(q.images) >= maxQuickImages:
		return fmt.Errorf("An entry holds at most %d pictures.", maxQuickImages)
	}
	q.images, q.id = append(q.images, png), ""
	return nil
}

// ClearImages removes the pictures.
func (q *Quick) ClearImages() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.images, q.id = nil, ""
}

// Images is how many pictures the entry holds.
func (q *Quick) Images() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.images)
}

// Send starts the thread. An error is a line for the owner; the entry then
// stays as it is, and sending it again carries the same commandId, so an
// answer that was lost starts no second thread.
func (q *Quick) Send() error {
	type image struct {
		MediaType string `json:"mediaType"`
		Data      string `json:"data"`
	}
	endpoint := q.Endpoint()
	q.mu.Lock()
	text := strings.TrimSpace(q.text)
	p, ok := q.project()
	var refuse error
	switch {
	case text == "" && len(q.images) == 0:
		refuse = errors.New("Write what to do first.")
	case !ok:
		refuse = errors.New("There is no project to start in.")
	case !p.Online:
		refuse = fmt.Errorf("%s is offline. Choose another project, or wait until it is back.", p.Host)
	}
	if refuse == nil && endpoint == "" {
		refuse = errors.New("Turn on Fyr's notifications on this computer first (Settings, This device). Quick entry needs them for now.")
	}
	if refuse != nil {
		q.mu.Unlock()
		return refuse
	}
	if q.id == "" {
		b := make([]byte, 16)
		rand.Read(b)
		q.id = "quick-" + hex.EncodeToString(b)
	}
	id := q.id
	var imgs []image
	for _, b := range q.images {
		imgs = append(imgs, image{"image/png", base64.StdEncoding.EncodeToString(b)})
	}
	q.mu.Unlock()

	body, _ := json.Marshal(struct {
		Endpoint  string  `json:"endpoint"`
		Project   string  `json:"project"`
		Text      string  `json:"text"`
		Images    []image `json:"images,omitempty"`
		CommandID string  `json:"commandId"`
	}{endpoint, p.Ref, text, imgs, id})
	resp, err := q.Owner.client(25*time.Second).Post("http://owner"+session.OwnerPathQuickThread, "application/json", bytes.NewReader(body))
	if err != nil {
		return errNoFyrd
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		// fyrd lost the app, or is too old: the stream's next start stores it.
		return errors.New("Fyr does not know this app right now. Try again in a moment.")
	}
	var out struct {
		OK          bool
		Word, Error string
	}
	json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&out)
	if resp.StatusCode != 200 || !out.OK {
		for _, w := range []string{out.Word, out.Error} {
			if w != "" {
				return errors.New(w)
			}
		}
		return errors.New("Fyr did not start the thread.")
	}
	q.mu.Lock()
	if q.id == id { // not changed while it was on its way
		q.text, q.images, q.id = "", nil, ""
	}
	q.Remembered, q.choice = p.Ref, ""
	save := q.Save
	q.mu.Unlock()
	if save != nil {
		save(p.Ref)
	}
	return nil
}

// KeyLine is how the owner gives quick entry a key where the app cannot: the
// line to add, and where.
type KeyLine struct {
	Where string `json:"where"`
	Line  string `json:"line"`
}

// KeyLineFor is the line for a desktop (XDG_CURRENT_DESKTOP).
func KeyLineFor(current string) KeyLine {
	for _, d := range strings.Split(strings.ToLower(current), ":") {
		switch d {
		case "sway":
			return KeyLine{"Add this line to Sway's config", "bindsym Ctrl+Mod1+space exec fyr-desktop -quick"}
		case "hyprland":
			return KeyLine{"Add this line to Hyprland's config", "bind = CTRL ALT, SPACE, exec, fyr-desktop -quick"}
		case "niri":
			return KeyLine{"Add this line to the binds in niri's config", `Ctrl+Alt+Space { spawn "fyr-desktop" "-quick"; }`}
		}
	}
	return KeyLine{"Add a keyboard shortcut for this in your desktop's settings", "fyr-desktop -quick"}
}
