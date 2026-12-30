package main

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/godbus/dbus/v5"

	"github.com/meros/fyr/internal/deploy"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/guard/resource"
	"github.com/meros/fyr/internal/logind"
	"github.com/meros/fyr/internal/machine"
)

// wireSleep connects the sleep hold (V0.sleep-hold): logind's sleep, wake
// and session lock to the engine, the cgroup tree's freezer to the hold, and
// the hold to the heavy-job queue. A host without the cgroup tree or without
// logind notices nothing.
func wireSleep(ctx context.Context, b hostBase, hp heavyParts) {
	hp.pool.Hold = func(h resource.Holder) string {
		if why := b.eng.Sleep.HoldWhy(); why != "" {
			return why
		}
		return b.eng.Calm.HoldWhy(h) // V0.quiet-turns
	}
	b.eng.Calm.Plugged = machine.Plugged // V0.calm-line
	b.eng.Sleep.EndLeftRecords()         // the last fyrd's hold was thawed at this start
	if b.tree == nil {
		return
	}
	b.eng.Sleep.Deps = engine.SleepDeps{
		SleepJobs:   hp.groups,
		SleepRecord: func(dirs []string) { deploy.WriteSleepFrozen(b.data, dirs) },
	}
	go watchLogind(ctx, b.eng)
}

// watchLogind keeps a watch on logind for as long as ctx lives: a lost bus
// connection is made again, a minute later at first and at most every 10 min.
// A host with no system bus or no logind is told once.
func watchLogind(ctx context.Context, eng *engine.Engine) {
	wait := time.Minute
	told := false
	for {
		conn, err := dbus.ConnectSystemBus()
		if err == nil {
			started := time.Now()
			err = logind.Watch(ctx, conn, logind.Handler{
				Sleep:  eng.Sleep.Prepare,
				Resume: eng.Sleep.Resumed,
				Lock:   eng.Sleep.Lock,
				Logf:   log.Printf,
			})
			conn.Close()
			if time.Since(started) > 10*time.Minute {
				wait, told = time.Minute, false // it worked for a while: a new failure is news
			}
		}
		if ctx.Err() != nil || errors.Is(err, context.Canceled) {
			return
		}
		if !told {
			log.Printf("sleep-hold: %v; heavy jobs are not held over a sleep until logind answers", err)
			told = true
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
		wait = min(2*wait, 10*time.Minute)
	}
}
