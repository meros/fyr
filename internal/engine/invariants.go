package engine

// V0.load-invariants: invariants of the load guard, checked on its tick. A
// violation writes one `invariant: <id> ...` log line and, at most once a day
// per invariant and never while its card is open, puts a card in the owner's
// Needs you with the evidence: the signals and the guard's log lines of the
// ten minutes before. The card's Fix it starts a thread in the host's Fyr
// checkout with that evidence; fyrd never starts one by itself.

import (
	"encoding/json"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
)

// The invariants' ids, stable: the log, the card and the fix thread name them.
const (
	InvThawIntoCritical  = "thaw-into-critical"
	InvFreezeHeldLong    = "freeze-held-long"
	InvFreezeCycling     = "freeze-cycling"
	InvProbeSilent       = "probe-silent"
	InvLimitUnderPrior   = "limit-under-prior"
	InvPSITriggerMissing = "psi-trigger-missing"
	InvShortNothingFroze = "short-nothing-frozen"
)

// The thresholds.
const (
	// InvHeldLong: a freeze held longer than this (FreezeCeiling thaws it).
	InvHeldLong = 30 * time.Minute
	// InvCycles thaws of one thread within InvCycleWindow, and more, cycle.
	InvCycles      = 3
	InvCycleWindow = 60 * time.Minute
	// InvProbeSilentAfter: the cgroups provider without a slowdown this long.
	InvProbeSilentAfter = 5 * time.Minute
	// InvPSIWithin: the scope layout has its PSI trigger this long after the start.
	InvPSIWithin = time.Hour
	// InvShortAfter: memory short this long with flagged work and nothing frozen.
	InvShortAfter = 10 * time.Minute
	// InvCardEvery: at most one card per invariant in this time, and none
	// for this long after a Dismiss.
	InvCardEvery = 24 * time.Hour
	// InvLogWindow and InvLogKeep: the guard's log lines a card shows.
	InvLogWindow = 10 * time.Minute
	InvLogKeep   = 200
	invShowLines = 60
)

// loadInvariant is one invariant of the load guard: its stable id and the one
// sentence its card says. The guard's event and tick passes check them
// (invEvent, invTick). A sentence that names a threshold takes it from its
// constant.
type loadInvariant struct {
	id   string
	text string
}

// loadInvariants is every load invariant, in the order the Settings list shows.
var loadInvariants = []loadInvariant{
	{id: InvThawIntoCritical, text: fmt.Sprintf("The guard thawed work while the agents' memory stalled critically (not at the %d min ceiling, and not because its processes were gone).", int(guard.FreezeCeiling/time.Minute))},
	{id: InvFreezeHeldLong, text: "Work stayed frozen for more than " + invSpan(InvHeldLong) + "."},
	{id: InvFreezeCycling, text: fmt.Sprintf("One thread was frozen and thawed more than %d times within %s.", InvCycles, invSpan(InvCycleWindow))},
	{id: InvShortNothingFroze, text: "Memory has been short and stalling for more than " + invSpan(InvShortAfter) + " with flagged work the guard may freeze (beside other heavy work, or in two or more parts), and nothing is frozen or held."},
	{id: InvLimitUnderPrior, text: "A job's memory.high was written below the prior (the agents' memory budget divided by the slots setting)."},
	{id: InvProbeSilent, text: "A load provider runs, but the slowdown probe has given no reading for more than " + invSpan(InvProbeSilentAfter) + "."},
	{id: InvPSITriggerMissing, text: upperFirst(invSpan(InvPSIWithin)) + " after fyrd started, the scope layout still has no PSI trigger on the agents' memory stall."},
}

// invOrder is the order the Settings list shows for load invariants.
var invOrder = func() []string {
	ids := make([]string, len(loadInvariants))
	for i, inv := range loadInvariants {
		ids[i] = inv.id
	}
	return ids
}()

// invTexts is each load invariant's sentence by id.
var invTexts = func() map[string]string {
	m := make(map[string]string, len(loadInvariants))
	for _, inv := range loadInvariants {
		m[inv.id] = inv.text
	}
	return m
}()

// Invariant kinds: "load" (the memory guard) and "thread" (thread state & transitions).
const (
	InvKindLoad   = "load"
	InvKindThread = "thread"
)

// invKind returns InvKindThread for thread invariants, else InvKindLoad.
func invKind(id string) string {
	if threadInvText(id) != "" {
		return InvKindThread
	}
	return InvKindLoad
}

// invText returns the one-sentence description of any load or thread invariant.
func invText(id string) string {
	if s, ok := invTexts[id]; ok {
		return s
	}
	return threadInvText(id)
}

const invKey = "loadInvariants"

// invState is one invariant's record, kept in the host's kv.
type invState struct {
	Count     int                     `json:"count"`
	Last      time.Time               `json:"last"`
	CardAt    time.Time               `json:"cardAt"`
	Dismissed time.Time               `json:"dismissed"`
	Open      *resource.InvariantCard `json:"open,omitempty"`
	Thread    string                  `json:"thread,omitempty"` // the last Fix it's thread
}

type violation struct{ id, evidence, thread string }

// invariants is the checker's state, under its own mu (never e.mu).
type invariants struct {
	mu         sync.Mutex
	loaded     bool
	state      map[string]*invState
	start      time.Time
	pending    []violation
	once       map[string]time.Time   // a condition already reported, and when
	driftSince map[string]time.Time   // V0.thread-invariants: persistent condition first-seen
	threadRing map[string][]string    // V0.thread-invariants: recent transitions per thread
	thaws      map[string][]time.Time // thread → its thaws in the last InvCycleWindow
	cycled     map[string]time.Time   // thread → its last freeze-cycling
	silent     time.Time              // since when the probe is silent
	scope      bool                   // PSITrigger: the scope layout
	armed      bool                   // PSITrigger: the trigger is set
	psiSeen    bool                   // PSITrigger was called
	ring       lineRing
	// V0.thread-self-wake-churn: each self-started run's begin (a thread has
	// one at a time), and its self-started runs that ended with no turn
	// behind them, within InvSelfWakeWindow.
	wakeStart map[string]time.Time
	wakeRuns  map[string][]time.Time
	// V0.thread-invariants-recent-bugs: per-thread tracking for duplicate
	// rapid sends, unattended failure churn, and clean-end quota notices.
	lastSend     map[string]sendRecord
	failRuns     map[string][]time.Time
	summaryInRun map[string]bool
	// V0.structure-cost (4): applies since the last serialization check.
	serialSkips int
}

type sendRecord struct {
	text  string
	actor string
	at    time.Time
}

// lineRing keeps the guard's last log lines with when they were written.
type lineRing struct {
	mu    sync.Mutex
	now   func() time.Time
	lines []ringLine
}

type ringLine struct {
	at   time.Time
	text string
}

func (r *lineRing) Write(b []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	at := time.Now()
	if r.now != nil {
		at = r.now()
	}
	for _, l := range strings.Split(strings.TrimRight(string(b), "\n"), "\n") {
		i := strings.Index(l, "guard: ")
		if i < 0 || strings.Contains(l[:i], "invariant: ") {
			continue
		}
		r.lines = append(r.lines, ringLine{at, at.Format("15:04:05") + " " + l[i:]})
	}
	if n := len(r.lines); n > InvLogKeep {
		r.lines = append([]ringLine(nil), r.lines[n-InvLogKeep:]...)
	}
	return len(b), nil
}

// since is the lines written at from or later, the newest invShowLines.
func (r *lineRing) since(from time.Time) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []string
	for _, l := range r.lines {
		if !l.at.Before(from) {
			out = append(out, l.text)
		}
	}
	if len(out) > invShowLines {
		out = out[len(out)-invShowLines:]
	}
	return out
}

// LogTap is the writer fyrd tees its log into, so a card shows the guard's
// last lines without reading the log file.
func (e *Engine) LogTap() io.Writer {
	e.inv.ring.mu.Lock()
	e.inv.ring.now = e.Now
	e.inv.ring.mu.Unlock()
	return &e.inv.ring
}

// PSITrigger tells the checker whether fyrd runs the scope layout and has
// its PSI trigger on the agents' memory stall (psi-trigger-missing).
func (e *Engine) PSITrigger(scope, armed bool) {
	c := &e.inv
	c.mu.Lock()
	c.scope, c.armed, c.psiSeen = scope, c.armed || armed, true
	c.mu.Unlock()
}

// JobLimitSet is the `guard: job limit` decision as JobGroups wrote it
// (limit-under-prior): a memory.high below the prior, budget/N, is a
// violation unless the class has learned its peak from resource.LearnRuns runs.
func (e *Engine) JobLimitSet(thread, class, why string, high, prior uint64, settled bool) {
	if high == 0 || prior == 0 || high >= prior || settled {
		return
	}
	c := &e.inv
	c.mu.Lock()
	c.pending = append(c.pending, violation{id: InvLimitUnderPrior, evidence: fmt.Sprintf("thread=%s class=%q high=%s prior=%s why=%s", thread, class, resource.GB(float64(high)), resource.GB(float64(prior)), why)})
	c.mu.Unlock()
}

// invEvent sees each guard decision (guardRecord): thaw-into-critical and
// freeze-cycling.
func (e *Engine) invEvent(ev resource.GuardEvent, sig resource.Signals) {
	if ev.Kind != "thaw" || ev.Thread == "" {
		return
	}
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	own := sig.AgentsStall
	if own == "" && sig.Provider != "cgroups" {
		own = sig.Stall
	}
	if own == resource.StallCritical && ev.Reason != "ceiling" && ev.Reason != "gone" {
		c.pending = append(c.pending, violation{id: InvThawIntoCritical, evidence: fmt.Sprintf("thread=%s work=%s reason=%s %s", ev.Thread, ev.Work, ev.Reason, guard.SignalsLine(sig))})
	}
	// V0.freeze-cycling-gone: work that ended while frozen is no flap.
	if ev.Reason == "gone" || ev.Reason == "ended" {
		return
	}
	if c.thaws == nil {
		c.thaws, c.cycled = map[string][]time.Time{}, map[string]time.Time{}
	}
	ts := slices.DeleteFunc(append(c.thaws[ev.Thread], ev.At), func(t time.Time) bool { return ev.At.Sub(t) >= InvCycleWindow })
	c.thaws[ev.Thread] = ts
	if last, ok := c.cycled[ev.Thread]; len(ts) > InvCycles && (!ok || ev.At.Sub(last) >= InvCycleWindow) {
		c.cycled[ev.Thread] = ev.At
		c.pending = append(c.pending, violation{id: InvFreezeCycling, evidence: fmt.Sprintf("thread=%s thaws=%d in %s %s", ev.Thread, len(ts), InvCycleWindow, guard.SignalsLine(sig))})
	}
}

// checkInvariants runs on the guard's tick, after freezeGuard and
// memoryGuard: the state invariants, then every violation since the last.
func (e *Engine) checkInvariants() {
	if e.SlotSignals == nil {
		return
	}
	now := e.Now()
	flags := e.flags()
	e.mu.Lock()
	frozen := append([]guard.Frozen(nil), e.load.gs.Frozen...)
	short, since, held := e.load.gs.Short, e.load.gs.ShortSince, len(e.load.gateHeld)
	trig := e.load.guardTrig
	e.mu.Unlock()
	sig := e.SlotSignals().Fresh(trig, now) // as freezeGuard reads it
	// V0.sim-fixes (3): with nothing frozen the guard keeps its rules when
	// memory does not stall (the headroom alone freezes nothing) or the only
	// heavy work that runs is one part (it is never frozen whole); then
	// nothing frozen is no violation. Asked outside c.mu.
	mayFreeze := false
	if short && len(flags) > 0 && len(frozen) == 0 && held == 0 {
		crit, _ := sig.Critical()
		if crit || sig.NearOomd() || guard.Stalls(sig) {
			mayFreeze = e.Slots == nil || guard.MaxFrozen(e.Slots.Snapshot().Held, flags) >= 1
			for _, f := range flags {
				mayFreeze = mayFreeze || (f.MemOver && len(e.workUnits(f.Thread)) >= 2)
			}
		}
	}
	c := &e.inv
	c.mu.Lock()
	if c.start.IsZero() {
		c.start = now
	}
	if c.once == nil {
		c.once = map[string]time.Time{}
	}
	for k, at := range c.once {
		if now.Sub(at) > InvCardEvery {
			delete(c.once, k)
		}
	}
	first := func(key string) bool {
		if _, ok := c.once[key]; ok {
			return false
		}
		c.once[key] = now
		return true
	}
	for _, f := range frozen {
		if d := now.Sub(f.At); d > InvHeldLong && first("held:"+f.Owner+"@"+f.At.Format(time.RFC3339Nano)) {
			c.pending = append(c.pending, violation{id: InvFreezeHeldLong, evidence: fmt.Sprintf("thread=%s undeclared=%t frozen=%s class=%q %s", f.Owner, f.Undeclared, d.Round(time.Second), f.Class+f.Cmd, guard.SignalsLine(sig))})
		}
	}
	if (sig.Provider == "cgroups" || sig.Provider == "sysctl") && sig.Slowdown == nil {
		if c.silent.IsZero() {
			c.silent = now
		}
		if d := now.Sub(c.silent); d > InvProbeSilentAfter && first("silent@"+c.silent.Format(time.RFC3339Nano)) {
			c.pending = append(c.pending, violation{id: InvProbeSilent, evidence: fmt.Sprintf("provider=%s no slowdown for %s %s", sig.Provider, d.Round(time.Second), guard.SignalsLine(sig))})
		}
	} else {
		c.silent = time.Time{}
	}
	if c.psiSeen && c.scope && !c.armed && now.Sub(c.start) >= InvPSIWithin && first("psi") {
		c.pending = append(c.pending, violation{id: InvPSITriggerMissing, evidence: fmt.Sprintf("layout=scope no PSI trigger %s after the start", now.Sub(c.start).Round(time.Minute))})
	}
	if mayFreeze && !since.IsZero() && now.Sub(since) > InvShortAfter && first("short@"+since.Format(time.RFC3339Nano)) {
		names := make([]string, 0, len(flags))
		for _, f := range flags {
			names = append(names, fmt.Sprintf("%s(%s %s)", f.Thread, f.Command, resource.GB(float64(f.Mem))))
		}
		c.pending = append(c.pending, violation{id: InvShortNothingFroze, evidence: fmt.Sprintf("short for %s flagged=%s frozen=0 held=0 running=%d %s", now.Sub(since).Round(time.Second), strings.Join(names, ","), len(e.Running()), guard.SignalsLine(sig))})
	}
	vs := c.pending
	c.pending = nil
	c.mu.Unlock()
	for _, v := range vs {
		e.violate(v, now)
	}
}

// violate logs v and opens its card when the day's rule lets it.
func (e *Engine) violate(v violation, now time.Time) {
	log.Printf("invariant: %s %s", v.id, v.evidence)
	kind := invKind(v.id)
	var lines []string
	if kind == InvKindThread {
		lines = e.threadLines(v.thread)
	} else {
		lines = e.inv.ring.since(now.Add(-InvLogWindow))
	}
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	s := e.invLoad(v.id)
	s.Count++
	s.Last = now
	quiet := s.CardAt
	if s.Dismissed.After(quiet) {
		quiet = s.Dismissed
	}
	if s.Open == nil && (quiet.IsZero() || now.Sub(quiet) >= InvCardEvery) {
		s.Open = &resource.InvariantCard{ID: v.id, Kind: kind, Text: invText(v.id), At: now, Evidence: v.evidence, Lines: lines}
		s.CardAt = now
	}
	e.invSave()
}

// invLoad is id's record, the kv read once; under c.mu.
func (e *Engine) invLoad(id string) *invState {
	c := &e.inv
	if !c.loaded {
		c.loaded = true
		c.state = map[string]*invState{}
		if e.st != nil {
			if raw, _ := e.st.GetKV(invKey); raw != "" {
				if err := json.Unmarshal([]byte(raw), &c.state); err != nil {
					log.Printf("load invariants: %v", err)
				}
			}
		}
	}
	if id == "" {
		return nil
	}
	s := c.state[id]
	if s == nil {
		s = &invState{}
		c.state[id] = s
	}
	return s
}

// invSave writes the records; under c.mu.
func (e *Engine) invSave() {
	if e.st == nil {
		return
	}
	b, err := json.Marshal(e.inv.state)
	if err != nil {
		log.Printf("load invariants: marshal: %v", err)
		return
	}
	if err := e.st.SetKV(invKey, string(b)); err != nil {
		log.Printf("load invariants: %v", err)
	}
}

// InvariantView is the cards and the counts for the front (both load and thread
// invariants, V0.load-invariants, V0.thread-invariants).
func (e *Engine) InvariantView() *resource.Invariants { return e.invariantView() }

// invariantView is the cards and the counts for the front.
func (e *Engine) invariantView() *resource.Invariants {
	c := &e.inv
	c.mu.Lock()
	e.invLoad("")
	v := &resource.Invariants{Stats: []resource.InvariantStat{}}
	addGroup := func(kind string, ids []string) {
		for _, id := range ids {
			st := resource.InvariantStat{ID: id, Kind: kind, Text: invText(id)}
			if s := c.state[id]; s != nil {
				st.Count = s.Count
				if !s.Last.IsZero() {
					t := s.Last
					st.Last = &t
				}
				if s.Open != nil {
					card := *s.Open
					if card.Kind == "" {
						card.Kind = kind
					}
					v.Cards = append(v.Cards, card)
				}
			}
			v.Stats = append(v.Stats, st)
		}
	}
	addGroup(InvKindLoad, invOrder)
	addGroup(InvKindThread, threadInvOrder)
	c.mu.Unlock()
	if len(v.Cards) > 0 {
		v.FixDir, _ = e.fyrCheckout()
	}
	return v
}

// fyrCheckout is the folder and id of the project that holds a Fyr checkout
// (cmd/fyrd and docs/changes), the one named Fyr first; "" when none.
func (e *Engine) fyrCheckout() (dir, id string) {
	type cand struct{ dir, id, name string }
	var cs []cand
	e.mu.Lock()
	for _, p := range e.projects {
		if p.Folder != "" {
			cs = append(cs, cand{p.Folder, p.ID, p.Name})
		}
	}
	e.mu.Unlock()
	slices.SortFunc(cs, func(a, b cand) int {
		fa, fb := strings.EqualFold(a.name, "fyr"), strings.EqualFold(b.name, "fyr")
		if fa != fb {
			if fa {
				return -1
			}
			return 1
		}
		return strings.Compare(a.id, b.id)
	})
	for _, c := range cs {
		if isFyrCheckout(c.dir) {
			return c.dir, c.id
		}
	}
	return "", ""
}

func isFyrCheckout(dir string) bool {
	for _, f := range []string{"cmd/fyrd", "docs/changes/README.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			return false
		}
	}
	return true
}

// invariantDismiss closes id's card; no card of id comes for InvCardEvery.
func (e *Engine) invariantDismiss(id string) error {
	c := &e.inv
	c.mu.Lock()
	defer c.mu.Unlock()
	s := e.invLoad(id)
	if s.Open == nil {
		return fmt.Errorf("no open card for %s", id)
	}
	s.Open, s.Dismissed = nil, e.Now()
	e.invSave()
	return nil
}

// invariantFix starts the fix thread of id's open card in the Fyr checkout,
// as the owner who pressed Fix it, and closes the card.
func (e *Engine) invariantFix(id string) api.Reply {
	c := &e.inv
	c.mu.Lock()
	s := e.invLoad(id)
	var card resource.InvariantCard
	if s.Open != nil {
		card = *s.Open
	}
	c.mu.Unlock()
	if card.ID == "" {
		return api.Reply{Error: "No open card for " + id, Status: 404}
	}
	dir, project := e.fyrCheckout()
	if dir == "" {
		return api.Reply{Error: "This host has no project with a Fyr checkout: add the Fyr repo as a project to fix it from here", Status: 409}
	}
	title := "Fix load invariant " + id
	if card.Kind == InvKindThread || invKind(id) == InvKindThread {
		title = "Fix thread invariant " + id
	}
	args := core.Args{"cwd": dir, "projectId": project, "title": title, "text": invPrompt(card, e.hostName())}
	// A thread without a profile gets the literal id "claude", which no host's provider may carry: the fronts then
	// show a grey, unnamed chip. Name the host's own first usable provider.
	if p := e.firstProvider(); p != "" {
		args["profile"] = p
	}
	r := e.submit(core.Input{Source: core.FromOwner, Kind: "thread.create", Args: args, CmdID: NewID("inv_")})
	if !r.OK {
		return r
	}
	c.mu.Lock()
	s.Open, s.Thread = nil, r.ThreadID
	e.invSave()
	c.mu.Unlock()
	return api.Reply{OK: true, Status: 200, ThreadID: r.ThreadID, Result: map[string]any{"thread": r.ThreadID}}
}

// invPrompt is the fix thread's first message.
func invPrompt(card resource.InvariantCard, host string) string {
	var b strings.Builder
	if card.Kind == InvKindThread || invKind(card.ID) == InvKindThread {
		fmt.Fprintf(&b, "Fyr's thread invariant `%s` was violated on %s at %s.\n\n%s\n\nEvidence: %s\n", card.ID, host, card.At.Format(time.RFC3339), card.Text, card.Evidence)
		if len(card.Lines) > 0 {
			b.WriteString("\nThe thread's recent transitions before the violation:\n\n```\n")
			for _, l := range card.Lines {
				b.WriteString(l + "\n")
			}
			b.WriteString("```\n")
		}
		b.WriteString("\nRead docs/SPEC.md (sections 3, 5, 6 and 7), internal/core/thread_invariants.go, internal/engine/thread_invariants.go, and docs/changes/thread-invariants.md (which defines each invariant). Reproduce it in a test first, fix it, run scripts/ci-local.sh, and open a PR.\n")
		return b.String()
	}
	fmt.Fprintf(&b, "Fyr's load invariant `%s` was violated on %s at %s.\n\n%s\n\nEvidence: %s\n", card.ID, host, card.At.Format(time.RFC3339), card.Text, card.Evidence)
	if len(card.Lines) > 0 {
		b.WriteString("\nThe guard's log lines of the 10 minutes before:\n\n```\n")
		for _, l := range card.Lines {
			b.WriteString(l + "\n")
		}
		b.WriteString("```\n")
	}
	b.WriteString("\nRead docs/decisions/0029-adaptive-slots.md, docs/decisions/0032-bounded-agents.md, docs/decisions/0036-memory-layers.md and the notes in docs/changes/ (docs/changes/load-invariants.md defines each invariant). Reproduce it in a test first, fix it, run scripts/ci-local.sh, and open a PR.\n")
	return b.String()
}

// firstProvider is the id of the host's first provider that is usable now (else its first), "" with none.
func (e *Engine) firstProvider() string {
	if e.SystemAgentProviders == nil {
		return ""
	}
	first := ""
	for _, p := range e.SystemAgentProviders() {
		if first == "" {
			first = p.ID
		}
		if p.Unavailable == "" {
			return p.ID
		}
	}
	return first
}
