package main

import (
	"log"
	"os"
	"strconv"
	"time"

	"github.com/meros/fyr/internal/jobs"

	"github.com/meros/fyr/internal/services"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/heavy"
	"github.com/meros/fyr/internal/hostload"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/slots"
)

// heavyParts is the heavy-work machinery: the slot pool, the jobs, the
// services, the sampler and what learns from them. wireHeavy makes it and
// wireGuard connects it to the engine.
type heavyParts struct {
	n         int // the slots (cfg.Slots, else slots.Default)
	pool      *slots.Pool
	heavyCmds *heavy.Matcher
	jobs      *jobs.Jobs
	groups    *cgroup.JobGroups
	stops     *cgroup.ProcStops // nil with the cgroup tree
	book      *heavy.Book
	usettings *learn.UndeclaredSettings
	detector  *learn.Detector
	svcBook   *heavy.Services
	services  *services.Services
	rerun     *learn.RerunClasses
	sampler   *hostload.Sampler
}

// wireHeavy makes the heavy-work machinery and hooks the agents' Bash calls
// into it.
func wireHeavy(b hostBase, mgr *agent.Manager) heavyParts {
	// at most cfg.Slots heavy jobs at once; the deploy's tests first.
	// slots: 0 is off, absent or negative is the default; the pool survives a
	// restart in the store.
	n := slots.Default
	if b.cfg.Slots != nil {
		n = *b.cfg.Slots
	}
	pool := slots.Open(n, b.h.st)
	b.eng.UseSlots(pool)
	b.tree.SetRank(b.eng.ProjectRank) // a high project's threads get more CPU
	// Decision 0029 S1 (#185): measure each slot hold and the host's
	// signals; nothing is admitted by them yet.
	heavyCmds, err := heavy.New(heavy.Defaults)
	if b.cfg.HeavyCommands != nil {
		if m, e := heavy.New(b.cfg.HeavyCommands); e != nil {
			log.Printf("heavyCommands: %v; the defaults hold", e)
		} else {
			heavyCmds = m
		}
	}
	if err != nil {
		log.Fatal(err)
	}
	jobs := &jobs.Jobs{KV: b.h.st, Project: b.eng.ThreadProject, Meter: jobs.MeterTree(b.tree)}
	if !pool.Off() {
		snap := pool.Snapshot()
		owners := make([]string, 0, len(snap.Held)+len(snap.Waiting))
		for _, hd := range snap.Held {
			owners = append(owners, hd.Owner)
		}
		for _, wt := range snap.Waiting {
			owners = append(owners, wt.Owner)
		}
		jobs.RefreshProjects(owners)
	}
	// the gate hook admits a heavy command by itself.
	groups := &cgroup.JobGroups{Tree: b.tree, N: n}            // decision 0029 S5: each holder's job in a cgroup of its own; N sizes a class under three runs
	groups.Size, groups.Raise = jobs.SizeOf, jobs.RaiseOverrun // a job sizes itself
	groups.Limit = guard.JobLimit                              // the guard's policy decides its limits
	groups.OOMKilled = func(k cgroup.OOMKill) {                // the agent hears its job was killed for memory
		b.eng.MemoryKilled(k.Thread, k.Group, k.By, k.Class, k.Peak, k.Reached, k.Ended)
	}
	// without the cgroup tree a thread's job is its process
	// tree, and ProcStops stops it; wireGuard gives it the trees.
	var stops *cgroup.ProcStops
	if b.tree == nil {
		stops = &cgroup.ProcStops{KV: b.h.st}
	}
	groups.Limited = func(thread, class, why, high string, budget uint64, runs int) { // limit-under-prior
		if hi, err := strconv.ParseUint(high, 10, 64); err == nil && n > 0 {
			b.eng.JobLimitSet(thread, class, why, hi, resource.Prior(resource.Signals{Memory: budget}, n).Mem, cgroup.LimitSettled(why, runs))
		}
	}
	// the learned and added patterns; the detector of
	// work that nobody asked for, its settings and the record of its episodes.
	book := &heavy.Book{KV: b.h.st, Matcher: heavyCmds, Base: b.cfg.HeavyAdded}
	usettings := &learn.UndeclaredSettings{KV: b.h.st, Base: learn.UndeclaredConfig{
		Off: b.cfg.Undeclared == "off", CPU: b.cfg.UndeclaredCPU, Memory: b.cfg.UndeclaredMemory, After: time.Duration(b.cfg.UndeclaredAfter) * time.Second}}
	usettings.Load()
	detector := &learn.Detector{KV: b.h.st}
	episodes := &learn.Episodes{KV: b.h.st}
	// the service patterns, and the threads' running services.
	svcBook := &heavy.Services{KV: b.h.st, Base: b.cfg.ServicePatterns}
	svcBook.Load()
	services := &services.Services{Match: svcBook.Match, Docker: &services.Docker{}, KV: b.h.st,
		Cwd:   func(th string) string { t, _ := b.eng.Thread(th); return t.Cwd },
		Alive: func(th string) bool { t, ok := b.eng.Thread(th); return ok && !t.Asleep() }}
	// the classes the owner marked rerunnable on this host.
	rerun := &learn.RerunClasses{KV: b.h.st}
	rerun.Load()
	calls := &heavy.Calls{} // what each agent ran, to name its unadmitted work
	mgr.SetOnBash(func(c agent.BashCall) agent.BashAnswer {
		now := time.Now()
		groups.Bash(c.Thread, c.Command)
		services.Bash(c.Thread, c.Command)
		// a yarn, npm or make call is heavy when its script
		// or recipe runs heavy work, read where the thread's shell is.
		base := ""
		if t, ok := b.eng.Thread(c.Thread); ok {
			base = t.Cwd
		}
		dir := calls.Dir(c.Thread, base)
		calls.Moved(c.Thread, dir, c.Command)
		class, text := heavyCmds.MatchIn(dir, c.Command)
		// a thread that runs heavy work Fyr did not
		// admit and runs the same command again (the retry of a timeout) has a
		// class at once, without three finished episodes: the first storm
		// would be over before one ended.
		if class == "" && b.eng.HasUndeclared(c.Thread) {
			if r := calls.Repeat(c.Thread, c.Command, now); r != "" {
				class, text = r, r
			}
		}
		bg := c.Background || heavy.Detached(c.Command)
		if class == "" && b.eng.RerunWaiting(c.Thread) {
			class = rerun.Match("", c.Command) // a killed undeclared job's rerun is admitted too
			if text == "" {
				text = class
			}
		}
		jobs.SawCall(c.Thread, c.ToolUse, class, bg)
		groups.Seen(c.Thread, text)
		stops.Seen(c.Thread, text)
		if b.cfg.HeavyGate == "off" {
			jobs.CallStarted(c.Thread, c.ToolUse)
			calls.NoteCall(c.Thread, c.ToolUse, c.Command, bg, now)
			return agent.BashAnswer{}
		}
		// a command that must wait waits here, in its
		// tool call, until it is admitted.
		a := b.eng.HeavyAdmit(c.Ctx, engine.HeavyCall{Thread: c.Thread, Class: class, ToolUse: c.ToolUse, Background: bg, Subagent: c.Subagent, Agent: c.Agent, AgentType: c.AgentType})
		if a.Deny == "" {
			jobs.CallStarted(c.Thread, c.ToolUse) // its own measures start after the wait
			calls.NoteCall(c.Thread, c.ToolUse, c.Command, bg, time.Now())
		} else {
			jobs.CallDone(c.Thread, c.ToolUse) // it did not run
		}
		return agent.BashAnswer{Deny: a.Deny, Note: a.Note}
	}, func(thread, toolUse string) {
		calls.Done(thread, toolUse, time.Now())
		jobs.CallDone(thread, toolUse)
		go b.eng.HeavyDone(thread, toolUse)
	}) // never on the stream's goroutine: it may grant
	// a subagent's admission reaches it, not its parent.
	b.eng.SubagentLive = mgr.SubagentLive
	mgr.SetSubagentHooks(b.eng.SubagentNote, b.eng.SubagentEnded)
	sampler := &hostload.Sampler{DeskIO: cgroup.DesktopIO("/sys/fs/cgroup", os.Getuid()), DeskMem: cgroup.DesktopMemory("/sys/fs/cgroup"), Tree: b.tree, Slots: pool, Probe: &cgroup.Slowdown{}, Jobs: jobs, Groups: groups,
		Detect: detector, DetectConfig: usettings.Get, Settings: usettings, Book: book, Project: b.eng.ThreadLabel,
		Services: services, ServiceBook: svcBook,
		Rerun: rerun}
	if stops != nil {
		sampler.Control = stops
	}
	// wire TinyMemory before Load so unwarranted Hard
	// flags drop at start, and re-check each class whose measured runs update.
	book.TinyMemory = func(class string) bool { return jobs.TinyMemory(class, sampler.Signals()) }
	book.Load()
	jobs.OnLearn = func(classes []string) { book.DemoteTiny(classes...) }
	// the class of flagged work, so the engine can admit it
	// late when the pool has room (wireGuard hands the admission on).
	sampler.ClassOf = func(thread string, start time.Time, command string) (string, string) {
		base := ""
		if t, ok := b.eng.Thread(thread); ok {
			base = t.Cwd
		}
		return calls.Class(heavyCmds, thread, base, start, command)
	}

	// a rotation of a thread no longer flagged does nothing.
	groups.Live = func(thread string) bool {
		for _, f := range detector.Flags() {
			if f.Thread == thread {
				return true
			}
		}
		return false
	}
	if stops != nil {
		stops.Live = groups.Live
	}
	// an ended episode is kept, teaches its command, and ends its frozen group.
	detector.OnEnd = func(ep learn.Episode) {
		ep.Project = b.eng.ThreadProject(ep.Thread)
		episodes.Add(ep)
		// the command the agent ran names the work (the
		// gate matches that text); the process command line is the fallback.
		cmd := calls.Cause(ep.Thread, ep.Start)
		if cmd == "" {
			cmd = ep.Command
		}
		if cmd != "" {
			book.Saw(heavy.Seen{Thread: ep.Thread, Command: cmd, At: ep.End, Memory: ep.PeakMem, CPU: ep.MeanCores, Seconds: int(ep.End.Sub(ep.Start).Seconds()), Over: ep.MemOver || ep.Paused})
		}
		groups.EndUndeclared(ep.Thread)
		stops.EndUndeclared(ep.Thread)
	}
	return heavyParts{n: n, pool: pool, heavyCmds: heavyCmds, jobs: jobs, groups: groups, stops: stops, book: book,
		usettings: usettings, detector: detector, svcBook: svcBook, services: services, rerun: rerun, sampler: sampler}
}
