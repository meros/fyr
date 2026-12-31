package push

import (
	"encoding/json"
	"sync"
	"testing"
)

// A native device whose notifications are off stays registered: it is sent no
// push, also none that already waited, and none after a restart. The same
// endpoint registered again without quiet gets them again.
func TestAQuietNativeDeviceGetsNoPush(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "app", 1, false)
	p.SetHidden(ep, Hidden{Hosts: []string{"b"}})
	p.Notify("owner", offered("t1", "n1")) // waits
	if again, err := p.NewNative("owner", ep, "app", 1, true); again != ep || err != nil {
		t.Fatalf("quiet: %q %v", again, err)
	}
	if p.Known(ep) || p.WantsOffers("owner") {
		t.Fatal("a quiet device counts as one with notifications on")
	}
	p = restarted(t, p)
	if n := p.Notify("owner", offered("t2", "n2")); n != 0 {
		t.Fatalf("a push reached %d devices", n)
	}
	if n := p.NotifyOne("owner", ep, Payload{Title: "Test"}); n != 0 {
		t.Fatal("the test reached a quiet device")
	}
	ch, stop := p.Listen(ep)
	defer stop()
	p.Notify("owner", offered("t3", "n3"))
	none(t, ch)

	p.NewNative("owner", ep, "app", 1, false) // on again, while the app listens
	if s, _ := p.NativeSub(ep); s.Hidden == nil || !p.Known(ep) || !p.WantsOffers("owner") {
		t.Fatalf("on again: %+v", s)
	}
	p.Notify("owner", offered("t4", "n4"))
	if m := lineOf(t, ch); m["notice"] != "n4" {
		t.Fatalf("on again: %v", m)
	}
}

// A notification shown before notifications were turned off is still closed when
// the thing is handled.
func TestAQuietNativeDeviceIsToldToCloseWhatItShows(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "app", 1, false)
	ch, stop := p.Listen(ep)
	p.Notify("owner", offered("t1", "n1"))
	lineOf(t, ch)
	stop()
	p.Withdraw("n1", "h/t1", "Answered") // waits
	p.NewNative("owner", ep, "app", 1, true)
	ch, stop = p.Listen(ep)
	defer stop()
	if m := lineOf(t, ch); m["type"] != "withdraw" || m["notice"] != "n1" {
		t.Fatalf("line %v", m)
	}
}

// A push on its way when the device goes quiet does not reach it.
func TestAPushOnItsWayToADeviceThatWentQuiet(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "app", 1, false)
	before, _ := p.NativeSub(ep)
	p.NewNative("owner", ep, "app", 1, true)
	body, _ := json.Marshal(Payload{Title: "t1"})
	if n := p.deliverNative(before, offered("t1", "n1"), body); n != 0 {
		t.Fatal("it was delivered")
	}
	ch, stop := p.Listen(ep)
	defer stop()
	none(t, ch)
}

// The window sends what the device hides while the app turns notifications off:
// neither write undoes the other.
func TestSettingsWrittenTogetherAreBothKept(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "app", 1, false)
	for i := range 50 {
		quiet := i%2 == 0
		var wg sync.WaitGroup
		wg.Go(func() { p.NewNative("owner", ep, "app", 1, quiet) })
		wg.Go(func() { p.SetPrefs(ep, Prefs{Finished: quiet}) })
		wg.Wait()
		if s, _ := p.NativeSub(ep); s.Quiet != quiet || s.NoFinished == quiet {
			t.Fatalf("round %d: %+v", i, s)
		}
	}
}
