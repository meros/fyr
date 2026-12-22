package engine

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

// V0.quota-account-out: one thread's quota stop with a reset time marks its
// account out until that reset. Every thread on the account reads the same
// reset, the owner's message to a thread on it is kept for the reset instead
// of starting a run the provider refuses, and the threads that wait on it
// share one account key, which the bulk Hand over reads.
func TestQuotaStopMarksTheAccountOut(t *testing.T) {
	t.Parallel()
	e, _, now := bare(t)
	start := *now
	sent := make(chan core.Effect, 32)
	e.Agents = fakeAgents(func(id string, ef core.Effect) error {
		if ef.Kind == core.EffectSend {
			ef.ID = id // the thread, for the test
			sent <- ef
		}
		return nil
	})
	// Two profiles on one login are one account; claude is another.
	e.AccountOf = func(profile string) string {
		if profile == "agy" || profile == "agy-pro" {
			return "agy:host-a"
		}
		return profile
	}
	e.ProfileExists = func(string) bool { return true }
	guardDeps(t, e) // AccountOf is never called under e.mu
	mk := func(profile string) string {
		t.Helper()
		r := e.Command(api.Cmd{CommandID: NewID("c"), Action: "thread.create", Args: core.Args{"cwd": t.TempDir(), "text": "go", "profile": profile}})
		if !r.OK {
			t.Fatalf("create: %+v", r)
		}
		return r.ThreadID
	}
	stop := func(id, notice string) {
		t.Helper()
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunStarted, Thread: id}); err != nil {
			t.Fatal(err)
		}
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunEnded, Thread: id, Args: core.RunEndedArgs{
			Failure: &core.Failure{Class: core.ClassQuota, Message: notice}, Data: map[string]any{},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	idle := func(id string) {
		t.Helper()
		e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunStarted, Thread: id})
		if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunEnded, Thread: id, Args: core.RunEndedArgs{Data: map[string]any{}}}); err != nil {
			t.Fatal(err)
		}
	}
	dto := func(id string) api.Thread {
		t.Helper()
		ds := e.ThreadsByID([]string{id}, false)
		if len(ds) != 1 {
			t.Fatalf("no dto for %s", id)
		}
		return ds[0]
	}
	a, b, d, c := mk("agy"), mk("agy-pro"), mk("agy"), mk("claude")
	idle(b)
	idle(c)
	for range 4 { // the creates' own messages
		select {
		case <-sent:
		case <-time.After(2 * time.Second):
			t.Fatal("a create sent nothing")
		}
	}

	// (1) The first stop names 28 minutes; a later one on the same account
	// names 12. Both threads read the account's reset, the later one.
	stop(a, "⚠ Individual quota reached. Resets in 28m.")
	setClock(now, start.Add(time.Minute))
	stop(d, "⚠ Individual quota reached. Resets in 12m.")
	ra, rd := dto(a).Attention, dto(d).Attention
	if ra.State != core.Waiting || !strings.HasPrefix(ra.Reason, "Out of quota until ") {
		t.Fatalf("a: %+v", ra)
	}
	if rd.Reason != ra.Reason {
		t.Fatalf("one account, two reasons: a %q, d %q", ra.Reason, rd.Reason)
	}
	reset := start.Add(28 * time.Minute)
	if th, _ := e.Thread(b); th.QuotaOut == nil || !th.QuotaOut.Until.Equal(reset) {
		t.Fatalf("b on the same account is not marked out: %+v", th.QuotaOut)
	}
	if th, _ := e.Thread(c); th.QuotaOut != nil {
		t.Fatalf("c on another account is marked out: %+v", th.QuotaOut)
	}

	// (2) The owner's message to b, idle on the out account, starts no run:
	// it is kept, the row says why, and Hand over stays offered.
	setClock(now, start.Add(15*time.Minute))
	if r := e.Command(api.Cmd{CommandID: NewID("c"), Action: "thread.send", ThreadID: b, Args: core.Args{"text": "please go on with the fix"}}); !r.OK {
		t.Fatalf("send: %+v", r)
	}
	select {
	case ef := <-sent:
		t.Fatalf("a run started on an out account: %+v", ef)
	case <-time.After(100 * time.Millisecond):
	}
	db := dto(b)
	if th := db.Thread; len(th.Held) != 1 || th.Held[0].Text != "please go on with the fix" || th.Starting != nil {
		t.Fatalf("message not kept: held %+v starting %v", th.Held, th.Starting)
	}
	if db.Attention.State != core.Waiting || !strings.Contains(db.Attention.Reason, "Out of quota until") || !strings.Contains(db.Attention.Reason, "message") {
		t.Fatalf("b's row: %+v", db.Attention)
	}
	if why := db.Unavailable["thread.handover"]; why != "" {
		t.Fatalf("hand over is off while the message waits: %s", why)
	}

	// (3) a, b and d wait on one account and share its key; c does not.
	key := dto(a).QuotaAccount
	if key == "" || dto(b).QuotaAccount != key || dto(d).QuotaAccount != key || dto(c).QuotaAccount != "" {
		t.Fatalf("account keys: a %q b %q d %q c %q", key, dto(b).QuotaAccount, dto(d).QuotaAccount, dto(c).QuotaAccount)
	}

	if got := e.QuotaWaiters(key); !slices.Equal(got, sortedIDs(a, b, d)) {
		t.Fatalf("waiters %v", got)
	}

	// One press moves a set of threads to one provider, each with its own
	// thread.handover; a thread already on it stays.
	r := e.Command(api.Cmd{CommandID: NewID("c"), Action: hostkinds.KindThreadsHandover, Args: core.Args{"profile": "claude", "threads": []any{
		map[string]any{"id": a}, map[string]any{"id": d, "model": "opus"}, map[string]any{"id": c},
	}}})
	res, _ := r.Result.(MoveResult)
	if !r.OK || !slices.Equal(res.Moved, []string{a, d}) || res.Skipped[c] == "" {
		t.Fatalf("bulk handover: %+v %+v", r, res)
	}
	for _, id := range []string{a, d} {
		if th, _ := e.Thread(id); th.Handover == nil || th.Handover.To != "claude" {
			t.Fatalf("%s not handing over: %+v", id, th.Handover)
		}
	}
	if th, _ := e.Thread(d); th.Handover.Model != "opus" {
		t.Fatalf("d's model %q", th.Handover.Model)
	}

	// (4) Past the reset, the kept message goes to the agent as written.
	setClock(now, reset.Add(time.Minute))
	e.Tick()
	select {
	case ef := <-sent:
		for ef.ID != b {
			ef = <-sent
		}
		if ef.AsSend().Text != "please go on with the fix" {
			t.Fatalf("released text %q", ef.AsSend().Text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the kept message was not sent at the reset")
	}
	if th, _ := e.Thread(b); len(th.Held) != 0 || th.QuotaOut != nil {
		t.Fatalf("after the release: held %+v out %+v", th.Held, th.QuotaOut)
	}
}

// V0.quota-account-out (3): a thread that hands over to another provider
// leaves the account's wait, and the message it kept goes to the new agent.
func TestHandoverReleasesTheKeptMessage(t *testing.T) {
	t.Parallel()
	e, _, now := bare(t)
	sent := make(chan core.Effect, 32)
	e.Agents = fakeAgents(func(id string, ef core.Effect) error {
		if ef.Kind == core.EffectSend {
			sent <- ef
		}
		return nil
	})
	e.ProfileExists = func(string) bool { return true }
	r := e.Command(api.Cmd{CommandID: NewID("c"), Action: "thread.create", Args: core.Args{"cwd": t.TempDir(), "text": "go", "profile": "agy"}})
	id := r.ThreadID
	e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunStarted, Thread: id})
	e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunEnded, Thread: id, Args: core.RunEndedArgs{
		Failure: &core.Failure{Class: core.ClassQuota, Message: "Individual quota reached. Resets in 1h."}, Data: map[string]any{},
	}})
	select {
	case <-sent: // the create's own message
	case <-time.After(2 * time.Second):
		t.Fatal("the create sent nothing")
	}
	setClock(now, now.Add(time.Minute))
	if r := e.Command(api.Cmd{CommandID: NewID("c"), Action: "thread.send", ThreadID: id, Args: core.Args{"text": "keep this"}}); !r.OK {
		t.Fatalf("send: %+v", r)
	}
	if th, _ := e.Thread(id); len(th.Held) != 1 {
		t.Fatalf("not kept: %+v", th.Held)
	}
	if r := e.Command(api.Cmd{CommandID: NewID("c"), Action: "thread.handover", ThreadID: id, Args: core.Args{"profile": "claude"}}); !r.OK {
		t.Fatalf("handover: %+v", r)
	}
	if _, err := e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindHandoverDone, Thread: id, Args: core.HandoverDoneArgs{Profile: "claude", Data: map[string]any{}}}); err != nil {
		t.Fatal(err)
	}
	select {
	case ef := <-sent:
		if ef.AsSend().Text != "keep this" {
			t.Fatalf("sent %q", ef.AsSend().Text)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the kept message did not reach the new agent")
	}
	if th, _ := e.Thread(id); len(th.Held) != 0 || th.QuotaOut != nil || th.Profile != "claude" {
		t.Fatalf("after handover: held %+v out %+v profile %s", th.Held, th.QuotaOut, th.Profile)
	}
}

func sortedIDs(ids ...string) []string {
	slices.Sort(ids)
	return ids
}
