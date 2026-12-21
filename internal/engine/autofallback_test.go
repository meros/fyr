package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
)

// autoFallbackEnv sets up an engine with configurable profiles, accounts,
// quotas, and a project with ProviderPolicy for Decision 0046 §5 tests.
type autoFallbackEnv struct {
	t        *testing.T
	e        *Engine
	now      *time.Time
	projDir  string
	projID   string
	mu       sync.Mutex
	moves    []core.Effect
	profiles []provider.Profile
	accounts map[string]string
	quotas   []quota.Status
}

func newAutoFallbackEnv(t *testing.T, policy core.ProviderPolicy, profiles []provider.Profile, accounts map[string]string) *autoFallbackEnv {
	t.Helper()
	e, _, now := bare(t)
	env := &autoFallbackEnv{
		t:        t,
		e:        e,
		now:      now,
		projDir:  t.TempDir(),
		profiles: profiles,
		accounts: accounts,
	}
	e.Agents = fakeAgents(func(id string, ef core.Effect) error {
		if ef.Kind == core.EffectHandover {
			ef.ID = id // carry thread id for inspection
			env.mu.Lock()
			env.moves = append(env.moves, ef)
			env.mu.Unlock()
		}
		return nil
	})
	e.ProfileList = func() []provider.Profile { return env.profiles }
	e.ProfileExists = func(id string) bool {
		for _, p := range env.profiles {
			if p.ID == id {
				return true
			}
		}
		return false
	}
	e.AccountOf = func(id string) string {
		if a := env.accounts[id]; a != "" {
			return a
		}
		return id
	}
	e.QuotaSnapshot = func() []quota.Status { return env.quotas }
	guardDeps(t, e)

	r := e.Command(api.Cmd{
		CommandID: NewID("c"),
		Action:    "project.create",
		Args:      core.Args{"name": "Acme", "folder": env.projDir},
	})
	if !r.OK {
		t.Fatalf("project.create: %+v", r)
	}
	pid := r.Result.(map[string]any)["id"].(string)
	env.projID = pid
	raw, _ := json.Marshal(policy)
	var polMap map[string]any
	_ = json.Unmarshal(raw, &polMap)
	if r := e.Command(api.Cmd{
		CommandID: NewID("c"),
		Action:    "project.update",
		Args:      core.Args{"id": pid, "providers": polMap},
	}); !r.OK {
		t.Fatalf("project.update: %+v", r)
	}
	return env
}

func (env *autoFallbackEnv) createThread(profile string) string {
	env.t.Helper()
	r := env.e.Command(api.Cmd{
		CommandID: NewID("c"),
		Action:    "thread.create",
		Args:      core.Args{"cwd": env.projDir, "projectId": env.projID, "text": "start", "profile": profile},
	})
	if !r.OK {
		env.t.Fatalf("thread.create(%s): %+v", profile, r)
	}
	return r.ThreadID
}

func (env *autoFallbackEnv) runQuotaStop(id, notice string) {
	env.t.Helper()
	if _, err := env.e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunStarted, Thread: id}); err != nil {
		env.t.Fatal(err)
	}
	if _, err := env.e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunEnded, Thread: id, Args: core.RunEndedArgs{
		Failure: &core.Failure{Class: core.ClassQuota, Message: notice}, Data: map[string]any{},
	}}); err != nil {
		env.t.Fatal(err)
	}
}

func (env *autoFallbackEnv) runOK(id string) {
	env.t.Helper()
	if _, err := env.e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunStarted, Thread: id}); err != nil {
		env.t.Fatal(err)
	}
	if _, err := env.e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunEnded, Thread: id, Args: core.RunEndedArgs{Data: map[string]any{}}}); err != nil {
		env.t.Fatal(err)
	}
}

// Decision 0046 §5: QuotaFallback is off by default; when "auto", FallbackMinWait
// (10m) holds short waits on both QuotaStopped and holdSend, while long waits
// and reset==nil move automatically.
func TestAutoFallbackMinWaitAndHoldSend(t *testing.T) {
	t.Parallel()
	profs := []provider.Profile{
		{ID: "claude-a", Name: "Claude A", CLI: "claude", AuthKind: "cli-login"},
		{ID: "claude-b", Name: "Claude B", CLI: "claude", AuthKind: "cli-login"},
	}
	accts := map[string]string{"claude-a": "acct-a", "claude-b": "acct-b"}

	// (1) Off by default: never moves.
	envOff := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary: []core.ProviderEntry{{Profile: "claude-a"}, {Profile: "claude-b"}},
	}, profs, accts)
	idOff := envOff.createThread("claude-a")
	envOff.runQuotaStop(idOff, "Individual quota reached. Resets in 2h.")
	envOff.e.waitAutoFallback()
	if th, _ := envOff.e.Thread(idOff); th.Handover != nil {
		t.Fatalf("moved with QuotaFallback off: %+v", th.Handover)
	}

	// (2) QuotaStopped with reset <= 10m waits; > 10m moves; reset == nil moves.
	env := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}, {Profile: "claude-b"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)

	// 8m <= 10m -> stays put.
	idShort := env.createThread("claude-a")
	env.runQuotaStop(idShort, "Individual quota reached. Resets in 8m.")
	env.e.waitAutoFallback()
	if th, _ := env.e.Thread(idShort); th.Handover != nil {
		t.Fatalf("short 8m wait should not move: %+v", th.Handover)
	}

	// holdSend on an already-out account with 8m left (<= 10m) -> stays put!
	idHoldShort := env.createThread("claude-a")
	env.e.waitAutoFallback()
	if th, _ := env.e.Thread(idHoldShort); th.Handover != nil || len(th.Held) != 1 {
		t.Fatalf("short holdSend should stay held, not move: handover=%+v held=%d", th.Handover, len(th.Held))
	}

	// 25m > 10m -> moves! And peer markAccountOut updates idShort & idHoldShort
	// to 25m too, moving both QuotaStopped and Held peers while leaving idle bystanders alone.
	idIdle := env.createThread("claude-b")
	env.runOK(idIdle)

	// Make an idle bystander on claude-a before stamping 25m.
	env2 := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}, {Profile: "claude-b"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)
	bystander := env2.createThread("claude-a")
	env2.runOK(bystander)
	active := env2.createThread("claude-a")
	env2.runQuotaStop(active, "Individual quota reached. Resets in 25m.")
	env2.e.waitAutoFallback()
	if th, _ := env2.e.Thread(active); th.Handover == nil || th.Handover.To != "claude-b" {
		t.Fatalf("active 25m wait did not move to claude-b: %+v", th.Handover)
	}
	if th, _ := env2.e.Thread(bystander); th.Handover != nil {
		t.Fatalf("idle bystander must never be moved: %+v", th.Handover)
	}

	// Now owner sends to bystander (holdSend on 25m out account) -> moves!
	if r := env2.e.Command(api.Cmd{CommandID: NewID("c"), Action: "thread.send", ThreadID: bystander, Args: core.Args{"text": "continue"}}); !r.OK {
		t.Fatalf("send: %+v", r)
	}
	env2.e.waitAutoFallback()
	if th, _ := env2.e.Thread(bystander); th.Handover == nil || th.Handover.To != "claude-b" {
		t.Fatalf("holdSend on >10m out account did not move: %+v", th.Handover)
	}

	// reset == nil -> moves!
	envNil := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}, {Profile: "claude-b"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)
	idNil := envNil.createThread("claude-a")
	envNil.runQuotaStop(idNil, "Individual quota reached.")
	envNil.e.waitAutoFallback()
	if th, _ := envNil.e.Thread(idNil); th.Handover == nil || th.Handover.To != "claude-b" {
		t.Fatalf("reset==nil quota stop did not move: %+v", th.Handover)
	}
}

// Decision 0046 §5: AllowPaidFallback gate skips api-key providers unless opted in.
func TestAutoFallbackAllowPaidGate(t *testing.T) {
	t.Parallel()
	profs := []provider.Profile{
		{ID: "claude-a", Name: "Claude A", CLI: "claude", AuthKind: "cli-login"},
		{ID: "api-key-1", Name: "Claude API", CLI: "claude", AuthKind: "api-key"},
	}
	accts := map[string]string{"claude-a": "acct-a", "api-key-1": "acct-api"}

	// AllowPaidFallback == false -> must NOT move to api-key.
	envNoPaid := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}},
		Fallback:      []core.ProviderEntry{{Profile: "api-key-1"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)
	id1 := envNoPaid.createThread("claude-a")
	envNoPaid.runQuotaStop(id1, "Individual quota reached. Resets in 2h.")
	envNoPaid.e.waitAutoFallback()
	if th, _ := envNoPaid.e.Thread(id1); th.Handover != nil {
		t.Fatalf("moved to api-key without AllowPaidFallback: %+v", th.Handover)
	}

	// AllowPaidFallback == true -> moves to api-key.
	envPaid := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:           []core.ProviderEntry{{Profile: "claude-a"}},
		Fallback:          []core.ProviderEntry{{Profile: "api-key-1"}},
		QuotaFallback:     core.QuotaFallbackAuto,
		AllowPaidFallback: true,
	}, profs, accts)
	id2 := envPaid.createThread("claude-a")
	envPaid.runQuotaStop(id2, "Individual quota reached. Resets in 2h.")
	envPaid.e.waitAutoFallback()
	if th, _ := envPaid.e.Thread(id2); th.Handover == nil || th.Handover.To != "api-key-1" {
		t.Fatalf("expected move to api-key-1 with AllowPaidFallback=true, got %+v", th.Handover)
	}
}

// Decision 0046 §5: Target bucket precedence:
// 1. same-CLI Primary -> 2. same-CLI Fallback -> 3. cross-CLI Primary -> 4. cross-CLI Fallback.
func TestAutoFallbackSameCLIFirstBuckets(t *testing.T) {
	t.Parallel()
	profs := []provider.Profile{
		{ID: "claude-a", Name: "Claude A", CLI: "claude", AuthKind: "cli-login"},
		{ID: "claude-fb", Name: "Claude FB", CLI: "claude", AuthKind: "cli-login"},
		{ID: "agy-prim", Name: "Agy Prim", CLI: "agy", AuthKind: "cli-login"},
		{ID: "agy-fb", Name: "Agy FB", CLI: "agy", AuthKind: "cli-login"},
	}
	accts := map[string]string{
		"claude-a":  "acct-ca",
		"claude-fb": "acct-cfb",
		"agy-prim":  "acct-ap",
		"agy-fb":    "acct-afb",
	}

	// Bucket 2 (same-CLI Fallback) beats Bucket 3 (cross-CLI Primary)!
	env1 := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}, {Profile: "agy-prim"}},
		Fallback:      []core.ProviderEntry{{Profile: "claude-fb"}, {Profile: "agy-fb"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)
	id1 := env1.createThread("claude-a")
	env1.runQuotaStop(id1, "Individual quota reached. Resets in 2h.")
	env1.e.waitAutoFallback()
	if th, _ := env1.e.Thread(id1); th.Handover == nil || th.Handover.To != "claude-fb" {
		t.Fatalf("expected same-CLI Fallback (claude-fb) before cross-CLI Primary (agy-prim), got %+v", th.Handover)
	}

	// When no same-CLI candidates remain, Bucket 3 (cross-CLI Primary) beats Bucket 4 (cross-CLI Fallback).
	env2 := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}, {Profile: "agy-prim"}},
		Fallback:      []core.ProviderEntry{{Profile: "agy-fb"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)
	id2 := env2.createThread("claude-a")
	env2.runQuotaStop(id2, "Individual quota reached. Resets in 2h.")
	env2.e.waitAutoFallback()
	if th, _ := env2.e.Thread(id2); th.Handover == nil || th.Handover.To != "agy-prim" {
		t.Fatalf("expected cross-CLI Primary (agy-prim) before cross-CLI Fallback, got %+v", th.Handover)
	}

	// When only Bucket 4 (cross-CLI Fallback) is eligible, it picks agy-fb.
	env3 := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}},
		Fallback:      []core.ProviderEntry{{Profile: "agy-fb"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)
	id3 := env3.createThread("claude-a")
	env3.runQuotaStop(id3, "Individual quota reached. Resets in 2h.")
	env3.e.waitAutoFallback()
	if th, _ := env3.e.Thread(id3); th.Handover == nil || th.Handover.To != "agy-fb" {
		t.Fatalf("expected cross-CLI Fallback (agy-fb), got %+v", th.Handover)
	}
}

// Decision 0046 §5: 6 simultaneously stopped threads spread cleanly (3 and 3)
// across 2 peer accounts via the serialized worker + balance scoring.
func TestAutoFallbackSixThreadsStaggeredSpread(t *testing.T) {
	t.Parallel()
	profs := []provider.Profile{
		{ID: "claude-a", Name: "Claude A", CLI: "claude", AuthKind: "cli-login"},
		{ID: "claude-b", Name: "Claude B", CLI: "claude", AuthKind: "cli-login"},
		{ID: "claude-c", Name: "Claude C", CLI: "claude", AuthKind: "cli-login"},
	}
	accts := map[string]string{"claude-a": "acct-a", "claude-b": "acct-b", "claude-c": "acct-c"}
	env := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}, {Profile: "claude-b"}, {Profile: "claude-c"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)
	env.quotas = []quota.Status{
		{Profile: "claude-b", Account: "acct-b", Windows: []quota.Window{{Name: "5 h", UsedPct: 20}}},
		{Profile: "claude-c", Account: "acct-c", Windows: []quota.Window{{Name: "5 h", UsedPct: 20}}},
	}

	ids := make([]string, 6)
	for i := range 6 {
		ids[i] = env.createThread("claude-a")
	}
	// Put the first 5 threads in QuotaStopped with 8m (so none move yet),
	// then the 6th hits a 2h stop, triggering markAccountOut to stamp and
	// enqueue all 6 threads simultaneously.
	for i := range 5 {
		env.runQuotaStop(ids[i], "Individual quota reached. Resets in 8m.")
	}
	env.e.waitAutoFallback()
	for i := range 5 {
		if th, _ := env.e.Thread(ids[i]); th.Handover != nil {
			t.Fatalf("thread %s moved early on 8m wait", ids[i])
		}
	}

	env.runQuotaStop(ids[5], "Individual quota reached. Resets in 2h.")
	env.e.waitAutoFallback()

	counts := map[string]int{}
	for _, id := range ids {
		th, _ := env.e.Thread(id)
		if th.Handover == nil {
			t.Fatalf("thread %s did not move", id)
		}
		counts[th.Handover.To]++
	}
	if counts["claude-b"] != 3 || counts["claude-c"] != 3 {
		t.Fatalf("expected 3/3 spread across claude-b and claude-c, got %v", counts)
	}
}

// Decision 0046 §5: Ping-pong prevention via FallbackVisited and MaxAutoFallbacks (2),
// and no move-back when the original provider resets.
func TestAutoFallbackPingPongPreventionAndNoMoveBack(t *testing.T) {
	t.Parallel()
	profs := []provider.Profile{
		{ID: "claude-a", Name: "Claude A", CLI: "claude", AuthKind: "cli-login"},
		{ID: "claude-b", Name: "Claude B", CLI: "claude", AuthKind: "cli-login"},
		{ID: "claude-c", Name: "Claude C", CLI: "claude", AuthKind: "cli-login"},
	}
	accts := map[string]string{"claude-a": "acct-a", "claude-b": "acct-b", "claude-c": "acct-c"}
	env := newAutoFallbackEnv(t, core.ProviderPolicy{
		Primary:       []core.ProviderEntry{{Profile: "claude-a"}, {Profile: "claude-b"}, {Profile: "claude-c"}},
		QuotaFallback: core.QuotaFallbackAuto,
	}, profs, accts)

	id := env.createThread("claude-a")
	// Hop 1: claude-a -> claude-b.
	env.runQuotaStop(id, "Individual quota reached. Resets in 2h.")
	env.e.waitAutoFallback()
	th, _ := env.e.Thread(id)
	if th.Handover == nil || th.Handover.To != "claude-b" {
		t.Fatalf("hop 1: %+v", th.Handover)
	}
	if _, err := env.e.Apply(core.Input{
		Source: core.Observer(core.ObsProcess), Kind: core.KindHandoverDone, Thread: id,
		Args: core.HandoverDoneArgs{Profile: "claude-b", Model: "m", SessionID: "s1", FirstText: "[Fyr] continue", Data: map[string]any{"from": "claude-a", "to": "claude-b", "auto": true}},
	}); err != nil {
		t.Fatal(err)
	}

	// Hop 2: claude-b also hits quota -> MUST skip claude-a (in FallbackVisited) and go to claude-c!
	env.runQuotaStop(id, "Individual quota reached. Resets in 2h.")
	env.e.waitAutoFallback()
	th, _ = env.e.Thread(id)
	if th.Handover == nil || th.Handover.To != "claude-c" {
		t.Fatalf("hop 2 should skip visited claude-a and pick claude-c, got %+v", th.Handover)
	}
	if _, err := env.e.Apply(core.Input{
		Source: core.Observer(core.ObsProcess), Kind: core.KindHandoverDone, Thread: id,
		Args: core.HandoverDoneArgs{Profile: "claude-c", Model: "m", SessionID: "s1", FirstText: "[Fyr] continue", Data: map[string]any{"from": "claude-b", "to": "claude-c", "auto": true}},
	}); err != nil {
		t.Fatal(err)
	}

	// Hop 3: claude-c hits quota -> MaxAutoFallbacks (2) reached, stops moving!
	env.runQuotaStop(id, "Individual quota reached. Resets in 2h.")
	env.e.waitAutoFallback()
	if th, _ := env.e.Thread(id); th.Handover != nil {
		t.Fatalf("hop 3 exceeded MaxAutoFallbacks: %+v", th.Handover)
	}

	// Complete a normal turn on claude-c, then let claude-a's 2h reset pass: NO move-back!
	env.runOK(id)
	setClock(env.now, env.now.Add(3*time.Hour))
	env.e.Tick()
	env.e.waitAutoFallback()
	if th, _ := env.e.Thread(id); th.Profile != "claude-c" || th.Handover != nil {
		t.Fatalf("must not move back on reset: profile=%s handover=%+v", th.Profile, th.Handover)
	}
}

// Decision 0046 §5: NoBrief skips Rung 3 so an out-of-quota provider is never
// asked to write a brief, and Rung 1 automatic fallback wakes the resumed
// session cleanly with unread OutMsg text + attachment paths (no duplicate user bubbles).
func TestAutoFallbackNoBriefAndRung1Continuation(t *testing.T) {
	t.Parallel()
	t.Run("NoBrief skips rung 3", func(t *testing.T) {
		h := newHandoverHarness(t)
		th := h.start("hello")
		os.RemoveAll(filepath.Join(h.dirA, "projects"))
		os.WriteFile(h.out, []byte("not a folder"), 0o600) // force rung 2 export failure

		// Simulate quota stop so KindAutoFallback accepts it.
		if _, err := h.e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunStarted, Thread: th.ID}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.e.Apply(core.Input{Source: core.Observer(core.ObsProcess), Kind: core.KindRunEnded, Thread: th.ID, Args: core.RunEndedArgs{
			Failure: &core.Failure{Class: core.ClassQuota, Message: "Individual quota reached. Resets in 2h."}, Data: map[string]any{},
		}}); err != nil {
			t.Fatal(err)
		}

		if _, err := h.e.Apply(core.Input{
			Source: core.Observer(core.ObsQuota),
			Kind:   core.KindAutoFallback,
			Thread: th.ID,
			Args: core.AutoFallbackArgs{
				Profile:       "b",
				SourceAccount: "a",
				TargetAccount: "b",
				Reason:        "Claude is out of quota until 18:41",
			},
		}); err != nil {
			t.Fatal(err)
		}

		got := h.wait(th.ID, "handover failed without brief", func(t core.Thread, _ core.Attention) bool { return t.Handover == nil })
		if got.Profile != "a" {
			t.Fatalf("expected profile to stay a after rung 1+2 failed with NoBrief, got %q", got.Profile)
		}
		// Must have NO handover brief message sent to source!
		for _, ev := range h.events(th.ID) {
			if ev.Type == "user" && strings.Contains(string(ev.Data), "Write the handover now") {
				t.Fatalf("NoBrief ran rung 3 brief on source provider: %s", ev.Data)
			}
		}
	})

	t.Run("Rung 1 autoFallback carries unread outbox text and attachment path", func(t *testing.T) {
		h := newHandoverHarness(t)
		h.e.Attach = h.att
		th := h.start("remember the word tulip")
		png, err := h.att.Save("diagram.png", "image/png", strings.NewReader("\x89PNG fake"))
		if err != nil {
			t.Fatal(err)
		}
		// Simulate an unread user message with attachment left in Outbox when quota hit.
		if _, err := h.e.Apply(core.Input{
			Source: core.Observer(core.ObsProcess),
			Kind:   core.KindMessageSent,
			Thread: th.ID,
			Args: core.MessageSentArgs{
				ID:          "m_unread",
				First:       true,
				Text:        "please inspect this diagram",
				Attachments: []string{png.ID},
				Log:         []core.Event{{Type: "user", Data: map[string]any{"id": "m_unread", "text": "please inspect this diagram"}}},
			},
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := h.e.Apply(core.Input{
			Source: core.Observer(core.ObsProcess),
			Kind:   core.KindRunEnded,
			Thread: th.ID,
			Args: core.RunEndedArgs{
				Failure: &core.Failure{Class: core.ClassQuota, Message: "Individual quota reached. Resets in 2h."},
				Data:    map[string]any{},
			},
		}); err != nil {
			t.Fatal(err)
		}

		if _, err := h.e.Apply(core.Input{
			Source: core.Observer(core.ObsQuota),
			Kind:   core.KindAutoFallback,
			Thread: th.ID,
			Args: core.AutoFallbackArgs{
				Profile:       "b",
				SourceAccount: "a",
				TargetAccount: "b",
				Reason:        "Claude is out of quota until 18:41",
			},
		}); err != nil {
			t.Fatal(err)
		}

		got := h.wait(th.ID, "resumed continuation finished", func(t core.Thread, _ core.Attention) bool {
			return t.Profile == "b" && t.Handover == nil && !t.Running && t.Starting == nil && strings.Contains(t.Summary, "Automatic fallback")
		})
		if len(got.Outbox) != 0 {
			t.Fatalf("expected empty outbox after handover, got %+v", got.Outbox)
		}
		var handoverText string
		nonHandoverUsers := 0
		for _, ev := range h.events(th.ID) {
			if ev.Type == "user" {
				var d struct{ Text, From string }
				_ = json.Unmarshal(ev.Data, &d)
				if d.From == core.FromHandover {
					handoverText = d.Text
				} else {
					nonHandoverUsers++
				}
			}
		}
		if !strings.Contains(handoverText, "please inspect this diagram") {
			t.Fatalf("expected handover continuation to carry unread OutMsg text, got %q", handoverText)
		}
		if !strings.Contains(handoverText, png.Path) {
			t.Fatalf("expected handover continuation to include attachment path %q, got %q", png.Path, handoverText)
		}
		// Original create message + unread message = 2 non-handover user bubbles (no duplicates).
		if nonHandoverUsers != 2 {
			t.Fatalf("expected 2 non-handover user events (no duplicates), got %d", nonHandoverUsers)
		}
	})

	t.Run("Rung 1 autoFallback with Held wakes via releaseHeld and HostNotice", func(t *testing.T) {
		h := newHandoverHarness(t)
		th := h.start("remember the word tulip")
		// Put thread in QuotaOut and hold an owner message.
		if _, err := h.e.Apply(core.Input{
			Source: core.Observer(core.ObsQuota),
			Kind:   core.KindQuotaOut,
			Thread: th.ID,
			Args:   core.QuotaOutArgs{Out: core.QuotaOut{Account: "a", Profile: "a", Until: time.Now().Add(2 * time.Hour)}},
		}); err != nil {
			t.Fatal(err)
		}
		if r := h.cmd("thread.send", th.ID, core.Args{"text": "check status now"}); !r.OK {
			t.Fatalf("send: %+v", r)
		}
		if cur, _ := h.e.Thread(th.ID); len(cur.Held) != 1 {
			t.Fatalf("expected 1 held message, got %+v", cur.Held)
		}
		if _, err := h.e.Apply(core.Input{
			Source: core.Observer(core.ObsQuota),
			Kind:   core.KindAutoFallback,
			Thread: th.ID,
			Args: core.AutoFallbackArgs{
				Profile:       "b",
				SourceAccount: "a",
				TargetAccount: "b",
				Reason:        "Claude is out of quota until 18:41",
			},
		}); err != nil {
			t.Fatal(err)
		}
		got := h.wait(th.ID, "held message delivered after Rung 1 fallback", func(t core.Thread, _ core.Attention) bool {
			return t.Profile == "b" && t.Handover == nil && !t.Running && t.Starting == nil && t.RunEnds >= 2
		})
		if len(got.Held) != 0 || got.QuotaOut != nil {
			t.Fatalf("expected Held and QuotaOut cleared, got held=%+v quotaOut=%+v", got.Held, got.QuotaOut)
		}
		// HostNotice was delivered at Next with the released held message; no separate FromHandover message.
		for _, ev := range h.events(th.ID) {
			if ev.Type == "user" {
				var d struct{ From string }
				_ = json.Unmarshal(ev.Data, &d)
				if d.From == core.FromHandover {
					t.Fatalf("unexpected separate FromHandover message when Held > 0: %s", ev.Data)
				}
			}
		}
	})
}

// waitAutoFallback blocks until the serialized fallback worker has drained all
// queued threads. Used in tests for deterministic synchronization.
func (e *Engine) waitAutoFallback() {
	q := &e.fallback
	q.mu.Lock()
	if q.cond == nil {
		q.cond = sync.NewCond(&q.mu)
	}
	for q.running || len(q.order) > 0 {
		q.cond.Wait()
	}
	q.mu.Unlock()
}
