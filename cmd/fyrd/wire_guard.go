package main

import (
	"context"
	"path/filepath"
	"runtime"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/heavy"
	"github.com/meros/fyr/internal/hostload"
	"github.com/meros/fyr/internal/roothelper"
)

// wireGuard connects the memory guard: the heavy-work machinery to the
// engine, the pool's admission and the guard's mechanism (the cgroup tree's,
// or the process table's without it).
func wireGuard(b hostBase, mgr *agent.Manager, hp heavyParts) {
	hp.pool.Undeclared = hp.sampler.Undeclared
	// V0.job-limits: the tools that ignore cgroups get shares of this host.
	hints := hostload.JobHints{Sampler: hp.sampler, Services: hp.services, Worker: heavy.WorkerHint}
	mgr.SetJobHints(hints.Env, hints.Hint)
	hp.pool.Guard = b.eng.GuardView             // decision 0032
	hp.sampler.Invariants = b.eng.InvariantView // V0.thread-invariants: fallback when slots are off
	hp.sampler.Queue = b.eng.HeavyQueue         // V0.heavy-queue: the one queue of heavy jobs in GET /api/load
	// V0.guard-mechanism, V0.guard-finish: the guard's freeze, thaw, kill and
	// signals go through its Mechanism: the cgroup tree's, or the process
	// table's on a host without it. ctl is the same host's job control.
	var mech guard.Mechanism
	var parts guard.Parts // the same host's undeclared work and its turns
	var ctl cgroup.Control
	if b.tree == nil {
		// V0.164 section 10, V0.process-tree-hosts: no cgroup tree, so each thread is its
		// process tree under the CLI, and a pause is SIGSTOP.
		trees := &cgroup.TreeReader{}
		if runtime.GOOS == "darwin" {
			// No ctx yet at this step: cgroup.PS bounds each run itself.
			trees.PS = func() (string, error) { return cgroup.PS(context.Background(), "-A", "-o", cgroup.TreePS) }
		}
		hp.sampler.Trees, hp.sampler.CLIs = trees, mgr.CLIs
		hp.services.Trees, hp.services.CLIs = trees, mgr.CLIs
		hp.stops.Trees, hp.stops.CLIs = trees, mgr.CLIs
		hp.stops.ResumeStopped() // what the last fyrd left stopped
		pm := &hostload.ProcMechanism{Stops: hp.stops, Sampler: hp.sampler, Detector: hp.detector, Bashes: hp.groups.Bashes}
		mech, parts, ctl = pm, pm, hp.stops
		b.eng.FreezeAllDeps = engine.FreezeAllDeps{Procs: hp.stops} // V0.freeze-all
		b.eng.QuietDeps = engine.QuietDeps{ThreadCPUTime: hp.sampler.TreeCPUTime, ThreadFrozen: hp.stops.Frozen}
	} else {
		hp.sampler.CLIs = mgr.CLIs // V0.freeze-old-work: the roots never take the CLI
		hp.groups.ThawLeftFrozen() // V0.thaw-at-start: what the last fyrd left frozen
		cm := &hostload.Mechanism{Groups: hp.groups, Sampler: hp.sampler, Detector: hp.detector}
		mech, parts, ctl = cm, cm, hp.groups
		b.eng.FreezeAllDeps = engine.FreezeAllDeps{Procs: hp.groups} // V0.freeze-all
		b.eng.QuietDeps = engine.QuietDeps{ThreadCPUTime: b.tree.CPUTime, ThreadFrozen: hp.groups.Frozen}
	}
	b.eng.UndeclaredDeps = engine.UndeclaredDeps{
		Undeclared: hp.sampler.Undeclared, UndeclaredSettings: hp.usettings.Set,
		UndeclaredThaw: mech.ThawUndeclared, // V0.episode-frozen: its calm counts again
		// V0.guard-tidy: what the episode's processes hold, against its flagged memory.
		UndeclaredRootsMem: parts.RootsMem,
		UndeclaredFlagNow:  hp.sampler.FlagNow, // V0.freeze-fast-class-name
		UndeclaredEmpty:    ctl.UndeclaredEmpty, HeavyRemove: hp.book.Remove, ServicePatterns: hp.svcBook.Edit, HeavyRefused: hp.heavyCmds.Refused, HeavySoft: hp.heavyCmds.Soft,
		UndeclaredFreeze: mech.FreezeUndeclared,
		// Decision 0032 slice 2: the parts of the work take turns.
		UndeclaredUnits: parts.Units, UndeclaredRotate: parts.Rotate,
		UndeclaredFaults: parts.Faults,
		// V0.late-admission: flagged work admitted late is the gate's admission
		// to the job records and the job's cgroup.
		LateAdmitted: func(thread, class, needle string) {
			hp.jobs.Saw(thread, class)
			hp.groups.Seen(thread, needle)
			hp.stops.Seen(thread, needle)
		},
	}
	// Decision 0029 S2–S4, V0.163, V0.164: admission by a budget of costs,
	// gated by the slowdown and memory; the policy is internal/guard.
	adm := guard.NewAdmission(hp.pool, hp.n, hp.sampler, hp.jobs, b.cfg.SlotSlowdownMax, b.cfg.SlotMemoryReserve)
	adm.Open = b.eng.HeavyOpen           // V0.admission-tidy: a quiet open call is not idle
	adm.OpenCalls = b.eng.HeavyOpenCalls // V0.freeze-controller: each open call counts its need
	hp.pool.Install(adm)
	// V0.153: on a thrashing host the agents wait; Fyr kills no CLI for
	// being slow and restarts none into the same thrash.
	mgr.SetPressure(adm.Thrashing)
	b.eng.HostName = b.hostName                                     // V0.163: the heavy-job answers name this host
	b.eng.FolderEnv = engine.FolderArgv                             // V0.run-folder-env: a Run card runs in its folder's direnv
	b.eng.RootOffers = filepath.Join(b.data, roothelper.OffersFile) // V0.root-any-host: fyr root key add reads it
	sd := engine.SlotDeps{
		SlotActive:  hp.jobs.Active, // #174
		SlotSignals: mech.Sample, SlotGrowth: hp.jobs.Growth, SlotPolicy: adm.Policy,
		SlotOver:   adm.Over, // V0.163
		JobReset:   hp.jobs.Reset,
		SlotFreeze: mech.Freeze, SlotThaw: mech.Thaw, // decision 0029 S5
		SlotEmpty: ctl.JobEmpty, // V0.guard-tidy
		// V0.guard-wake: the wake rule's memory and the time frozen.
		SlotMem: hp.sampler.ThreadMemory, FrozenUsec: hp.groups.FrozenUsec,
		GuardService: hp.services.HoldChecker(ctl), // decision 0036 (D)
		// V0.admission-tidy: a heavier second command, and the job's baseline at the grant
		SlotClassNeed: adm.ClassNeed, SlotClassTiny: adm.ClassTinyMemory, SlotBaseline: hp.sampler.Baseline,
	}
	if !hp.pool.Off() {
		// decision 0029 S4: the budget adapts; V0.budget-restart: and outlives a deploy
		sd.SlotAIMD = &guard.AIMD{N: float64(hp.n), Path: filepath.Join(b.data, "slot-budget.json"), Policy: adm.Policy} // V0.admission-tidy: the configured reserve
	}
	b.eng.SlotDeps = sd
	// V0.rerun-classes: kill and rerun, for the classes the owner marked.
	b.eng.RerunDeps = engine.RerunDeps{RerunMatch: hp.rerun.Match, RerunSet: hp.rerun.Set, JobKill: mech.Kill,
		RerunWall: adm.RerunWall, RerunRaise: adm.RerunRaise}
}
