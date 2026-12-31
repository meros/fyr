package desktop

import (
	"encoding/json"
	"net"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// quickFyrd is an owner socket that speaks decision 0057's quick entry.
type quickFyrd struct {
	mu       sync.Mutex
	projects string
	got      []map[string]any
	reply    func(w http.ResponseWriter)
}

func (f *quickFyrd) start(t *testing.T) Owner {
	t.Helper()
	sock := filepath.Join(t.TempDir(), "owner.sock")
	ln, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method + " " + r.URL.Path {
		case "GET /quick/projects":
			w.Write([]byte(f.projects))
		case "POST /quick/thread":
			var m map[string]any
			json.NewDecoder(r.Body).Decode(&m)
			f.got = append(f.got, m)
			f.reply(w)
		default:
			w.WriteHeader(404)
		}
	})}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return Owner{Socket: sock}
}

const threeProjects = `[{"ref":"H/a","name":"acme","host":"host-a","online":true},
 {"ref":"H/b","name":"site","host":"host-a","online":true,"last":true},
 {"ref":"I/c","name":"far","host":"host-b","online":false}]`

func okReply(w http.ResponseWriter) { w.Write([]byte(`{"ok":true,"ref":"H/t_1"}`)) }

func TestQuickEntryStartsAThreadInTheChosenProject(t *testing.T) {
	f := &quickFyrd{projects: threeProjects, reply: okReply}
	q := &Quick{Owner: f.start(t)}
	if err := q.Refresh(); err != nil {
		t.Fatal(err)
	}
	if ps := q.Projects(); len(ps) != 3 || q.Project() != "H/b" {
		t.Fatalf("the last project is chosen: %q of %+v", q.Project(), ps)
	}
	q.Choose("H/a")
	q.SetText("  Fix the export\nplease ")
	if err := q.AddImage([]byte("\x89PNG\r\n\x1a\nx")); err != nil {
		t.Fatal(err)
	}
	if err := q.Send(); err != nil {
		t.Fatal(err)
	}
	m := f.got[0]
	if m["project"] != "H/a" || m["text"] != "Fix the export\nplease" || m["commandId"] == "" {
		t.Fatalf("sent %v", m)
	}
	img := m["images"].([]any)[0].(map[string]any)
	if img["mediaType"] != "image/png" || img["data"] != "iVBORw0KGgp4" {
		t.Fatalf("image %v", img)
	}
	if q.Text() != "" || q.Images() != 0 {
		t.Fatal("a sent entry leaves an empty window")
	}
	if q.Refresh(); q.Project() != "H/a" {
		t.Fatal("the project just used is remembered over the front's own last")
	}
}

// A refusal keeps the text, and the same entry sent again carries the same
// commandId, so an answer that was lost starts no second thread.
func TestQuickEntryKeepsTheTextWhenItWasNotSent(t *testing.T) {
	f := &quickFyrd{projects: threeProjects, reply: func(w http.ResponseWriter) {
		w.WriteHeader(502)
		w.Write([]byte(`{"ok":false,"code":"offline","word":"host-a does not answer. Nothing was sent."}`))
	}}
	q := &Quick{Owner: f.start(t)}
	q.Refresh()
	q.SetText("one")
	if err := q.Send(); err == nil || err.Error() != "host-a does not answer. Nothing was sent." {
		t.Fatalf("the front's word is shown: %v", err)
	}
	if q.Text() != "one" {
		t.Fatal("the text stays")
	}
	q.Send()
	q.SetText("two")
	q.Send()
	if f.got[0]["commandId"] != f.got[1]["commandId"] || f.got[1]["commandId"] == f.got[2]["commandId"] {
		t.Fatalf("same entry same id, other entry other id: %v", f.got)
	}
}

func TestQuickEntryRefusesWhatCannotStart(t *testing.T) {
	f := &quickFyrd{projects: threeProjects, reply: okReply}
	q := &Quick{Owner: f.start(t)}
	if err := q.Send(); err == nil {
		t.Fatal("no text")
	}
	q.SetText("x")
	if err := q.Send(); err == nil {
		t.Fatal("no project")
	}
	q.Refresh()
	q.Choose("I/c")
	if err := q.Send(); err == nil || !strings.Contains(err.Error(), "host-b") {
		t.Fatalf("an offline host says which: %v", err)
	}
	if len(f.got) != 0 {
		t.Fatal("nothing was sent")
	}
	if err := q.AddImage(make([]byte, maxQuickImage+1)); err == nil {
		t.Fatal("a picture too large to send")
	}
	// A fyrd without quick entry, and none at all.
	q = &Quick{Owner: Owner{Socket: filepath.Join(t.TempDir(), "none")}}
	if err := q.Refresh(); err == nil || err.Error() != "Fyr is not answering." {
		t.Fatalf("no fyrd: %v", err)
	}
}

// A new list never moves the owner's own choice (U26); a project that is gone
// does.
func TestQuickEntryRefreshKeepsTheChoice(t *testing.T) {
	f := &quickFyrd{projects: threeProjects, reply: okReply}
	q := &Quick{Owner: f.start(t), Remembered: "H/a"}
	q.Refresh()
	if q.Project() != "H/a" {
		t.Fatalf("remembered between starts: %q", q.Project())
	}
	q.Choose("I/c")
	q.Refresh()
	if q.Project() != "I/c" {
		t.Fatal("a refresh moved the choice")
	}
	f.mu.Lock()
	f.projects = `[{"ref":"H/a","name":"acme","host":"host-a","online":true}]`
	f.mu.Unlock()
	q.Refresh()
	if q.Project() != "H/a" {
		t.Fatal("a project that is gone cannot stay chosen")
	}
}

func TestProjectLabelsTellHostsApart(t *testing.T) {
	got := ProjectLabels([]QuickProject{{Name: "acme", Host: "host-a", Online: true}, {Name: "acme", Host: "host-b", Online: true}, {Name: "far", Host: "host-b"}})
	want := []string{"acme · host-a", "acme · host-b", "far · host-b is offline"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("%q", got)
	}
	if got := ProjectLabels([]QuickProject{{Name: "acme", Host: "host-a", Online: true}}); got[0] != "acme" {
		t.Fatalf("one host is not named: %q", got)
	}
}

func TestWaitingWords(t *testing.T) {
	for n, want := range map[int]string{0: "Nothing waits for you", 1: "1 waits for you", 3: "3 wait for you"} {
		if got := WaitingWords(n); got != want {
			t.Errorf("%d: %q", n, got)
		}
	}
}

func TestKeyLinePerDesktop(t *testing.T) {
	for desk, want := range map[string]string{
		"sway":         "bindsym Ctrl+Mod1+space exec fyr-desktop -quick",
		"poise:sway":   "bindsym Ctrl+Mod1+space exec fyr-desktop -quick",
		"Hyprland":     "bind = CTRL ALT, SPACE, exec, fyr-desktop -quick",
		"niri":         `Ctrl+Alt+Space { spawn "fyr-desktop" "-quick"; }`,
		"GNOME":        "fyr-desktop -quick",
		"ubuntu:GNOME": "fyr-desktop -quick",
		"":             "fyr-desktop -quick",
	} {
		if got := KeyLineFor(desk); got.Line != want || (got.Where == "") {
			t.Errorf("%q: %+v", desk, got)
		}
	}
}
