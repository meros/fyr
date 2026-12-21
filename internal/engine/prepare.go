package engine

import (
	"context"
	"errors"
	"maps"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

// prepare is what submit does for one kind before the kind's record takes
// it: a check only the host can make (a project, a profile, an attachment),
// args only the host can fill in, or a run that is the command's whole reply
// (a thread started first). done: r is the command's reply and nothing else
// runs. a is in's map args ({} for typed args).
type prepare func(e *Engine, in *core.Input, a core.Args) (r api.Reply, done bool)

// prepares are the kinds that need one, by name.
var prepares = map[string]prepare{}

// hostRun declares a host command whose run is its whole reply and that
// keeps its own receipt: it changes no record, and its reply does not wait
// in await.
func hostRun(name string, from []string, run func(e *Engine, in core.Input, a core.Args) api.Reply) {
	core.RegisterKind(&core.InputKind{Name: name, On: core.RecHost, From: from,
		Reduce: func(core.Rec, core.Input, time.Time) (core.Result, error) { return core.Result{}, nil }})
	prepares[name] = func(e *Engine, in *core.Input, a core.Args) (api.Reply, bool) { return run(e, *in, a), true }
}

func init() {
	// V0.quota-account-out: one press, a thread.handover each.
	hostRun(hostkinds.KindThreadsHandover, []string{core.ByOwner}, func(e *Engine, in core.Input, a core.Args) api.Reply {
		return e.threadsHandover(in, a)
	})
	// V0.208: the host's mark setup run; the thread first.
	hostRun(hostkinds.KindHostSetupRun, []string{core.ByOwner, core.ByObserved}, func(e *Engine, in core.Input, _ core.Args) api.Reply {
		return e.startHostSetup(in.CmdID)
	})

	// V0.116: the project's setup run, the thread first; the owner asked
	// (V0.linked-values-sync).
	prepares[core.KindProjectSetupRun] = func(e *Engine, in *core.Input, a core.Args) (api.Reply, bool) {
		return e.startSetup(a.Str("id"), in.Source, in.CmdID, true), true
	}
	// V0.project-playbook: a thread, no record.
	prepares[core.KindProjectPlaybookRun] = func(e *Engine, in *core.Input, a core.Args) (api.Reply, bool) {
		return e.startPlaybookRun(a.Str("id"), in.CmdID), true
	}
	// V0.linked-values-sync: the picture first.
	prepares[core.KindProjectSharedImage] = func(e *Engine, _ *core.Input, a core.Args) (api.Reply, bool) {
		r, ok := e.storeSharedImage(a)
		return r, !ok
	}

	prepares["thread.setProject"] = func(e *Engine, _ *core.Input, a core.Args) (api.Reply, bool) {
		id := a.Str("projectId")
		if id == "" {
			return api.Reply{}, false
		}
		e.mu.Lock()
		ok := e.projects[id] != nil
		e.mu.Unlock()
		if !ok {
			return api.Reply{Error: "no project " + id, Status: 400}, true
		}
		return api.Reply{}, false
	}
	prepares["thread.handover"] = checkHandoverProfile
	prepares[core.KindAutoFallback] = checkHandoverProfile
	prepares[core.KindWakeOnQuota] = resolveWakeOnQuota
	prepares["thread.create"] = checkAttachments
	prepares["thread.send"] = checkAttachments
}

// checkHandoverProfile: the profile a handover goes to exists, and the
// thread's project may use it (decision 0046, V0.provider-policy:
// server-side isolation).
func checkHandoverProfile(e *Engine, in *core.Input, a core.Args) (api.Reply, bool) {
	profileID := a.Str("profile")
	if af, ok := in.Args.(core.AutoFallbackArgs); ok && af.Profile != "" {
		profileID = af.Profile
	}
	if e.ProfileExists != nil && profileID != "" && !e.ProfileExists(profileID) {
		return api.Reply{Error: "no profile " + profileID, Status: 400}, true
	}
	if profileID != "" {
		if errMsg := e.checkProviderAllowed(profileID, e.projectForThread(in.Thread)); errMsg != "" {
			return api.Reply{Error: errMsg, Status: 403}, true
		}
	}
	return api.Reply{}, false
}

// resolveWakeOnQuota fills in the provider, the window and the time it
// resets, and the wake's id.
func resolveWakeOnQuota(e *Engine, in *core.Input, a core.Args) (api.Reply, bool) {
	prov, win, at, err := e.resolveQuotaReset(context.Background(), in.Thread, a.Str("provider"), a.Str("window"))
	if err != nil {
		status := 409
		if errors.Is(err, core.ErrBadArgs) {
			status = 400
		}
		return api.Reply{Error: err.Error(), Status: status}, true
	}
	args := maps.Clone(a)
	args["provider"] = prov
	args["window"] = win
	args["at"] = at.UTC().Format(time.RFC3339)
	if args.Str("id") == "" {
		args["id"] = NewID("w_")
	}
	in.Args = args
	return api.Reply{}, false
}

// checkAttachments: every attachment a message names is stored.
func checkAttachments(e *Engine, _ *core.Input, a core.Args) (api.Reply, bool) {
	for _, id := range core.AttachmentIDs(a) {
		if e.AttachmentExists == nil || !e.AttachmentExists(id) {
			return api.Reply{Error: "unknown attachment " + id, Status: 400}, true
		}
	}
	return api.Reply{}, false
}
