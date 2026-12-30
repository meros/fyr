package deploy

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/release"
)

// ownWork is what the host runs itself, set by a test.
type ownWork struct {
	mu   sync.Mutex
	list []core.HostWork
}

func (w *ownWork) set(l ...core.HostWork) { w.mu.Lock(); defer w.mu.Unlock(); w.list = l }
func (w *ownWork) get() []core.HostWork   { w.mu.Lock(); defer w.mu.Unlock(); return w.list }

var (
	aCommand = core.HostWork{Kind: core.WorkCommand, Thread: "t1", What: "Update the system", Survives: true}
	aTrain   = core.HostWork{Kind: core.WorkTrain, What: "#1 #2 #3"}
)

// waiting starts a release install on a host whose agents outlive the switch
// and that runs work itself, and returns once it waits for that work.
func waiting(t *testing.T, work ...core.HostWork) (*Deployer, *ownWork, chan error, chan Progress) {
	t.Helper()
	d, h, _ := newDeployer(t, "")
	d.Survive = true
	h.running = []string{"t1"} // a turn never holds it
	w := &ownWork{}
	w.set(work...)
	d.Work = w.get
	seen := make(chan Progress, 100)
	d.OnProgress = func(p Progress) { seen <- p }
	done := make(chan error, 1)
	go func() { _, err := d.Deploy(context.Background(), "", req, "/src/fyr"); done <- err }()
	untilPhase(t, seen, "drain")
	return d, w, done, seen
}

func untilPhase(t *testing.T, seen chan Progress, phase string) Progress {
	t.Helper()
	limit := time.After(10 * time.Second)
	for {
		select {
		case p := <-seen:
			if p.Phase == phase {
				return p
			}
		case <-limit:
			t.Fatalf("never came to %s", phase)
		}
	}
}

func switched(t *testing.T, d *Deployer, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if !errors.Is(err, core.ErrReportLater) {
			t.Fatalf("err %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the update did not go on")
	}
	if d.ExitCode() != ExitDeploy {
		t.Fatalf("exit code %d", d.ExitCode())
	}
}

func notSwitched(t *testing.T, d *Deployer, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		t.Fatalf("the update did not wait: %v", err)
	default:
	}
	if _, err := os.Lstat(filepath.Join(d.Data, "next")); err == nil || d.ExitCode() != 0 {
		t.Fatal("switched while Fyr's own work ran")
	}
}

// V0.update-waits-for-work: an update waits while a command the owner approved
// or a merge train runs, says what it waits for, and goes on when it ends.
func TestUpdateWaitsForOwnWork(t *testing.T) {
	for name, one := range map[string]core.HostWork{"command": aCommand, "train": aTrain} {
		t.Run(name, func(t *testing.T) {
			d, w, done, seen := waiting(t, one, aCommand)
			notSwitched(t, d, done)
			w.set(one) // the other ended: the line follows
			if p := untilPhase(t, seen, "drain"); len(p.Work) != 1 || p.Work[0] != one || len(p.Blocking) != 0 {
				t.Fatalf("progress %+v", p)
			}
			notSwitched(t, d, done)
			w.set()
			switched(t, d, done)
			if raw, _ := d.DB.GetKV("pending_deploy"); strings.Contains(raw, `"cut"`) {
				t.Fatalf("a turn was cut: %s", raw)
			}
		})
	}
}

// The wait has an end, so work that hangs never blocks updates.
func TestUpdateStopsWaitingForOwnWork(t *testing.T) {
	d, h, _ := newDeployer(t, "")
	d.Survive, h.running = true, []string{"t1"}
	d.Work = func() []core.HostWork { return []core.HostWork{aCommand} }
	var mu sync.Mutex
	now := time.Now()
	d.Now = func() time.Time { mu.Lock(); defer mu.Unlock(); return now }
	seen := make(chan Progress, 100)
	d.OnProgress = func(p Progress) { seen <- p }
	done := make(chan error, 1)
	go func() { _, err := d.Deploy(context.Background(), "", req, "/src/fyr"); done <- err }()
	untilPhase(t, seen, "drain")
	mu.Lock()
	now = now.Add(DefaultWorkWait - time.Second)
	mu.Unlock()
	notSwitched(t, d, done)
	mu.Lock()
	now = now.Add(time.Second)
	mu.Unlock()
	switched(t, d, done)
}

// The owner's Restart now does not wait, and cuts no turn that goes on in the
// runner.
func TestRestartNowDoesNotWaitForOwnWork(t *testing.T) {
	d, _, done, _ := waiting(t, aCommand)
	if err := d.UpdateNow(nil); !errors.Is(err, ErrUpdateWaits) {
		t.Fatalf("Update now while one waits: %v", err)
	}
	if err := d.DeployNow(); err != nil {
		t.Fatal(err)
	}
	switched(t, d, done)
	if raw, _ := d.DB.GetKV("pending_deploy"); strings.Contains(raw, `"cut"`) {
		t.Fatalf("a turn was cut: %s", raw)
	}
}

// A release published while an older one waits takes its place, so the host
// restarts once; the wait's limit does not start again.
func TestNewerReleaseReplacesTheOneThatWaits(t *testing.T) {
	d, w := install(t, false)
	d.Survive = true
	work := &ownWork{}
	work.set(aTrain)
	d.Work = work.get
	seen := make(chan Progress, 100)
	d.OnProgress = func(p Progress) { seen <- p }
	errs := make(chan error, 2)
	w.Start = func(sha string) {
		r := core.EffectReq{Action: core.FyrDeploy, Args: map[string]any{"commit": sha, "trigger": "deployable"}}
		go func() { _, err := d.Deploy(context.Background(), "", r, ""); errs <- err }()
	}
	w.Step(context.Background())
	untilPhase(t, seen, "drain")
	since := d.workSince
	// The next release: its quiet period is over.
	b, _ := json.Marshal(wanted{SHA: relSHA, Seen: w.now().Add(-time.Hour)})
	d.DB.SetKV(wantedKey, string(b))
	w.Step(context.Background())
	if err := <-errs; !errors.Is(err, errReplaced) {
		t.Fatalf("the first: %v", err)
	}
	untilPhase(t, seen, "drain")
	if d.workSince != since {
		t.Fatal("the wait's limit started again")
	}
	work.set()
	if err := <-errs; !errors.Is(err, core.ErrReportLater) {
		t.Fatalf("the second: %v", err)
	}
	for len(seen) > 0 {
		if p := <-seen; p.Phase == "failed" {
			t.Fatalf("a replaced update reads as failed: %+v", p)
		}
	}
}

// Coming holds merge trains back from the moment a release is seen, but not
// when it would not install, and never for ever.
func TestComing(t *testing.T) {
	d, _, _ := newDeployer(t, "")
	d.DB.SetKV("live_commit", oldSHA)
	now, on := time.Now(), true
	w := &Watcher{D: d, Now: func() time.Time { return now }, On: func() bool { return on }}
	if w.Coming() {
		t.Fatal("coming with no release")
	}
	b, _ := json.Marshal(wanted{SHA: relSHA, Seen: now})
	d.DB.SetKV(wantedKey, string(b))
	if !w.Coming() {
		t.Fatal("not coming in its quiet period")
	}
	on = false
	if w.Coming() {
		t.Fatal("coming with Auto-update off")
	}
	on = true
	d.markBad(relSHA, "x")
	if w.Coming() {
		t.Fatal("a release held back is coming")
	}
	d.ClearBad()
	d.pause(Paused{Build: release.Short(oldSHA)})
	if w.Coming() {
		t.Fatal("coming while a local build runs")
	}
	d.Unpause()
	now = now.Add(DefaultQuiet + comingFor + time.Second)
	if w.Coming() {
		t.Fatal("coming for ever")
	}
	d.DB.SetKV("pending_deploy", "{}")
	if !w.Coming() {
		t.Fatal("not coming while an update installs")
	}
}
