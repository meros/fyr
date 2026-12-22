package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
)

// V0.settle-request: settle_request shows the owner a Settle chip on a
// project that asks (the default), and settles the thread once it is idle on
// a project set to auto when its work is delivered (V0.delivered): merged
// work at once, an answer once the owner has read it. A new run clears the
// chip.
func TestSettleRequestAsksOrSettlesByProject(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	ws := filepath.Join(h.dir, "acme")
	os.MkdirAll(ws, 0o755)
	h.cmd("project.create", "", core.Args{"name": "acme", "folder": ws})
	r := h.cmd("thread.create", "", core.Args{"cwd": ws, "text": "x"})
	a := r.ThreadID
	h.wait(a, "done", state(core.Done))

	out, isErr := callAs(t, h.e, a, "settle_request", map[string]any{"why": "the fix is merged", "kind": "answered"})
	if isErr || !strings.Contains(out, "Settle chip") {
		t.Fatalf("ask: %v %q", isErr, out)
	}
	th, _ := h.e.Thread(a)
	if th.SettleAsk == nil || th.SettleAsk.Why != "the fix is merged" || th.Settle.At != nil {
		t.Fatalf("ask: %+v settled %v", th.SettleAsk, th.Settle.At)
	}
	// The owner's Settle takes the chip away.
	if r := h.cmd("thread.settle", a, nil); !r.OK {
		t.Fatalf("settle: %+v", r)
	}
	if th, _ := h.e.Thread(a); th.SettleAsk != nil || th.Settle.At == nil {
		t.Fatalf("after settle: %+v", th.SettleAsk)
	}

	// Auto: a new thread in the project settles by itself.
	p := projectOf(h.e, a)
	if up := h.e.Command(api.Cmd{CommandID: "u1", Action: "project.update", Args: core.Args{"id": p.ID, "agentSettle": "auto"}}); !up.OK {
		t.Fatalf("%+v", up)
	}
	if up := h.e.Command(api.Cmd{CommandID: "u2", Action: "project.update", Args: core.Args{"id": p.ID, "agentSettle": "sometimes"}}); up.OK {
		t.Fatal("a bad agentSettle was taken")
	}
	// V0.delivered: an answer settles by itself too, once the owner has
	// read it; a word that names no delivery still gets the chip.
	q := h.cmd("thread.create", "", core.Args{"cwd": ws, "text": "q"}).ThreadID
	h.wait(q, "done", state(core.Done))
	out, isErr = callAs(t, h.e, q, "settle_request", map[string]any{"why": "question answered", "kind": "answered"})
	if isErr || !strings.Contains(out, "after the owner has read your reply") {
		t.Fatalf("auto, answered: %v %q", isErr, out)
	}
	if th, _ := h.e.Thread(q); th.Settle.At != nil {
		t.Fatalf("auto, answered: settled unread")
	}
	if r := h.cmd("thread.markSeen", q, nil); !r.OK {
		t.Fatalf("seen: %+v", r)
	}
	h.wait(q, "settled once read", func(th core.Thread, _ core.Attention) bool { return th.Settle.At != nil })
	// V0.delivery-row: the thread's JSON carries what it delivered, for
	// its settled row.
	if ds := h.e.ThreadsByID([]string{q}, true); len(ds) != 1 || ds[0].Settle == nil || ds[0].Settle.Delivery == nil || ds[0].Settle.Delivery.Kind != core.DeliveredAnswered || ds[0].Settle.Why != "question answered" {
		t.Fatalf("settled DTO: %+v", ds)
	} else if js, _ := json.Marshal(ds[0]); !strings.Contains(string(js), `"settle":{"delivery":{"kind":"answered"},"why":"question answered"}`) {
		t.Fatalf("settled JSON: %s", js)
	}
	n := h.cmd("thread.create", "", core.Args{"cwd": ws, "text": "n"}).ThreadID
	h.wait(n, "done", state(core.Done))
	if out, isErr = callAs(t, h.e, n, "settle_request", map[string]any{"why": "done"}); isErr || !strings.Contains(out, "Settle chip") {
		t.Fatalf("auto, no kind: %v %q", isErr, out)
	}

	b := h.cmd("thread.create", "", core.Args{"cwd": ws, "text": "y"}).ThreadID
	h.wait(b, "done", state(core.Done))
	for _, step := range []map[string]any{{"key": "code:fix", "kind": "code", "title": "Fix", "branch": "fix"}, {"change": "code:fix", "phase": "landed"}} {
		tool := "change_open"
		if step["phase"] != nil {
			tool = "change_update"
		}
		if out, isErr := callAs(t, h.e, b, tool, step); isErr {
			t.Fatalf("%s: %q", tool, out)
		}
	}
	out, isErr = callAs(t, h.e, b, "settle_request", map[string]any{"why": "done", "kind": "merged"})
	if isErr || !strings.Contains(out, "settles once") {
		t.Fatalf("auto: %v %q", isErr, out)
	}
	h.wait(b, "settled", func(th core.Thread, _ core.Attention) bool { return th.Settle.At != nil })
	if th, _ := h.e.Thread(b); th.SettleAsk != nil {
		t.Fatalf("auto left a chip: %+v", th.SettleAsk)
	}
}
