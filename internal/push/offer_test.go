package push

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

func lineOf(t *testing.T, ch <-chan []byte) map[string]any {
	t.Helper()
	select {
	case b, ok := <-ch:
		if !ok {
			t.Fatal("the stream closed")
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatalf("line %q: %v", b, err)
		}
		return m
	case <-time.After(time.Second):
		t.Fatal("no line")
	}
	return nil
}

func offered(thread, notice string) Payload {
	return Payload{Title: thread, ThreadID: thread, State: "asking",
		Offer: &Offer{Notice: notice, Actions: []Action{{ID: "answer1", Label: "Green", Role: RoleAnswer}}, Complete: true, Private: "x"}}
}

func restarted(t *testing.T, p *Pusher) *Pusher {
	t.Helper()
	n := &Pusher{DB: p.DB, Now: p.Now}
	if err := n.Init(); err != nil {
		t.Fatal(err)
	}
	return n
}

// An app that does not say offers gets exactly the bytes it always got: it
// shows every line as a notification.
func TestADeviceWithoutOffersGetsTodaysBytes(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "old", 0, false)
	pl := offered("t1", "n1")
	want, _ := json.Marshal(Payload{Title: "t1", ThreadID: "t1", State: "asking"})
	p.Notify("owner", pl) // waits
	ch, stop := p.Listen(ep)
	defer stop()
	p.Notify("owner", pl) // live
	for i := range 2 {
		if got := <-ch; string(got) != string(want) {
			t.Fatalf("line %d: %s, want %s", i, got, want)
		}
	}
	p.Withdraw("n1", "t1", "Answered")
	none(t, ch)
	stop()
	p.Notify("owner", pl)
	p.Withdraw("n1", "t1", "Answered")
	ch, stop2 := p.Listen(ep)
	defer stop2()
	if got := <-ch; string(got) != string(want) {
		t.Fatalf("an old app's waiting push was dropped or changed: %s", got)
	}
}

func TestADeviceWithOffersGetsTheOfferAndTheWithdraw(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "new", 1, false)
	ch, stop := p.Listen(ep)
	defer stop()
	p.Notify("owner", offered("t1", "n1"))
	m := lineOf(t, ch)
	if m["title"] != "t1" || m["notice"] != "n1" || m["complete"] != true || len(m["actions"].([]any)) != 1 {
		t.Fatalf("the offer: %v", m)
	}
	p.Withdraw("n1", "h/t1", "Answered: Green")
	if m := lineOf(t, ch); m["type"] != "withdraw" || m["notice"] != "n1" || m["ref"] != "h/t1" || m["why"] != "Answered: Green" {
		t.Fatalf("the withdraw: %v", m)
	}
	p.Withdraw("n1", "h/t1", "")
	none(t, ch) // once
	p.Notify("owner", Payload{Title: "Fyr", Body: "1 asking, 2 finished", State: "summary"})
	if m := lineOf(t, ch); m["notice"] != nil || m["private"] != "Something waits for you" || m["actions"].([]any)[0].(map[string]any)["role"] != "open" {
		t.Fatalf("a summary can only be opened: %v", m)
	}
}

// A push that waits for a device is dropped when it is withdrawn; one the
// device already shows is withdrawn when it listens again, also after fyrd
// restarted in between.
func TestAWithdrawReachesADeviceThatWasAway(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "new", 1, false)
	ch, stop := p.Listen(ep)
	p.Notify("owner", offered("t1", "n1"))
	lineOf(t, ch)
	stop()
	p.Notify("owner", offered("t2", "n2")) // never shown

	p = restarted(t, p)
	p.Withdraw("n1", "t1", "")
	p.Withdraw("n2", "t2", "")

	p = restarted(t, p)
	ch, stop = p.Listen(ep)
	defer stop()
	if m := lineOf(t, ch); m["type"] != "withdraw" || m["notice"] != "n1" {
		t.Fatalf("after the restart: %v", m)
	}
	none(t, ch)
}

// A newer push of the thread does not stand for the withdraw of the older one:
// it may be withdrawn itself before the device listens.
func TestAWithdrawIsNotReplacedByANewerPush(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "new", 1, false)
	ch, stop := p.Listen(ep)
	p.Notify("owner", offered("t1", "n1"))
	lineOf(t, ch)
	stop()
	p.Withdraw("n1", "t1", "")
	p.Notify("owner", offered("t1", "n2"))
	p.Withdraw("n2", "t1", "")
	ch, stop = p.Listen(ep)
	defer stop()
	if m := lineOf(t, ch); m["notice"] != "n1" {
		t.Fatalf("the shown one is closed: %v", m)
	}
	none(t, ch)
}

func TestAnOfferThatNoLongerStandsIsNotSent(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "new", 1, false)
	ch, stop := p.Listen(ep)
	defer stop()
	pl := offered("t1", "n1")
	pl.Offer.Live = func() bool { return false }
	p.Notify("owner", pl)
	none(t, ch)
}

// The app says at each start what it reads: an older build of it gets the
// older lines again, also for what already waits.
func TestTheVersionFollowsTheApp(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "app", 1, false)
	p.SetPrefs(ep, Prefs{Finished: false})
	ch, stop := p.Listen(ep)
	p.Notify("owner", offered("t1", "n1"))
	lineOf(t, ch)
	stop()
	p.Withdraw("n1", "t1", "")
	p.Notify("owner", offered("t2", "n2"))
	if again, _ := p.NewNative("owner", ep, "app", 0, false); again != ep {
		t.Fatalf("the endpoint changed: %s", again)
	}
	ch, stop = p.Listen(ep)
	defer stop()
	want, _ := json.Marshal(Payload{Title: "t2", ThreadID: "t2", State: "asking"})
	if got := <-ch; string(got) != string(want) {
		t.Fatalf("got %s, want %s", got, want)
	}
	none(t, ch)
	if s, _ := p.NativeSub(ep); !s.NoFinished || s.Offers != 0 {
		t.Fatalf("the device's settings: %+v", s)
	}
}

// Neither many pushes nor many withdraws push the other out of the queue.
func TestTheQueueKeepsPushesAndWithdraws(t *testing.T) {
	p, _ := newPusher(t, nil)
	ep, _ := p.NewNative("owner", "", "new", 1, false)
	ch, stop := p.Listen(ep)
	for i := range 25 {
		p.Notify("owner", offered(fmt.Sprint("a", i), fmt.Sprint("a", i)))
		lineOf(t, ch)
	}
	stop()
	p.Notify("owner", offered("keep", "keep"))
	for i := range 25 {
		p.Withdraw(fmt.Sprint("a", i), "", "")
	}
	ch, stop = p.Listen(ep)
	defer stop()
	if m := lineOf(t, ch); m["notice"] != "keep" {
		t.Fatalf("the push was lost: %v", m)
	}
	if n := len(ch); n != nativeKeep {
		t.Fatalf("%d withdraws wait, want %d", n, nativeKeep)
	}
}
