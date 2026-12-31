// Package desktop is the logic of Fyr's Linux app (decision 0038), kept out
// of the GTK shell (cmd/fyr-desktop) so it is tested without a display: the
// owner socket's one-time link and native push device, the systemd unit
// behind Pause and Resume, the window's remembered size, which links leave
// for the browser, and when a signed-out window asks for a new link.
//
// The app is a push device as Fyr.app is: fyrd decides
// what to push to it, by the same rules and settings as a phone, and the
// app only shows it.
package desktop

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/meros/fyr/internal/session"
)

// Owner talks to fyrd's owner socket (decision 0028): only this
// user reaches it.
type Owner struct {
	Socket string
}

func (o Owner) client(timeout time.Duration) *http.Client {
	return session.OwnerClient(o.Socket, timeout)
}

// Once asks for a one-time sign-in link, as `fyr open` does.
func (o Owner) Once() (string, error) {
	resp, err := o.client(5*time.Second).Post("http://owner"+session.OwnerPathSessionOnce, "application/json", nil)
	if err != nil {
		return "", fmt.Errorf("Fyr does not answer on %s (is it running, as this user?): %w", o.Socket, unwrapOwnerErr(err))
	}
	defer resp.Body.Close()
	var out struct{ URL, Error string }
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || out.URL == "" {
		return "", fmt.Errorf("Fyr refused: %s %s", resp.Status, out.Error)
	}
	return out.URL, nil
}

// unwrapOwnerErr strips the synthetic "http://owner/..." URL wrapper that
// net/http adds around Unix socket dial errors.
func unwrapOwnerErr(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		return ue.Err
	}
	return err
}

// ErrUnknown: fyrd no longer knows the endpoint (the device was removed);
// the app stores itself again.
var ErrUnknown = errors.New("fyrd does not know this device")

// Registration is what the app says of itself (POST /push/native).
type Registration struct {
	// Endpoint is the one the app holds, while fyrd still knows it, so the
	// device's settings survive restarts; "" asks for a new one.
	Endpoint string `json:"endpoint"`
	Device   string `json:"device"`
	// Offers: the app draws actions, and takes withdraw and waiting lines.
	Offers int `json:"offers"`
	// Quiet: notifications are off; the list and quick entry go on.
	Quiet bool `json:"quiet,omitempty"`
	// Cookie is the window's session: it ties the app to the client the window
	// is signed in as, which is who a press or a quick entry comes from; ""
	// keeps the tie there is.
	Cookie string `json:"cookie,omitempty"`
}

// Register stores this app as a native push device and returns its endpoint,
// and whether fyrd took it as a quiet one (an older fyrd does not say so, and
// goes on sending notifications).
func (o Owner) Register(reg Registration) (endpoint string, quiet bool, err error) {
	reg.Offers = 1
	body, _ := json.Marshal(reg)
	resp, err := o.client(5*time.Second).Post("http://owner"+session.OwnerPathPushNative, "application/json", bytes.NewReader(body))
	if err != nil {
		return "", false, err
	}
	defer resp.Body.Close()
	var out struct {
		OK       bool
		Quiet    bool
		Endpoint string
		Error    string
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || !strings.HasPrefix(out.Endpoint, NativePrefix) {
		return "", false, fmt.Errorf("POST /push/native: %s %s", resp.Status, out.Error)
	}
	return out.Endpoint, out.Quiet, nil
}

// Act sends a press on a notification. The same id again is the same press.
func (o Owner) Act(endpoint, notice, action, text, id string) (Pressed, error) {
	m := map[string]string{"endpoint": endpoint, "notice": notice, "action": action, "commandId": id}
	if text != "" {
		m["text"] = text
	}
	body, _ := json.Marshal(m)
	resp, err := o.client(25*time.Second).Post("http://owner"+session.OwnerPathPushNativeAct, "application/json", bytes.NewReader(body))
	if err != nil {
		return Pressed{}, err
	}
	defer resp.Body.Close()
	var out struct{ Code, Word, Error string }
	err = json.NewDecoder(resp.Body).Decode(&out)
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		return Pressed{Code: "changed", Word: "This notification no longer works. Open Fyr."}, nil
	case resp.StatusCode != 200 || err != nil || out.Code == "":
		return Pressed{}, fmt.Errorf("POST /push/native/act: %s %s", resp.Status, out.Error)
	}
	return Pressed{Code: out.Code, Word: out.Word}, nil
}

// Confirm asks the owner socket to confirm the window's session (POST
// /session/confirm): the page may then change who is
// trusted (approve or add a device, pair a host) for 5 minutes. The window has
// no passkey to use; the socket stands for it, as fyr device does.
func (o Owner) Confirm(cookie string) (string, error) {
	body, _ := json.Marshal(map[string]string{"cookie": cookie})
	resp, err := o.client(5*time.Second).Post("http://owner"+session.OwnerPathSessionConfirm, "application/json", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	var out struct {
		OK    bool
		Until string
		Error string
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || !out.OK {
		return "", fmt.Errorf("POST /session/confirm: %s %s", resp.Status, out.Error)
	}
	return out.Until, nil
}

// NativePrefix starts a native device's endpoint (push.NativePrefix).
const NativePrefix = "native:"

// Notice is a push for this app: a line of /push/native/stream, with Ref the
// thread it opens (`<hostId>/<threadId>`, or the id alone). ID and what follows
// it are the offer (V0.native-offers); without ID the notice offers nothing.
type Notice struct {
	Title string
	Body  string
	State string
	Ref   string
	URL   string // the page it opens, when that is not the thread

	ID       string
	Actions  []Action
	Reply    *ReplyOffer
	Complete bool   // Actions are every choice there is
	Private  string // for a locked screen
}

func noticeOf(line []byte) (Notice, bool) {
	var p struct {
		Title    string      `json:"title"`
		Body     string      `json:"body"`
		ThreadID string      `json:"threadId"`
		Host     string      `json:"host"`
		State    string      `json:"state"`
		URL      string      `json:"url"`
		Notice   string      `json:"notice"`
		Actions  []Action    `json:"actions"`
		Reply    *ReplyOffer `json:"reply"`
		Complete bool        `json:"complete"`
		Private  string      `json:"private"`
	}
	if json.Unmarshal(line, &p) != nil || (p.Title == "" && p.Body == "") {
		return Notice{}, false
	}
	ref := p.ThreadID
	if p.Host != "" && ref != "" {
		ref = p.Host + "/" + ref
	}
	return Notice{Title: p.Title, Body: p.Body, State: p.State, Ref: ref, URL: p.URL,
		ID: p.Notice, Actions: p.Actions, Reply: p.Reply, Complete: p.Complete, Private: p.Private}, true
}

// silence is how long the stream may say nothing before it counts as gone:
// fyrd sends an empty line every 30 s.
const silence = 90 * time.Second

// Feed hears the lines of a push stream. Each func is optional.
type Feed struct {
	Up      func() // the stream answers
	Show    func(Notice)
	Waiting func(Waiting) // what needs the owner, whole each time
	// Withdraw: the thing notice was about is handled, close it.
	Withdraw func(notice string)
}

// line gives one line of the stream to its func. A kind of line this app does
// not know is no notification.
func (f Feed) line(b []byte) {
	var k struct {
		Type string `json:"type"`
	}
	if json.Unmarshal(b, &k) != nil {
		return
	}
	switch k.Type {
	case "":
		if n, ok := noticeOf(b); ok && f.Show != nil {
			f.Show(n)
		}
	case "withdraw":
		var w struct{ Notice string }
		if json.Unmarshal(b, &w) == nil && f.Withdraw != nil {
			f.Withdraw(w.Notice)
		}
	case "waiting":
		var w Waiting
		if json.Unmarshal(b, &w) == nil && f.Waiting != nil {
			f.Waiting(w)
		}
	}
}

// Follow reads endpoint's pushes until the stream ends or ctx does.
func (o Owner) Follow(ctx context.Context, endpoint string, feed Feed) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", "http://owner"+session.OwnerPathPushNativeStream+"?endpoint="+url.QueryEscape(endpoint), nil)
	resp, err := o.client(0).Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode == 404 {
		return ErrUnknown
	}
	if resp.StatusCode != 200 {
		return fmt.Errorf("push stream: %s", resp.Status)
	}
	if feed.Up != nil {
		feed.Up()
	}
	alive := time.AfterFunc(silence, cancel)
	defer alive.Stop()
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		alive.Reset(silence)
		feed.line(sc.Bytes())
	}
	if err := sc.Err(); err != nil && ctx.Err() == nil {
		return err
	}
	return fmt.Errorf("push stream ended")
}

// Ping reports whether fyrd answers on the owner socket.
func (o Owner) Ping() bool {
	resp, err := o.client(3 * time.Second).Get("http://owner" + session.OwnerPathAuthStatus)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return true
}
