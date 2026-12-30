package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/guard"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/heavy"
	"github.com/meros/fyr/internal/hostload"
	"github.com/meros/fyr/internal/roothelper"
)

// wireGuard connects the memory guard: the heavy-work machinery to the
// engine, the pool's admission and the guard's mechanism (the cgroup tree's,
// or the process table's without it).
func wireGuard(b hostBase, mgr *agent.Manager, hp heavyParts) {
	hp.pool.Undeclared = hp.sampler.Undeclared
	// the tools that ignore cgroups get shares of this host.
	hints := hostload.JobHints{Sampler: hp.sampler, Services: hp.services, Worker: heavy.WorkerHint}
	mgr.SetJobHints(hints.Env, hints.Hint)
	hp.pool.Guard = b.eng.GuardView             // decision 0032
	hp.sampler.Invariants = b.eng.InvariantView // fallback when slots are off
	hp.sampler.Queue = b.eng.HeavyQueue         // the one queue of heavy jobs in GET /api/load
	hp.sampler.Calm = b.eng.Calm.View           // the calm line in GET /api/load
	// the guard's freeze, thaw, kill and
	// signals go through its Mechanism: the cgroup tree's, or the process
	// table's on a host without it. ctl is the same host's job control.
	var mech guard.Mechanism
	var ctl cgroup.Control
	if b.tree == nil {
		// no cgroup tree, so each thread is its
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
		mech, ctl = &hostload.ProcMechanism{Stops: hp.stops, Sampler: hp.sampler, Detector: hp.detector, Bashes: hp.groups.Bashes}, hp.stops
		b.eng.FreezeAllDeps = engine.FreezeAllDeps{Procs: hp.stops}
		b.eng.QuietDeps = engine.QuietDeps{ThreadCPUTime: hp.sampler.TreeCPUTime, ThreadFrozen: hp.stops.Frozen}
	} else {
		hp.sampler.CLIs = mgr.CLIs  // the roots never take the CLI
		hp.groups.ThawLeftFrozen()  // what the last fyrd left frozen
		hp.groups.LiftLeftCPUCaps() // the CPU caps an older fyrd wrote
		mech, ctl = &hostload.Mechanism{Groups: hp.groups, Sampler: hp.sampler, Detector: hp.detector}, hp.groups
		b.eng.FreezeAllDeps = engine.FreezeAllDeps{Procs: hp.groups}
		b.eng.QuietDeps = engine.QuietDeps{ThreadCPUTime: b.tree.CPUTime, ThreadFrozen: hp.groups.Frozen}
	}
	// Decision 0029 S2–S4, admission by a budget of costs,
	// gated by the slowdown and memory; the policy is internal/guard.
	adm := guard.NewAdmission(hp.pool, hp.n, hp.sampler, hp.jobs, b.cfg.SlotSlowdownMax, b.cfg.SlotMemoryReserve)
	adm.Open = b.eng.HeavyOpen           // a quiet open call is not idle
	adm.OpenCalls = b.eng.HeavyOpenCalls // each open call counts its need
	adm.Frozen = b.eng.JobFrozen         // a frozen job uses no CPU
	hp.pool.Install(adm)
	// on a thrashing host the agents wait; Fyr kills no CLI for
	// being slow and restarts none into the same thrash.
	mgr.SetPressure(adm.Thrashing)
	b.eng.HostName = b.hostName         // the heavy-job answers name this host
	b.eng.FolderEnv = engine.FolderArgv // a Run card runs in its folder's direnv
	// V0.update-waits-for-work: a command the owner approved outlives fyrd.
	b.eng.Commands.Dir = filepath.Join(b.data, "commands")
	if self, err := os.Executable(); err == nil {
		b.eng.RootRelay = []string{self, rootRelayCmd}
	}
	b.eng.RootOffers = filepath.Join(b.data, roothelper.OffersFile) // fyr root key add reads it
	b.eng.Mech, b.eng.SlotPolicy = mech, adm.Policy
	b.eng.JobDeps = engine.JobDeps{
		SlotActive: hp.jobs.Active, // #174
		SlotGrowth: hp.jobs.Growth,
		SlotOver:   adm.Over,
		// a heavier second command, and the job's baseline at the grant
		SlotClassNeed: adm.ClassNeed, SlotClassTiny: adm.ClassTinyMemory, SlotBaseline: hp.sampler.Baseline,
		RerunWall: adm.RerunWall, RerunRaise: adm.RerunRaise,
		// flagged work admitted late is the gate's admission
		// to the job records and the job's cgroup.
		LateAdmitted: func(thread, class, needle string) {
			hp.jobs.Saw(thread, class)
			hp.groups.Seen(thread, needle)
			hp.stops.Seen(thread, needle)
		},
		GuardService: hp.services.HoldChecker(ctl), // decision 0036 (D)
		JobElsewhere: jobElsewhere(hp.groups),      // V0.guard-nix-elsewhere
	}
	b.eng.ClassDeps = engine.ClassDeps{
		HeavySoft: hp.heavyCmds.Soft, HeavyRefused: hp.heavyCmds.Refused, HeavyRemove: hp.book.Remove,
		JobReset: hp.jobs.Reset, ServicePatterns: hp.svcBook.Edit, UndeclaredSettings: hp.usettings.Set,
		// kill and rerun, for the classes the owner marked.
		RerunMatch: hp.rerun.Match, RerunSet: hp.rerun.Set,
	}
	if !hp.pool.Off() {
		// decision 0029 S4: the budget adapts; and outlives a deploy
		b.eng.SlotAIMD = &guard.AIMD{N: float64(hp.n), KV: b.h.st, OldPath: filepath.Join(b.data, "slot-budget.json"), Policy: adm.Policy} // the configured reserve
	}
}

// jobElsewhere says a thread's job is a nix client whose builds run under
// nix-daemon, outside the agents' slice: the guard does not freeze it
// (V0.guard-nix-elsewhere). False without job cgroups (macOS).
func jobElsewhere(groups *cgroup.JobGroups) func(thread string) bool {
	return func(thread string) bool {
		procs := groups.JobProcs(thread)
		units := make([]resource.WorkUnit, len(procs))
		for i, p := range procs {
			units[i] = resource.WorkUnit{PID: p.PID, RSS: p.RSS, Command: p.Cmdline}
		}
		return guard.ElsewhereJob(units, heavy.DaemonClient)
	}
}
