package front

// The native apps on the owner socket (decisions 0037 and 0057): a device
// registers, listens, and sends back which action of a notification was
// pressed. The front checks each press: the shell holds no rule.
//
// The owner socket is open to every process of the owner's user (0028 (6)), so
// this is not a gate against one. The read-only switch still holds: the app acts
// as the client its window is signed in as, and is refused where that is.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/push"
	"github.com/meros/fyr/internal/session"
)

// NativePusher is the part of a Pusher that serves native devices
// (*push.Pusher implements it).
type NativePusher interface {
	NewNative(user, endpoint, device string, offers int, quiet bool) (string, error)
	Listen(endpoint string) (<-chan []byte, func())
	NativeSub(endpoint string) (push.Subscription, bool)
	WantsOffers(user string) bool
	Withdraw(notice, ref, why string)
}

// nativeRoutes serve the native apps on the owner socket: POST /push/native
// stores the app as a device, keeping the endpoint it already holds; GET
// /push/native/stream?endpoint= sends its lines as JSON, one each, an empty line
// every 30 s to show the link lives; POST /push/native/act is a press.
func (f *Front) nativeRoutes(mux *http.ServeMux) {
	np, ok := f.opt.Push.(NativePusher)
	if !ok {
		return
	}
	mux.HandleFunc("POST "+session.OwnerPathPushNative, api.Handle(httpguard.SmallBody, api.ShapeFail,
		func(r *http.Request, b struct {
			Endpoint, Device string
			Offers           int
			// Quiet: notifications are off in the app; it keeps its list and quick entry.
			Quiet bool
			// Cookie is the app's window's session cookie: the app is the client
			// its window signed in as.
			Cookie string
		}) (map[string]any, error) {
			ep, err := np.NewNative(core.Owner, b.Endpoint, nameOr(b.Device, "Fyr.app"), b.Offers, b.Quiet)
			if err != nil {
				return nil, err // 500
			}
			if f.opt.Auth != nil {
				if d, ok := f.opt.Auth.Lookup(b.Cookie); ok && !d.Pending {
					f.notes.tieSub(d.Client(), ep)
				}
			}
			_, signedIn := f.nativePrincipal(ep)
			return map[string]any{"ok": true, "endpoint": ep, "signedIn": signedIn, "quiet": b.Quiet}, nil
		}))
	mux.HandleFunc("GET "+session.OwnerPathPushNativeStream, func(w http.ResponseWriter, r *http.Request) {
		ep := r.URL.Query().Get("endpoint")
		if _, ok := np.NativeSub(ep); !ok {
			api.Fail(w, http.StatusNotFound, "no such native device")
			return
		}
		f.nativeStream(w, r, np, ep)
	})
	mux.HandleFunc("POST "+session.OwnerPathPushNativeAct, api.Handle(4*maxReplyBytes, api.ShapeFail,
		func(r *http.Request, b actBody) (pressReply, error) {
			// The press goes on when the app that sent it stops waiting.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*hostCallTimeout)
			defer cancel()
			return f.act(ctx, np, b)
		}))
}

func (f *Front) nativeStream(w http.ResponseWriter, r *http.Request, np NativePusher, ep string) {
	fl, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.WriteHeader(200)
	flush := func() {
		if fl != nil {
			fl.Flush()
		}
	}
	flush()
	ch, stop := np.Listen(ep)
	defer stop()
	poked, unlisten := f.wait.listen()
	defer unlisten()
	tick := time.NewTicker(30 * time.Second)
	defer tick.Stop()
	var last []byte
	var due <-chan time.Time // set while a new list waits out waitingGap
	waiting := func() {
		sub, ok := np.NativeSub(ep)
		if !ok || sub.Offers < 1 {
			return
		}
		if b := f.waitingLine(sub.Hidden, time.Now()); !bytes.Equal(b, last) {
			last = b
			w.Write(append(b, '\n'))
		}
	}
	waiting()
	flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case b, ok := <-ch:
			if !ok {
				return // another listener took over, or the device was removed
			}
			w.Write(append(b, '\n'))
		case <-poked:
			if due == nil {
				due = time.After(waitingGap)
			}
			continue
		case <-due:
			due = nil
			waiting()
		case <-tick.C:
			waiting() // quiet hours end with the clock
			w.Write([]byte("\n"))
		}
		flush()
	}
}

// actBody is a press; pressReply its answer: Word is the line the app shows.
type actBody struct{ Endpoint, Notice, Action, Text, CommandID string }

type pressReply struct {
	OK   bool   `json:"ok"`
	Code string `json:"code"`
	Word string `json:"word"`
}

func saidOf(code, word string) pressReply {
	return pressReply{OK: code == codeDone, Code: code, Word: word}
}

// act runs one press. In order: the offer still stands, the app's client may do
// it, the host can be reached; then the press is kept and sent, and the host has
// the last word.
func (f *Front) act(ctx context.Context, np NativePusher, b actBody) (pressReply, error) {
	if _, ok := np.NativeSub(b.Endpoint); !ok {
		return pressReply{}, api.WithStatus(http.StatusNotFound, errors.New("no such native device"))
	}
	if b.CommandID == "" {
		return pressReply{}, api.WithStatus(http.StatusBadRequest, errors.New("commandId is required"))
	}
	n, ok := f.notes.book.get(b.Notice)
	if !ok {
		return saidOf(codeChanged, "This notification is too old. Open Fyr"), nil
	}
	if b.Action == actOpen {
		return saidOf(codeDone, ""), nil // the app opens the thread itself
	}
	if !n.offers(b.Action) {
		return pressReply{}, api.WithStatus(http.StatusBadRequest, errors.New("this notification did not offer "+b.Action))
	}
	text := strings.TrimSpace(b.Text)
	if b.Action != actReply {
		text = ""
	} else if text == "" || len(text) > maxReplyBytes {
		return pressReply{}, api.WithStatus(http.StatusBadRequest, errors.New("text must be 1 to 8192 bytes"))
	}
	again := n.Try != nil && n.Try.Action == b.Action && n.Try.Text == text
	if n.Closed != nil && (!again || n.Closed.Code == codeDone) {
		if n.Closed.Code == codeDone && !again { // another press of this notification went through
			return saidOf(codeHandled, n.Closed.Word), nil
		}
		return saidOf(n.Closed.Code, n.Closed.Word), nil
	}

	l := f.byID(n.HostID)
	if l == nil {
		l = (notifyView{f}).named(n.Host)
	}
	if l == nil {
		return saidOf(codeOffline, "Fyr no longer follows "+n.Host), nil
	}
	now := time.Now()
	f.mu.Lock()
	online, atHead, name := l.online, l.answersAtHead(), l.name()
	d, unread := l.raw[n.Thread], l.unread[n.Thread]
	f.mu.Unlock()
	if !again && online && !unread { // of one sent already, only the host knows
		if code, word, over := f.overNow(n, d, atHead); over {
			f.notes.book.close(n.ID, code, word, now)
			return saidOf(code, word), nil
		}
	}

	p := pressOf(n, b.Action, text, atHead, now)
	class := access.Kind(p.kind)
	actor, signedIn := f.nativePrincipal(b.Endpoint)
	switch {
	case !signedIn:
		return saidOf(codeLocked, "This app is not signed in. Open Fyr to sign in"), nil
	case actor.Access == principal.AccessRead && !class.Allows(), actor.Access == principal.AccessUnlocked && !class.AllowsUnlocked():
		return saidOf(codeLocked, "This device is read-only. Open Fyr to unlock it"), nil
	}
	if !online {
		return saidOf(codeOffline, name+" is offline. Nothing was sent"), nil
	}

	t := f.notes.book.tried(n.ID, noticeTry{Action: b.Action, Text: text, Command: b.CommandID, Args: p.args, Word: p.word}, now)
	if actor.Access == principal.AccessUnlocked && class.IsWrite() {
		f.opt.Auth.AuditWrite(actor.ID, p.kind+" on a notification")
	}
	f.opt.Logf("front: %s via notification by %s: thread %s on %s", p.kind, actor.ID, n.Thread, name)
	r, err := f.threadCommand(ctx, l, actor, api.Cmd{CommandID: t.Command, Action: p.kind, ThreadID: n.Thread, Args: t.Args, Origin: core.OriginNotification})
	switch {
	case err != nil:
		f.opt.Logf("front: notification press %s: %v", t.Command, err)
		return saidOf(codeUnsure, "No answer from "+name+". Press again or open Fyr"), nil
	case r.OK:
		f.notes.book.close(n.ID, codeDone, t.Word, time.Now())
		return saidOf(codeDone, t.Word), nil
	}
	f.notes.book.forgetTry(n.ID, t.Command, time.Now())
	if r.Locked {
		return saidOf(codeLocked, "This device is read-only. Open Fyr to unlock it"), nil
	}
	return f.refusedPress(ctx, l, n, atHead, r.Error), nil
}

// overNow is notice.over for the front's copy of the thread.
func (f *Front) overNow(n notice, d *threadDoc, atHead bool) (code, word string, is bool) {
	if d == nil {
		return n.over(nil, atHead)
	}
	var t api.Thread
	if json.Unmarshal(d.b, &t) != nil || t.Thread == nil {
		return "", "", false // the host decides
	}
	return n.over(&t, atHead)
}

// refusedPress says why the host refused: it reads the thread from the host, as
// the front's copy may be from before what made it refuse.
func (f *Front) refusedPress(ctx context.Context, l *link, n notice, atHead bool, why string) pressReply {
	var raw json.RawMessage
	if f.get(ctx, l, "/api/threads/"+url.PathEscape(n.Thread), &raw) == nil {
		if _, d := newThreadDoc(raw); d != nil {
			if code, word, over := f.overNow(n, d, atHead); over {
				if now, ok := f.notes.book.get(n.ID); ok && now.Closed != nil && now.Closed.Code == code {
					word = now.Closed.Word // the stream was first, and may know the answer
				}
				f.notes.book.close(n.ID, code, word, time.Now())
				return saidOf(code, word)
			}
		}
	}
	if why = shortLine(why); why == "" {
		why = "Fyr refused it. Open the thread"
	}
	return saidOf(codeChanged, why)
}

type commandReply struct {
	OK       bool   `json:"ok"`
	ThreadID string `json:"threadId"`
	Error    string `json:"error"`
	Locked   bool   `json:"locked"`
}

// threadCommand sends one owner command to a host. An error means that nobody
// knows whether the host ran it.
func (f *Front) threadCommand(ctx context.Context, l *link, actor principal.Principal, c api.Cmd) (commandReply, error) {
	var out commandReply
	body, err := json.Marshal(c)
	if err != nil {
		return out, err
	}
	ctx, cancel := context.WithTimeout(ctx, hostCallTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "POST", l.base.String()+"/api/command", bytes.NewReader(body))
	if err != nil {
		return out, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := f.doHost(l, req, actor, "")
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return out, errors.New(resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&out); err != nil {
		return out, err
	}
	out.OK = resp.StatusCode == http.StatusOK && out.Error == ""
	return out, nil
}

// nativePrincipal is who a native device acts as: the client its window signed
// in as (POST /push/native's cookie), by a session of it that is unlocked, else
// any. ok is false when it has none: it may write nothing.
func (f *Front) nativePrincipal(endpoint string) (p principal.Principal, ok bool) {
	if f.opt.Auth == nil {
		return noSignIn, true
	}
	client := f.notes.subClient(endpoint)
	if client == "" {
		return principal.Principal{}, false
	}
	for _, d := range f.opt.Auth.Signed() {
		if d.Client() != client {
			continue
		}
		if q := f.devicePrincipal(&d); !ok || q.Access == principal.AccessUnlocked {
			p, ok = q, true
		}
	}
	return p, ok
}
