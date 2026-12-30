package deploy

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"log"

	"github.com/meros/fyr/internal/core"
)

// The update policy of a host: which fyr.deploy asks run by themselves, and
// what the owner's Update now does. fyrd only wires these to the engine.

// ErrUpdateRunning: Update now came while an update runs here.
var ErrUpdateRunning = errors.New("An update runs already")

// ErrUpdateWaits: Update now came while an update waits for Fyr's own work.
var ErrUpdateWaits = errors.New("An update is ready and waits for something Fyr runs. Press the update's mark to see what, or to restart now")

// Gate decides whether a fyr.deploy ask runs without the owner's press
// (#159). An ask without a checkout installs the channel's newest
// release by itself and gets its commit; a local build of a checkout always
// waits for the owner's press, and so does an ask while the release cannot
// be read. why says what it waits for.
func (d *Deployer) Gate(ctx context.Context, dir string) (commit, why string) {
	if dir != "" {
		return "", "a local build of " + dir + " needs your press (it is not a CI release)"
	}
	if d.Releases == nil {
		return "", "this host reads no releases"
	}
	sha, err := d.Releases.Deployable(ctx)
	if err != nil {
		return "", err.Error()
	}
	return sha, ""
}

// UpdateNow is the owner's Update now / Back to release: the
// newest release, at once, ending a local build's pause. It is also the
// retry of a release held back as bad here; if it fails
// again it is marked again. kick makes the watcher read `deployable` at once, so the host's update state follows; nil kicks
// nothing. ErrUpdateRunning while an update runs.
func (d *Deployer) UpdateNow(kick func()) error {
	if waits, _ := d.waitsForWork(); waits {
		return ErrUpdateWaits
	}
	if d.Busy() {
		return ErrUpdateRunning
	}
	d.Unpause()
	d.ClearBad()
	d.startDeploy("owner", "")
	if kick != nil {
		kick()
	}
	return nil
}

// startDeploy installs a release in the background: the commit sha, or the
// channel's newest when sha is empty. trigger is who asked ("owner",
// "deployable"). Both the watcher and Update now start a release this way.
func (d *Deployer) startDeploy(trigger, sha string) {
	args := map[string]any{"trigger": trigger}
	if sha != "" {
		args["commit"] = sha
	}
	req := core.EffectReq{ID: newEffectID(), Action: core.FyrDeploy, Args: args}
	if d.launch != nil {
		d.launch(req)
		return
	}
	go d.deployRelease(req)
}

// deployRelease runs one release install; a switch reports later (the new
// daemon tells), so only a failure is logged here.
func (d *Deployer) deployRelease(req core.EffectReq) {
	if _, err := d.Deploy(context.Background(), "", req, ""); err != nil && !errors.Is(err, core.ErrReportLater) {
		log.Printf("update (%v) %v: %v", req.Args["trigger"], req.Args["commit"], err)
	}
}

func newEffectID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "fx_" + hex.EncodeToString(b)
}
