package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/slots"
	"github.com/meros/fyr/internal/store"
)

// quietHost is an engine whose clock, load and heavy jobs the test sets.
type quietHost struct {
	t    *testing.T
	e    *Engine
	st   *store.Store
	now  *time.Time
	t0   time.Time
	busy float64       // the host's busy share
	own  time.Duration // the measuring thread's CPU time
}

func (h *quietHost) wire(e *Engine) {
	h.e = e
	p := slots.New(2)
	p.Now = e.Now
	p.Wall = func(resource.Holder) time.Duration { return 4 * time.Minute }
	e.UseSlots(p)
	p.Hold = e.Calm.HoldWhy
	e.Calm.Cores = 10
	mech(e).sample = func() resource.Signals {
		b := h.busy
		return resource.Signals{Provider: "proc", HostBusy: &b, Stall: resource.StallOK, AgentsStall: resource.StallOK}
	}
	e.ThreadCPUTime = func(string) (time.Duration, bool) { return h.own, true }
}

func newQuietHost(t *testing.T) *quietHost {
	e, st, now := bare(t)
	h := &quietHost{t: t, st: st, now: now, t0: readClock(now), busy: 0.05}
	h.wire(e)
	return h
}

// at moves the clock to t0+d in steps of a tick.
func (h *quietHost) at(d time.Duration) {
	h.t.Helper()
	for end := h.t0.Add(d); readClock(h.now).Before(end); {
		setClock(h.now, readClock(h.now).Add(10*time.Second))
		h.e.Tick()
	}
}

func (h *quietHost) ask(minutes int) string {
	h.t.Helper()
	id := bareThread(h.t, h.e)
	h.e.Calm.mu.Lock()
	h.e.Calm.quiet.spoke = nil // the test's own message is not the owner's now
	h.e.Calm.mu.Unlock()
	if _, err := h.e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindRuleArm, Thread: id,
		Args: core.RuleArmArgs{ID: "w_quiet", When: core.When{Kind: core.WhenHostIdle, For: core.CalmQuiet, Minutes: minutes}, Then: "notify", Note: "measure"}}); err != nil {
		h.t.Fatal(err)
	}
	h.works(id, true)
	return id
}

// works sets whether the thread has a live run.
func (h *quietHost) works(id string, on bool) {
	h.e.mu.Lock()
	defer h.e.mu.Unlock()
	c := *h.e.threads[id]
	c.Running, c.Starting, c.RunStartedAt = on, nil, nil
	if on {
		at := readClock(h.now)
		c.RunStartedAt = &at
	}
	h.e.threads[id] = &c
}

func (h *quietHost) quiet(id string) *core.QuietTurn {
	th, _ := h.e.Thread(id)
	return th.Quiet
}

func (h *quietHost) other() string {
	h.t.Helper()
	id := bareThread(h.t, h.e)
	h.e.Calm.mu.Lock()
	delete(h.e.Calm.quiet.spoke, id)
	h.e.Calm.mu.Unlock()
	return id
}

func (h *quietHost) runs(id string) bool { _, ok := h.e.Slots.Holding(id); return ok }

// V0.quiet-turns: the running job ends first, new ones wait with the reason,
// the measuring thread's own job runs, and the turn given back says that the
// computer stayed calm and lets the queue go on.
func TestQuietTurnKeepsTheComputerCalm(t *testing.T) {
	t.Parallel()
	h := newQuietHost(t)
	a, b := h.other(), h.other()
	if held, _ := h.e.Slots.Acquire(a, "test"); !held {
		t.Fatal("a did not start")
	}
	me := h.ask(5)
	h.at(10 * time.Second) // begins to clear
	if held, _ := h.e.Slots.Acquire(b, "test"); held {
		t.Fatal("a new job started while the computer clears")
	}
	h.at(time.Minute)
	if !h.runs(a) || h.quiet(me) != nil {
		t.Fatal("the running job was not left to end, or the quiet came before that")
	}
	h.e.Slots.Take(a)
	h.at(70 * time.Second)
	if q := h.quiet(me); !q.Open() || q.Rule != "w_quiet" || q.Until.Sub(q.From) != 5*time.Minute {
		t.Fatalf("no quiet once the jobs ended: %+v", q)
	}
	h.works(me, true)
	if h.runs(b) || !strings.Contains(h.e.Slots.Snapshot().Why, "quiet until") {
		t.Fatalf("b runs %t, why %q", h.runs(b), h.e.Slots.Snapshot().Why)
	}
	if held, _ := h.e.Slots.Acquire(me, "test"); !held {
		t.Fatal("the measurement's own heavy job was held")
	}
	// its own load is not a disturbance.
	h.busy = 0.8
	for range 6 {
		h.own += 80 * time.Second // 8 of 10 cores for 10 s
		h.at(readClock(h.now).Sub(h.t0) + 10*time.Second)
	}
	h.e.Slots.Take(me)
	report, ok := h.e.Calm.GiveBack(me, "w_quiet")
	if !ok || !strings.Contains(report, "stayed calm") {
		t.Fatalf("report %q %t", report, ok)
	}
	if h.quiet(me).Open() || !h.runs(b) {
		t.Fatal("the turn did not end, or the held job did not go on")
	}
	if again, ok := h.e.Calm.GiveBack(me, "w_quiet"); !ok || again != report {
		t.Fatalf("asked again: %q %t", again, ok)
	}
}

// V0.quiet-turns: load that is not the thread's own is named in the report,
// and the turn ends at its limit.
func TestQuietTurnReportsADisturbance(t *testing.T) {
	t.Parallel()
	h := newQuietHost(t)
	me := h.ask(3)
	h.at(time.Minute)
	if !h.quiet(me).Open() {
		t.Fatal("no quiet on a calm computer")
	}
	h.works(me, true)
	h.busy = 0.6 // CI on this computer, say
	h.at(90 * time.Second)
	h.busy = 0.05
	h.at(6 * time.Minute)
	q := h.quiet(me)
	if q.Open() || !strings.Contains(q.Report, "did NOT stay calm") || !strings.Contains(q.Report, "other programs") {
		t.Fatalf("quiet %+v", q)
	}
	th, _ := h.e.Thread(me)
	if got := q.Ended.Sub(q.From); got != 3*time.Minute {
		t.Fatalf("ended after %s, want its 3 min", got)
	}
	told := false
	for _, n := range th.Feed.Queue {
		told = told || strings.Contains(n.What, "did NOT stay calm")
	}
	if !told {
		t.Fatalf("the agent was not told at the limit: %+v", th.Feed.Queue)
	}
}

// V0.quiet-turns: the owner goes before the line: the jobs of a thread the
// owner wrote to, a Run now and a deploy pass; a merge train waits.
func TestOwnerGoesBeforeTheQuiet(t *testing.T) {
	t.Parallel()
	h := newQuietHost(t)
	me := h.ask(5)
	h.at(time.Minute)
	if !h.quiet(me).Open() {
		t.Fatal("no quiet on a calm computer")
	}
	h.works(me, true)
	hold := h.e.Calm.HoldWhy
	a, b := h.other(), h.other()
	if hold(resource.Holder{Owner: a}) == "" || hold(resource.Holder{Owner: "train:x", Priority: true}) == "" {
		t.Fatal("another thread's job or a train is not held")
	}
	if hold(resource.Holder{Owner: "self-deploy", Priority: true}) != "" {
		t.Fatal("a deploy is held")
	}
	h.e.Calm.ownerSpoke(a)
	if hold(resource.Holder{Owner: a}) != "" {
		t.Fatal("the job of a thread the owner wrote to is held")
	}
	h.e.Slots.Acquire(b, "test")
	h.e.syncSlotQueue()
	if err := h.e.HeavyFront(b); err != nil || !h.runs(b) {
		t.Fatalf("Run now did not go past the quiet: %v", err)
	}
	h.at(80 * time.Second)
	if r, _ := h.e.Calm.GiveBack(me, "w_quiet"); !strings.Contains(r, "a heavy job of") {
		t.Fatalf("the owner's job is not in the report: %q", r)
	}
}

// V0.quiet-turns: the turn ends when the thread's run ends, settles or is
// put on hold.
func TestQuietTurnEndsWithItsThread(t *testing.T) {
	t.Parallel()
	for name, leave := range map[string]func(h *quietHost, id string){
		"run ended": func(h *quietHost, id string) { h.works(id, false) },
		"settled": func(h *quietHost, id string) {
			h.e.mu.Lock()
			defer h.e.mu.Unlock()
			c, at := *h.e.threads[id], h.e.threads[id].CreatedAt
			c.Settle.At = &at
			h.e.threads[id] = &c
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := newQuietHost(t)
			me := h.ask(10)
			h.at(time.Minute)
			h.works(me, true)
			h.at(3 * time.Minute)
			if !h.quiet(me).Open() {
				t.Fatal("no quiet, or it ended while the run is live")
			}
			leave(h, me)
			h.at(3*time.Minute + 10*time.Second)
			if h.quiet(me).Open() || h.e.Calm.HoldWhy(resource.Holder{Owner: "t_x"}) != "" {
				t.Fatal("the quiet goes on without its thread")
			}
		})
	}
}

// V0.quiet-turns: a turn goes on over a restart of Fyr with its old end, and
// its report says that Fyr did not look the whole time.
func TestQuietTurnOverARestart(t *testing.T) {
	t.Parallel()
	h := newQuietHost(t)
	me := h.ask(5)
	h.at(time.Minute)
	until := h.quiet(me).Until
	h.wire(reload(t, h.st, h.e))
	h.works(me, true)
	h.at(70 * time.Second)
	if h.e.Calm.HoldWhy(resource.Holder{Owner: "t_x"}) == "" {
		t.Fatal("the hold did not come back after the restart")
	}
	h.at(6 * time.Minute)
	q := h.quiet(me)
	if q.Open() || !q.Until.Equal(until) || !strings.Contains(q.Report, "restarted") {
		t.Fatalf("after the restart: %+v, want its end at %s", q, until)
	}
	if h.e.Calm.HoldWhy(resource.Holder{Owner: "t_x"}) != "" {
		t.Fatal("the hold outlived the turn")
	}
}

// V0.quiet-turns: a command the thread left in the background in its turn
// keeps the turn when the run ends, also when it uses no CPU; the charger
// pulled in the turn is in the report, which offers a new turn.
func TestQuietTurnWaitsForItsBackgroundCommand(t *testing.T) {
	t.Parallel()
	h := newQuietHost(t)
	plugged := true
	h.e.Calm.Plugged = func() bool { return plugged }
	me := h.ask(10)
	h.at(time.Minute)
	h.works(me, false)
	task := func(st core.TaskStatus) {
		h.e.mu.Lock()
		defer h.e.mu.Unlock()
		c, at := *h.e.threads[me], readClock(h.now)
		c.Tasks = []core.Task{{ID: "b", Type: "local_bash", Background: true, Status: st, StartedAt: &at, QuietSince: &at}}
		h.e.threads[me] = &c
	}
	task(core.TaskRunning)
	h.at(5 * time.Minute)
	if !h.quiet(me).Open() {
		t.Fatal("the turn ended while its command runs")
	}
	plugged = false
	h.at(6 * time.Minute)
	if !h.quiet(me).Open() {
		t.Fatal("the charger ended the turn")
	}
	task(core.TaskCompleted)
	h.at(6*time.Minute + 10*time.Second)
	if q := h.quiet(me); q.Open() || !q.Disturbed || !strings.Contains(q.Report, "the charger was pulled") || !strings.Contains(q.Report, "keep the place") {
		t.Fatalf("turn %+v", q)
	}
}

// V0.quiet-turns: the agent reads its place in the line and why it waits.
func TestCalmLineTellsTheAgentItsPlace(t *testing.T) {
	t.Parallel()
	h := newQuietHost(t)
	h.e.Calm.Plugged = func() bool { return false }
	me := h.ask(5)
	h.at(10 * time.Second)
	if got := h.e.Calm.Waits(me); !strings.Contains(got, "quiet turn is number 1 of 1") || !strings.Contains(got, "goes on with the charger") {
		t.Fatalf("told %q", got)
	}
	if _, err := h.e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindRuleRemove, Thread: me, Args: "w_quiet"}); err != nil {
		t.Fatal(err)
	}
	h.at(20 * time.Second)
	if got := h.e.Calm.Waits(me); got != "" {
		t.Fatalf("out of the line, told %q", got)
	}
}

// V0.calm-line-view: the owner sees who has the quiet, then the line in its
// order with each one's reason, and can move, end and drop an entry.
func TestOwnersViewOfTheCalmLine(t *testing.T) {
	t.Parallel()
	h := newQuietHost(t)
	me := h.ask(5)
	h.at(time.Minute)
	h.works(me, true)
	start := func() string {
		id := h.other()
		if _, err := h.e.Apply(core.Input{Source: core.FromAgent, Kind: core.KindRuleArm, Thread: id,
			Args: core.RuleArmArgs{ID: "w_s", When: core.When{Kind: core.WhenHostIdle, For: core.CalmStart}, Then: "notify", Note: "go"}}); err != nil {
			t.Fatal(err)
		}
		h.works(id, false)
		return id
	}
	a := start()
	h.at(70 * time.Second)
	b := start()
	h.at(80 * time.Second)
	h.e.Slots.Acquire(b, "test")
	line := func() string {
		s := ""
		for _, v := range h.e.Calm.View() {
			s += string(v.State) + ":" + map[string]string{me: "me", a: "a", b: "b"}[v.Thread] + " "
		}
		return s
	}
	if got := line(); got != "quiet:me waiting:a waiting:b " {
		t.Fatalf("line %q", got)
	}
	if v := h.e.Calm.View(); v[0].Held != 1 || v[0].Until == nil || v[1].Why == "" || v[1].Place != 1 {
		t.Fatalf("view %+v", v)
	}
	if err := h.e.Calm.Press(b, CalmFirst); err != nil {
		t.Fatal(err)
	}
	if got := line(); got != "quiet:me waiting:b waiting:a " {
		t.Fatalf("after Move first: %q", got)
	}
	if err := h.e.Calm.Press(a, CalmDrop); err != nil {
		t.Fatal(err)
	}
	if err := h.e.Calm.Press(me, CalmEnd); err != nil {
		t.Fatal(err)
	}
	if got := line(); got != "waiting:b " || !h.runs(b) {
		t.Fatalf("after Drop and End: %q, the held job runs %t", got, h.runs(b))
	}
	if q := h.quiet(me); !strings.Contains(q.Report, "The owner ended it early") {
		t.Fatalf("report %q", q.Report)
	}
	for _, act := range []string{CalmEnd, CalmDrop} {
		if err := h.e.Calm.Press(me, act); err != ErrNotInCalmLine {
			t.Fatalf("%s on a gone entry: %v", act, err)
		}
	}
}

// V0.quiet-leftover-memory: a thread that only holds the memory of a job that
// ended is no disturbance; one that uses the CPU is.
func TestQuietTurnIgnoresLeftoverMemory(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		cores float64
		want  bool
	}{"holds memory": {0.2, false}, "works": {3, true}} {
		t.Run(name, func(t *testing.T) {
			h := newQuietHost(t)
			b := h.other()
			h.e.Slots.Host = func() resource.Signals { return resource.Signals{CPU: 8, Memory: 16 << 30} }
			h.e.Slots.Cost = func(resource.Holder) resource.Need { return resource.Need{CPU: 1, Mem: 1 << 30} }
			h.e.Slots.Undeclared = func() []resource.Undeclared {
				return []resource.Undeclared{{Thread: b, Mem: 2 << 30, OverMem: true, MemOver: true, Queued: true}}
			}
			me := h.ask(5)
			used := time.Duration(0)
			h.e.ThreadCPUTime = func(id string) (time.Duration, bool) {
				if id == b {
					return used, true
				}
				return 0, true
			}
			for range 12 {
				h.at(readClock(h.now).Sub(h.t0) + 10*time.Second)
				used += time.Duration(c.cores * float64(10*time.Second))
			}
			if !h.quiet(me).Open() {
				t.Fatal("no quiet turn")
			}
			h.works(me, true)
			r, _ := h.e.Calm.GiveBack(me, "w_quiet")
			if got := strings.Contains(r, "ran heavy work"); got != c.want {
				t.Fatalf("report %q", r)
			}
		})
	}
}
