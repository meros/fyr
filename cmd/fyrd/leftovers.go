package main

import (
	"context"
	"log"
	"runtime"
	"time"

	"github.com/meros/fyr/internal/leftovers"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/cgroup"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/hostload"
	"github.com/meros/fyr/internal/sweep"
)

// leftoverStart: the first look waits for the runner's CLIs to be adopted
// after a restart, so an adopted CLI is never taken for a leftover.
const leftoverStart = 2 * time.Minute

// worktreesEvery: the worktree sweep runs on every 10th leftover tick.
const worktreesEvery = 10

// runLeftovers starts the leftover tracker (every LeftoverTick, at a
// run's end and at a settle) and the temp sweep (scratch and layout profiles
// every 10 min with the worktree list).
//
// the sweep also removes the worktrees that may go (unless
// worktrees is "list"), and a thread that starts in one makes it again.
func runLeftovers(ctx context.Context, tree *cgroup.Tree, sampler *hostload.Sampler, eng *engine.Engine, mgr *agent.Manager, h *host, worktrees string) {
	lt := &leftovers.Leftovers{Tree: tree, CLIs: mgr.LeftoverCLIs, KV: h.st, Logf: log.Printf,
		Thread: func(name string) leftovers.ThreadState {
			k, a, r := eng.LeftoverThread(name)
			return leftovers.ThreadState{Known: k, Asleep: a, Running: r}
		},
		OnEnd: func(thread string, ended []leftovers.Leftover, why string) {
			items := make([]engine.LeftoverItem, len(ended))
			for i, x := range ended {
				items[i] = engine.LeftoverItem{Name: x.Name, RSS: x.RSS}
			}
			eng.LeftoversEnded(thread, items, why)
		}}
	var cmdlines func() []string
	if tree == nil && runtime.GOOS == "darwin" {
		// No cgroups and no /proc: the process table from ps (section 5).
		lt.PS = func() (string, error) { return cgroup.PS(ctx, "-A", "-o", "pid=,ppid=,rss=,etime=,args=") }
		cmdlines = func() []string {
			out, _ := cgroup.PS(ctx, "-A", "-o", "args=")
			return splitLines(out)
		}
	} else {
		cmdlines = func() []string { return sweep.Cmdlines("") }
	}
	tp := &sweep.Temps{Logf: log.Printf, Cmdlines: cmdlines, Threads: func() []sweep.TempThread {
		clis := mgr.LeftoverCLIs()
		var out []sweep.TempThread
		for _, t := range eng.TempThreads() {
			_, live := clis[t.ID]
			out = append(out, sweep.TempThread{ID: t.ID, SessionID: t.SessionID, Cwd: t.Cwd, Asleep: t.Asleep, LiveCLI: live, Branches: t.Branches, Done: t.Done})
		}
		return out
	},
		Repos: eng.ProjectFolders, Cwds: func() []string { return sweep.Cwds("") }, Auto: worktrees != "list",
		KV: h.st, OnRemoved: eng.WorktreeRemoved, Place: eng.Place}
	mgr.SetRestoreDir(tp.Restore)
	sampler.Leftovers, sampler.Temps = lt, tp
	sw := &sweep.Sweeper{Start: leftoverStart, Every: leftovers.LeftoverTick, WorktreesEvery: worktreesEvery,
		Leftovers: lt.Tick, Files: func() { tp.Sweep(false) }, Worktrees: func() {
			tp.SweepWorktrees()
			eng.PruneOrphanTryWorktrees(sweep.Cwds(""))
		}}
	eng.LeftoverDeps = engine.LeftoverDeps{
		LeftoverEnd: lt.End, LeftoverKeep: lt.Keep, TempRemove: tp.Remove,
		ThreadPorts: func(thread string) []int {
			return lt.ThreadPorts(thread, func() (string, error) { return leftovers.LsofListen(ctx) })
		},
		LeftoverDeclare: func(thread string, pid int, match string, d time.Duration, why string) error {
			return lt.Declare(thread, pid, match, d, why, "agent")
		},
		LeftoverSweep: sw.Now,
	}
	go sw.Run(ctx)
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
