package front

// Quick entry (decision 0057): the native apps' small window that starts a
// thread. The front lists the projects of the hosts it follows and sends
// thread.create to the project's host, which chooses the project's own provider
// and model.

import (
	"cmp"
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/meros/fyr/internal/access"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/principal"
	"github.com/meros/fyr/internal/session"
)

const (
	// maxQuickBody bounds the text and its images, base64 included.
	maxQuickBody   = 25 << 20
	maxQuickImages = 4
)

// quickProject is a project the window can pick. Last marks the one used last.
type quickProject struct {
	Ref    string `json:"ref"`
	Name   string `json:"name"`
	Host   string `json:"host"`
	Online bool   `json:"online"`
	Last   bool   `json:"last,omitempty"`

	used time.Time
}

type quickBody struct {
	Endpoint, Project, Text, CommandID string
	Images                             []core.Image
}

// quickReply is a press's answer with the thread it made.
type quickReply struct {
	pressReply
	Ref string `json:"ref,omitempty"`
}

func (f *Front) quickRoutes(mux *http.ServeMux) {
	np, ok := f.opt.Push.(NativePusher)
	if !ok {
		return
	}
	mux.HandleFunc("GET "+session.OwnerPathQuickProjects, func(w http.ResponseWriter, r *http.Request) {
		api.WriteJSON(w, 200, f.quickProjects())
	})
	mux.HandleFunc("POST "+session.OwnerPathQuickThread, api.Handle(maxQuickBody, api.ShapeFail,
		func(r *http.Request, b quickBody) (quickReply, error) {
			// The thread starts though the app that asked stops waiting.
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 2*hostCallTimeout)
			defer cancel()
			return f.quickThread(ctx, np, b)
		}))
}

// quickProjects are the projects of every host, the one used last first.
func (f *Front) quickProjects() []quickProject {
	out := []quickProject{}
	f.mu.Lock()
	for _, l := range f.all() {
		host := f.idOfLocked(l)
		if host == "" {
			continue // no ref names it
		}
		for _, p := range l.projects {
			id, _ := p["id"].(string)
			name, _ := p["name"].(string)
			if id == "" {
				continue
			}
			s, _ := p["lastUsed"].(string)
			used, _ := time.Parse(time.RFC3339Nano, s)
			out = append(out, quickProject{Ref: threadRef(host, id), Name: name, Host: l.name(), Online: l.online, used: used})
		}
	}
	f.mu.Unlock()
	slices.SortStableFunc(out, func(a, b quickProject) int {
		return cmp.Or(b.used.Compare(a.used), strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), strings.Compare(a.Ref, b.Ref))
	})
	if len(out) > 0 && !out[0].used.IsZero() {
		out[0].Last = true
	}
	return out
}

// quickThread starts a thread in b's project. The host keeps the commandId's
// receipt, so the same request again gives the same thread.
func (f *Front) quickThread(ctx context.Context, np NativePusher, b quickBody) (quickReply, error) {
	bad := func(s string) (quickReply, error) {
		return quickReply{}, api.WithStatus(http.StatusBadRequest, errors.New(s))
	}
	said := func(code, word string) (quickReply, error) { return quickReply{pressReply: saidOf(code, word)}, nil }
	if _, ok := np.NativeSub(b.Endpoint); !ok {
		return quickReply{}, api.WithStatus(http.StatusNotFound, errors.New("no such native device"))
	}
	text := strings.TrimSpace(b.Text)
	hostID, id, ok := strings.Cut(b.Project, "/")
	switch {
	case b.CommandID == "":
		return bad("commandId is required")
	case !ok || hostID == "" || id == "":
		return bad("project must be a ref of GET /quick/projects")
	case text == "" && len(b.Images) == 0:
		return bad("text is required")
	case len(b.Images) > maxQuickImages:
		return bad("at most 4 images")
	}
	images := make([]any, 0, len(b.Images))
	for _, im := range b.Images {
		if !strings.HasPrefix(im.MediaType, "image/") || im.Data == "" {
			return bad("an image is {mediaType: \"image/…\", data: <base64>}")
		}
		images = append(images, map[string]any{"mediaType": im.MediaType, "data": im.Data})
	}
	l := f.byID(hostID)
	if l == nil {
		return said(codeChanged, "That project is no longer here. Pick another")
	}
	f.mu.Lock()
	online, name := l.online, l.name()
	known := slices.ContainsFunc(l.projects, func(p map[string]any) bool { return p["id"] == id })
	f.mu.Unlock()
	if online && !known {
		return said(codeChanged, "That project is no longer here. Pick another")
	}
	actor, signedIn := f.nativePrincipal(b.Endpoint)
	class := access.Kind("thread.create")
	switch {
	case !signedIn:
		return said(codeLocked, "This app is not signed in. Open Fyr to sign in")
	case actor.Access == principal.AccessRead && !class.Allows():
		return said(codeLocked, "This device is read-only. Open Fyr to unlock it")
	case !online:
		return said(codeOffline, name+" is offline. Nothing was sent")
	}
	if actor.Access == principal.AccessUnlocked {
		f.opt.Auth.AuditWrite(actor.ID, "thread.create in quick entry")
	}
	args := core.Args{"projectId": id, "text": text, "pick": true}
	if len(images) > 0 {
		args["images"] = images
	}
	f.opt.Logf("front: thread.create via quick entry by %s on %s", actor.ID, name)
	r, err := f.threadCommand(ctx, l, actor, api.Cmd{CommandID: b.CommandID, Action: "thread.create", Args: args})
	switch {
	case err != nil:
		f.opt.Logf("front: quick entry %s: %v", b.CommandID, err)
		return said(codeUnsure, "No answer from "+name+". Send again or open Fyr")
	case r.Locked:
		return said(codeLocked, "This device is read-only. Open Fyr to unlock it")
	case !r.OK:
		return said(codeChanged, cmp.Or(shortLine(r.Error), name+" refused it. Open Fyr"))
	}
	return quickReply{saidOf(codeDone, "Started"), threadRef(hostID, r.ThreadID)}, nil
}
