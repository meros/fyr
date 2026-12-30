package deploy

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/meros/fyr/internal/release"
)

// #153: Fyr follows the tag `deployable`, which CI moves to each commit it
// tested and published. A move starts a quiet period; when it ends with no
// further move, the host installs the newest release once. It runs on
// every host on its own (decision 0027).

// Watcher polls deployable and starts the release install.
type Watcher struct {
	D *Deployer
	// Every is the poll interval; 0 is DefaultEvery on main and VersionsEvery
	// on the other channels. A release seen between
	// polls is installed when its quiet period ends, not at the next poll.
	Every time.Duration
	// Quiet is how long deployable must stay put; nil or 0 is DefaultQuiet.
	Quiet func() time.Duration
	// On reports the owner's Auto-update setting; nil is on.
	On func() bool
	// Start runs the install of sha (the same path as an owner's or an
	// agent's ask), in the background; nil is D's release install.
	Start func(sha string)
	Now   func() time.Time

	kickOnce sync.Once
	kick     chan struct{}
	errs     int
}

// wanted is the release waiting for its quiet period, kept across restarts.
type wanted struct {
	SHA  string    `json:"sha"`
	Seen time.Time `json:"seen"`
	// Due is when its quiet period ends and it installs by itself, for
	// the fronts; the watcher reads Seen.
	Due  time.Time `json:"due,omitzero"`
	Back bool      `json:"back,omitempty"`
}

const (
	seenKey   = "update_seen"
	wantedKey = "update_wanted"
)

// Kick checks deployable now (after Fyr merged a PR of its own repo).
func (w *Watcher) Kick() {
	select {
	case w.kicks() <- struct{}{}:
	default:
	}
}

// kicks is the channel Kick wakes Run with; a Kick before Run waits for it.
func (w *Watcher) kicks() chan struct{} {
	w.kickOnce.Do(func() { w.kick = make(chan struct{}, 1) })
	return w.kick
}

const (
	// DefaultEvery is how often a host on main reads deployable: a git
	// ls-remote, which costs no GitHub API call.
	DefaultEvery = time.Minute
	// VersionsEvery is how often a host on stable or a pinned version looks:
	// listing the releases is an API call, and an anonymous host has 60 an hour.
	VersionsEvery = time.Hour
	// DefaultQuiet folds merges that land together into one restart.
	DefaultQuiet = time.Minute
)

func (w *Watcher) every() time.Duration {
	if w.Every > 0 {
		return w.Every
	}
	if w.D != nil && w.D.Releases != nil && w.D.Releases.channel() != ChannelMain {
		return VersionsEvery
	}
	return DefaultEvery
}

// next is how long Run waits for its next read: every, doubled for each read
// in a row that failed, up to an hour.
func (w *Watcher) next() time.Duration {
	d := w.every()
	for i := 0; i < w.errs && d < time.Hour; i++ {
		d = min(2*d, time.Hour)
	}
	return d
}

// Run polls until ctx ends.
func (w *Watcher) Run(ctx context.Context) {
	kick := w.kicks()
	for {
		w.Step(ctx)
		next := w.next()
		if d := w.untilDue(); d > 0 && d < next {
			next = d
		}
		t := time.NewTimer(next)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-kick:
			t.Stop()
		}
	}
}

// untilDue is how long until the waiting release's quiet period ends (and
// a second more); 0 when none waits or it has ended.
func (w *Watcher) untilDue() time.Duration {
	if w.D == nil || w.D.DB == nil {
		return 0
	}
	raw, _ := w.D.DB.GetKV(wantedKey)
	var wt wanted
	if raw == "" || json.Unmarshal([]byte(raw), &wt) != nil || wt.SHA == "" {
		return 0
	}
	if d := wt.Seen.Add(w.quiet()).Sub(w.now()); d > 0 {
		return d + time.Second
	}
	return 0
}

func (w *Watcher) quiet() time.Duration {
	if w.Quiet != nil && w.Quiet() > 0 {
		return w.Quiet()
	}
	return DefaultQuiet
}

func (w *Watcher) now() time.Time {
	if w.Now != nil {
		return w.Now()
	}
	return time.Now()
}

// comingFor is how long past its quiet period a release that did not install
// still counts as coming: the reads may fail, and nothing waits for ever.
const comingFor = 10 * time.Minute

// Coming says that an update installs here soon or installs now, so Fyr starts
// no long work of its own (a merge train): on a day when trains run back to
// back the update would else never get its turn (V0.update-waits-for-work).
func (w *Watcher) Coming() bool {
	d := w.D
	if d == nil || d.DB == nil {
		return false
	}
	if d.Busy() {
		return true
	}
	raw, _ := d.DB.GetKV(wantedKey)
	var wt wanted
	if raw == "" || json.Unmarshal([]byte(raw), &wt) != nil || wt.SHA == "" ||
		w.now().Sub(wt.Seen) > w.quiet()+comingFor || w.On != nil && !w.On() || sameCommit(wt.SHA, d.running()) || d.PausedBy() != nil {
		return false
	}
	bad, _ := d.Bad()
	return bad != wt.SHA
}

// Step reads deployable once and starts an install when one is due.
func (w *Watcher) Step(ctx context.Context) {
	d := w.D
	if d == nil || d.Releases == nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	sha, err := d.Releases.Deployable(rctx)
	cancel()
	if err != nil {
		if w.errs++; w.errs == 1 || w.next() >= time.Hour { // once, then hourly
			log.Printf("update: %v", err)
		}
		return
	}
	w.errs = 0
	seen, _ := d.DB.GetKV(seenKey)
	if sha != seen {
		d.DB.SetKV(seenKey, sha)
		wt := wanted{SHA: sha, Seen: w.now(), Due: w.now().Add(w.quiet())}
		// A move to an ancestor of what CI published before is a person's
		// act (to stop a bad release everywhere): follow it.
		if seen != "" {
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			wt.Back = d.Releases.Contains(cctx, seen, sha)
			cancel()
		}
		b, _ := json.Marshal(wt)
		d.DB.SetKV(wantedKey, string(b))
		d.changed() // the wanted release moved
	}
	d.noteBehind(ctx, sha)
	raw, _ := d.DB.GetKV(wantedKey)
	var wt wanted
	if raw == "" || json.Unmarshal([]byte(raw), &wt) != nil || wt.SHA == "" {
		return
	}
	if w.now().Sub(wt.Seen) < w.quiet() {
		return
	}
	if w.On != nil && !w.On() {
		return // the update line offers Update now (#153)
	}
	if _, follows := d.waitsForWork(); d.Busy() && !follows {
		return
	}
	drop := func(why string) {
		d.DB.SetKV(wantedKey, "")
		if why != "" {
			log.Printf("update: %s: %s", release.Short(wt.SHA), why)
		}
	}
	live, _ := d.DB.GetKV("live_commit")
	liveID, _, _ := strings.Cut(d.live(), "-")
	if strings.HasPrefix(wt.SHA, liveID) && liveID != "" || live == wt.SHA {
		drop("")
		return
	}
	if bad, why := d.Bad(); bad == wt.SHA {
		drop("rolled back here before (" + why + "); waiting for a newer release")
		return
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if p := d.PausedBy(); p != nil {
		// #159: a local build runs; it resumes once a release holds it.
		if p.Commit == "" || !d.Releases.Contains(cctx, wt.SHA, p.Commit) {
			return
		}
		log.Printf("update: release %s contains the local build %s; auto-update resumes", release.Short(wt.SHA), p.Build)
	}
	if !wt.Back && live != "" && d.Releases.Contains(cctx, live, wt.SHA) {
		drop("the running build already contains it")
		return
	}
	drop("")
	log.Printf("update: installing release %s", release.Short(wt.SHA))
	if w.Start != nil {
		w.Start(wt.SHA)
	} else {
		d.startDeploy("deployable", wt.SHA)
	}
}
