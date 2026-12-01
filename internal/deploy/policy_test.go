package deploy

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

// launched records the release installs startDeploy hands off.
func launched(d *Deployer) *[]core.EffectReq {
	var got []core.EffectReq
	d.launch = func(r core.EffectReq) { got = append(got, r) }
	return &got
}

// V0.111, #159: an ask without a checkout runs by itself with the channel's
// newest release; a local build of a checkout waits for the owner's press,
// and so does an ask on a host that reads no releases.
func TestDeployerGate(t *testing.T) {
	d, _, _ := newDeployer(t, "")
	if sha, why := d.Gate(context.Background(), ""); sha != "" || why == "" {
		t.Fatalf("no releases: %q %q", sha, why)
	}
	d.Releases = fakeReleases(t, relSHA, false)
	if sha, why := d.Gate(context.Background(), ""); sha != relSHA || why != "" {
		t.Fatalf("release: %q %q", sha, why)
	}
	if sha, why := d.Gate(context.Background(), "/src/fyr"); sha != "" || !strings.Contains(why, "/src/fyr") || !strings.Contains(why, "press") {
		t.Fatalf("local build: %q %q", sha, why)
	}
}

// V0.126, V0.host-updates, V0.update-now-fresh: Update now ends a local
// build's pause, forgets the bad mark, starts the newest release (no commit:
// the channel's newest at install time) and kicks the watcher.
func TestUpdateNow(t *testing.T) {
	d, _, _ := newDeployer(t, "")
	got := launched(d)
	d.pause(Paused{Build: "local-1", Commit: relSHA})
	d.markBad(relSHA, "smoke test failed")
	kicks := 0
	if err := d.UpdateNow(func() { kicks++ }); err != nil {
		t.Fatal(err)
	}
	if d.PausedBy() != nil {
		t.Error("the local build's pause survived")
	}
	if c, _ := d.Bad(); c != "" {
		t.Errorf("bad mark %q survived", c)
	}
	if kicks != 1 {
		t.Errorf("kicks %d", kicks)
	}
	if len(*got) != 1 {
		t.Fatalf("started %v", *got)
	}
	r := (*got)[0]
	if r.Action != core.FyrDeploy || r.Args["trigger"] != "owner" || r.Args["commit"] != nil || !strings.HasPrefix(r.ID, "fx_") {
		t.Fatalf("req %+v", r)
	}
	if err := d.UpdateNow(nil); err != nil { // nil kicks nothing
		t.Fatal(err)
	}
}

// V0.126: while an update runs, Update now starts nothing and changes nothing.
func TestUpdateNowWhileBusy(t *testing.T) {
	d, _, _ := newDeployer(t, "")
	got := launched(d)
	d.markBad(relSHA, "rolled back")
	d.DB.SetKV("pending_deploy", `{"build":"x"}`)
	kicks := 0
	if err := d.UpdateNow(func() { kicks++ }); !errors.Is(err, ErrUpdateRunning) {
		t.Fatalf("err %v", err)
	}
	if len(*got) != 0 || kicks != 0 {
		t.Fatalf("started %v, kicks %d", *got, kicks)
	}
	if c, _ := d.Bad(); c != relSHA {
		t.Error("the bad mark was cleared while busy")
	}
}

// #153: a watcher without its own Start installs through the Deployer, the
// same request Update now makes but with the commit and trigger deployable.
func TestWatcherStartsThroughDeployer(t *testing.T) {
	d, _, _ := newDeployer(t, "")
	got := launched(d)
	d.Releases = fakeReleases(t, relSHA, false)
	now := time.Now()
	w := &Watcher{D: d, Now: func() time.Time { return now }}
	w.Step(context.Background())
	now = now.Add(11 * time.Minute)
	w.Step(context.Background())
	if len(*got) != 1 {
		t.Fatalf("started %v", *got)
	}
	r := (*got)[0]
	if r.Action != core.FyrDeploy || r.Args["trigger"] != "deployable" || r.Args["commit"] != relSHA {
		t.Fatalf("req %+v", r)
	}
}
