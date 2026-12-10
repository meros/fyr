package main

import (
	"log"
	"strconv"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/heavy"
	"github.com/meros/fyr/internal/learn"
	"github.com/meros/fyr/internal/slots"
)

// wireHeavy makes the heavy-work machinery: the slot pool, the jobs, the services and the sampler.
//
// Needs from earlier steps: mgr.
// Makes: book, detector, groups, heavyCmds, jobs, n, pool, rerun, sampler, services, stops, svcBook, usettings.
// Order: after wireAgents (w.mgr); wireGuard reads everything it makes.
func (w *wiring) wireHeavy() {
	cfg := w.cfg
	eng := w.eng
	h := w.h
	mgr := w.mgr
	tree := w.tree
	// V0.86: at most cfg.Slots heavy jobs at once; the deploy's tests first.
	// slots: 0 is off, absent or negative is the default; the pool survives a
	// restart in the store.
	n := slots.Default
	if cfg.Slots != nil {
		n = *cfg.Slots
	}
	pool := slots.Open(n, h.st)
	eng.UseSlots(pool)
	tree.SetRank(eng.ProjectRank) // V0.project-priority: a high project's threads get more CPU
	// Decision 0029 S1 (#185): measure each slot hold and the host's
	// signals; nothing is admitted by them yet.
	heavyCmds, err := heavy.New(heavy.Defaults)
	if cfg.HeavyCommands != nil {
		if m, e := heavy.New(cfg.HeavyCommands); e != nil {
			log.Printf("heavyCommands: %v; the defaults hold", e)
		} else {
			heavyCmds = m
		}
	}
	if err != nil {
		log.Fatal(err)
	}
	jobs := &cgroup.Jobs{KV: h.st, Project: eng.ThreadProject}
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
	// V0.209: the gate hook admits a heavy command by itself.
	groups := &cgroup.JobGroups{Tree: tree, N: n}              // decision 0029 S5: each holder's job in a cgroup of its own; V0.admission-memory: N sizes a class under three runs
	groups.Size, groups.Raise = jobs.SizeOf, jobs.RaiseOverrun // V0.job-limits: a job sizes itself
	groups.Limit = guard.JobLimit                              // V0.guard-finish: the guard's policy decides its limits
	groups.OOMKilled = func(k cgroup.OOMKill) {                // V0.oom-group-job: the agent hears its job was killed for memory
		eng.MemoryKilled(k.Thread, k.Group, k.By, k.Class, k.Peak, k.Reached, k.Ended)
	}
	// V0.guard-finish: without the cgroup tree a thread's job is its process
	// tree, and ProcStops stops it; wireGuard gives it the trees.
	var stops *cgroup.ProcStops
	if tree == nil {
		stops = &cgroup.ProcStops{KV: h.st}
	}
	groups.Limited = func(thread, class, why, high string, budget uint64, runs int) { // V0.load-invariants: limit-under-prior
		if h, err := strconv.ParseUint(high, 10, 64); err == nil && n > 0 {
			eng.JobLimitSet(thread, class, why, h, resource.Prior(resource.Signals{Memory: budget}, n).Mem, cgroup.LimitSettled(why, runs))
		}
	}
	// V0.164, V0.209: the learned and added patterns; the detector of
	// work that nobody asked for, its settings and the record of its episodes.
	book := &heavy.Book{KV: h.st, Matcher: heavyCmds, Base: cfg.HeavyAdded}
	usettings := &learn.UndeclaredSettings{KV: h.st, Base: learn.UndeclaredConfig{
		Off: cfg.Undeclared == "off", CPU: cfg.UndeclaredCPU, Memory: cfg.UndeclaredMemory, After: time.Duration(cfg.UndeclaredAfter) * time.Second}}
	usettings.Load()
	detector := &learn.Detector{KV: h.st}
	episodes := &learn.Episodes{KV: h.st}
	// V0.services-not-jobs: the service patterns, and the threads' running services.
	svcBook := &heavy.Services{KV: h.st, Base: cfg.ServicePatterns}
	svcBook.Load()
	services := &cgroup.Services{Match: svcBook.Match, Docker: &cgroup.Docker{}, KV: h.st,
		Cwd:   func(th string) string { t, _ := eng.Thread(th); return t.Cwd },
		Alive: func(th string) bool { t, ok := eng.Thread(th); return ok && !t.Asleep() }}
	// V0.rerun-classes: the classes the owner marked rerunnable on this host.
	rerun := &learn.RerunClasses{KV: h.st}
	rerun.Load()
	calls := &heavy.Calls{} // V0.freeze-controller: what each agent ran, to name its unadmitted work
	mgr.SetOnBash(func(c agent.BashCall) agent.BashAnswer {
		now := time.Now()
		groups.Bash(c.Thread, c.Command)
		services.Bash(c.Thread, c.Command)
		// V0.heavy-detection: a yarn, npm or make call is heavy when its script
		// or recipe runs heavy work, read where the thread's shell is.
		base := ""
		if t, ok := eng.Thread(c.Thread); ok {
			base = t.Cwd
		}
		dir := calls.Dir(c.Thread, base)
		calls.Moved(c.Thread, dir, c.Command)
		class, text := heavyCmds.MatchIn(dir, c.Command)
		// V0.freeze-controller: a thread that runs heavy work Fyr did not
		// admit and runs the same command again (the retry of a timeout) has a
		// class at once, without three finished episodes: the first storm
		// would be over before one ended.
		if class == "" && eng.HasUndeclared(c.Thread) {
			if r := calls.Repeat(c.Thread, c.Command, now); r != "" {
				class, text = r, r
			}
		}
		bg := c.Background || heavy.Detached(c.Command)
		if class == "" && eng.RerunWaiting(c.Thread) {
			class = rerun.Match("", c.Command) // a killed undeclared job's rerun is admitted too
			if text == "" {
				text = class
			}
		}
		jobs.SawCall(c.Thread, c.ToolUse, class, bg) // V0.job-class-own-calls
		groups.Seen(c.Thread, text)
		stops.Seen(c.Thread, text)
		if cfg.HeavyGate == "off" {
			calls.NoteCall(c.Thread, c.ToolUse, c.Command, bg, now)
			return agent.BashAnswer{}
		}
		// V0.heavy-hold-in-call: a command that must wait waits here, in its
		// tool call, until it is admitted.
		a := eng.HeavyAdmit(c.Ctx, engine.HeavyCall{Thread: c.Thread, Class: class, ToolUse: c.ToolUse, Background: bg, Subagent: c.Subagent, Agent: c.Agent, AgentType: c.AgentType})
		if a.Deny == "" {
			calls.NoteCall(c.Thread, c.ToolUse, c.Command, bg, time.Now())
		} else {
			jobs.CallDone(c.Thread, c.ToolUse) // it did not run
		}
		return agent.BashAnswer{Deny: a.Deny, Note: a.Note}
	}, func(thread, toolUse string) {
		calls.Done(thread, toolUse, time.Now())
		jobs.CallDone(thread, toolUse) // V0.job-class-own-calls
		go eng.HeavyDone(thread, toolUse)
	}) // never on the stream's goroutine: it may grant
	// V0.subagent-admission: a subagent's admission reaches it, not its parent.
	eng.SubagentLive = mgr.SubagentLive
	mgr.SetSubagentHooks(eng.SubagentNote, eng.SubagentEnded)
	sampler := &cgroup.Sampler{Tree: tree, Slots: pool, Probe: &cgroup.Slowdown{}, Jobs: jobs, Groups: groups, // V0.80, V0.86
		Detect: detector, DetectConfig: usettings.Get, Settings: usettings, Book: book, Project: eng.ThreadProject, // V0.164
		Services: services, ServiceBook: svcBook, // V0.services-not-jobs
		Rerun: rerun} // V0.rerun-classes
	if stops != nil {
		sampler.Control = stops
	}
	// V0.instant-gate-hold: wire TinyMemory before Load so unwarranted Hard
	// flags drop at start, and re-check each class whose measured runs update.
	book.TinyMemory = func(class string) bool { return jobs.TinyMemory(class, sampler.Signals()) }
	book.Load()
	jobs.OnLearn = func(classes []string) { book.DemoteTiny(classes...) }
	// V0.late-admission: the class of flagged work, so the engine can admit it
	// late when the pool has room (wireGuard hands the admission on).
	sampler.ClassOf = func(thread string, start time.Time, command string) (string, string) {
		base := ""
		if t, ok := eng.Thread(thread); ok {
			base = t.Cwd
		}
		return calls.Class(heavyCmds, thread, base, start, command)
	}

	// V0.guard-tidy: a rotation of a thread no longer flagged does nothing.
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
	// V0.164: an ended episode is kept, teaches its command, and ends its frozen group.
	detector.OnEnd = func(ep learn.Episode) {
		ep.Project = eng.ThreadProject(ep.Thread)
		episodes.Add(ep)
		// V0.freeze-controller: the command the agent ran names the work (the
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
	w.book = book
	w.detector = detector
	w.groups = groups
	w.stops = stops
	w.heavyCmds = heavyCmds
	w.jobs = jobs
	w.n = n
	w.pool = pool
	w.rerun = rerun
	w.sampler = sampler
	w.services = services
	w.svcBook = svcBook
	w.usettings = usettings
}
