package authtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/meros/fyr/internal/store"
	"io"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/session"
)

// OwnerCall calls the owner socket, as the fyr command does; nothing gates it
// (decision 0030 5.1 rule 1).
func (f *Fyrd) OwnerCall(method, path string, body any) (map[string]any, error) {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, _ := newRequest(method, "http://owner"+path, rd)
	resp, err := Unix(f.Sock(session.OwnerSocket)).Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 {
		return out, fmt.Errorf("%s %s: %s %v", method, path, resp.Status, out["error"])
	}
	return out, nil
}

// Fyr runs the real `fyr` command against this install's data folder
// (`fyr open`, `fyr device add`, …) and returns what it printed.
func (f *Fyrd) Fyr(args ...string) (string, error) {
	bin, err := Binary("fyr")
	if err != nil {
		return "", err
	}
	cmd := Command(bin, append(args, "-data", f.Data)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("fyr %v: %v\n%s", args, err, out)
	}
	return string(out), nil
}

// Member is an install of the roster, as `fyr host list` shows it.
type Member struct {
	ID    string
	Name  string
	Self  bool
	Port  int
	Drive bool
}

// Roster is `fyr host list`.
type Roster struct {
	Members    []Member
	Rounds     int64
	OwnerLogin string
}

// Roster reads the install's roster through the owner socket.
func (f *Fyrd) Roster() (*Roster, error) {
	out, err := f.OwnerCall("GET", "/host/list", nil)
	if err != nil {
		return nil, err
	}
	b, _ := json.Marshal(out)
	var r Roster
	json.Unmarshal(b, &r)
	return &r, nil
}

// MemberNames is the names of the installs this one knows besides itself.
func (r *Roster) Others() []string {
	var out []string
	for _, m := range r.Members {
		if !m.Self {
			out = append(out, m.Name)
		}
	}
	return out
}

// WaitRoster polls until cond holds for the install's roster, or the deadline.
func (f *Fyrd) WaitRoster(d time.Duration, cond func(*Roster) bool) (*Roster, error) {
	end := time.Now().Add(d)
	var last *Roster
	var lastErr error
	for {
		last, lastErr = f.Roster()
		if lastErr == nil && cond(last) {
			return last, nil
		}
		if time.Now().After(end) {
			return last, fmt.Errorf("roster condition not met (%v): %+v\n%s", lastErr, last, f.Log())
		}
		time.Sleep(50 * time.Millisecond)
	}
}

// BreakDevices writes a device table that cannot be read into a data folder's database.
func BreakDevices(t testing.TB, dir string) {
	t.Helper()
	st, err := store.Open(filepath.Join(dir, "fyr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.SetKV("auth.devices", "not json"); err != nil {
		t.Fatal(err)
	}
}

// LinkOf is how a front sees a host: its link state, as /api/front/state shows it.
type LinkOf struct {
	State, Via, Opened string
	Error              struct{ Kind, Text string }
}

// HostLink reads hosts[].link of a host from a front, through a session.
func HostLink(f *Fyrd, cookie, host string) (LinkOf, bool) {
	r, err := f.Get("/api/front/state", cookie)
	if err != nil || r.Status != 200 {
		return LinkOf{}, false
	}
	var st struct {
		Hosts []struct {
			Name   string
			Online bool
			Link   *LinkOf
		}
	}
	json.Unmarshal(r.Body, &st)
	for _, h := range st.Hosts {
		if h.Name == host && h.Link != nil {
			return *h.Link, true
		}
	}
	return LinkOf{}, false
}

// HostPath is the front's path for a call to the host named host
// (/api/h/<its install id><rest>, decision 0031): the front lists its hosts
// with their ids, and a call names the host by id, never by name. A host the
// front does not list gives a path that is 404.
func (f *Fyrd) HostPath(cookie, host, rest string) string {
	r, err := f.Get("/api/front/state", cookie)
	if err == nil && r.Status == 200 {
		var st struct {
			Hosts []struct{ ID, Name string }
		}
		json.Unmarshal(r.Body, &st)
		for _, h := range st.Hosts {
			if h.Name == host && h.ID != "" {
				return "/api/h/" + h.ID + rest
			}
		}
	}
	return "/api/h/no-host-named-" + host + rest
}
