package push

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/store"
)

type sent struct {
	endpoint string
	payload  Payload
}

func newPusher(t *testing.T, status map[string]int) (*Pusher, *[]sent) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	out := &[]sent{}
	var mu sync.Mutex // Notify sends to several services at once
	p := &Pusher{DB: st, Subject: "mailto:owner@example.com",
		Send: func(sub Subscription, body []byte, _ Keys) (int, error) {
			var pl Payload
			json.Unmarshal(body, &pl)
			mu.Lock()
			*out = append(*out, sent{sub.Endpoint, pl})
			mu.Unlock()
			if c, ok := status[sub.Endpoint]; ok {
				return c, nil
			}
			return 201, nil
		}}
	if err := p.Init(); err != nil {
		t.Fatal(err)
	}
	return p, out
}

// V0.review-hangs (3): one push service that does not answer holds back
// none of the user's other devices.
func TestNotifyHungServiceDoesNotBlockOthers(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	release := make(chan struct{})
	delivered := make(chan string, 8)
	p := &Pusher{DB: st, Subject: "mailto:owner@example.com",
		Send: func(sub Subscription, _ []byte, _ Keys) (int, error) {
			if sub.Endpoint == "https://push/hung" {
				<-release
				return 0, errors.New("timeout")
			}
			delivered <- sub.Endpoint
			return 201, nil
		}}
	if err := p.Init(); err != nil {
		t.Fatal(err)
	}
	p.Subscribe("owner", sub("https://push/hung"), "dead")
	p.Subscribe("owner", sub("https://push/a"), "phone")
	p.Subscribe("owner", sub("https://push/b"), "laptop")
	n := make(chan int, 1)
	go func() { n <- p.Notify("owner", Payload{Title: "x"}) }()
	for range 2 {
		select {
		case <-delivered:
		case <-time.After(5 * time.Second):
			t.Fatal("a hung push service held back the other devices")
		}
	}
	close(release)
	if got := <-n; got != 2 {
		t.Fatalf("delivered %d, want 2", got)
	}
}

// The real sender has a timeout: webpush-go's default client has none.
func TestPushClientHasTimeout(t *testing.T) {
	if pushClient.Timeout <= 0 || pushClient.Timeout > time.Minute {
		t.Fatalf("push client timeout %v", pushClient.Timeout)
	}
}

func sub(endpoint string) Subscription {
	return Subscription{Endpoint: endpoint, Keys: SubKeys{P256dh: "BNc", Auth: "x"}}
}

// SPEC 0.5 V0.15: the VAPID key pair is made once and kept.
func TestKeysPersist(t *testing.T) {
	p, _ := newPusher(t, nil)
	k1 := p.PublicKey()
	p2 := &Pusher{DB: p.DB}
	p2.Init()
	if k1 == "" || p2.PublicKey() != k1 {
		t.Fatalf("keys changed: %q %q", k1, p2.PublicKey())
	}
}

// SPEC 0.5 V0.15: subscriptions are per user; gone ones (404/410) are deleted.
func TestNotifyAndPruneGone(t *testing.T) {
	p, out := newPusher(t, map[string]int{"https://push/gone": 410})
	p.Subscribe("owner", sub("https://push/a"), "phone")
	p.Subscribe("owner", sub("https://push/gone"), "old")
	p.Subscribe("other", sub("https://push/b"), "theirs")
	p.Subscribe("owner", sub("https://push/a"), "phone") // same endpoint again: one row
	n := p.Notify("owner", Payload{Title: "Fix lasso", Body: "Which gesture?", ThreadID: "t1", State: "asking"})
	if n != 1 || len(*out) != 2 {
		t.Fatalf("delivered %d, sent %+v", n, *out)
	}
	for _, s := range *out {
		if strings.Contains(s.endpoint, "/b") {
			t.Fatal("pushed to another user's subscription")
		}
	}
	if p.Known("https://push/gone") || !p.Known("https://push/a") {
		t.Fatal("Known disagrees with the pruning")
	}
	subs, _ := p.Subscriptions("owner")
	if len(subs) != 1 || subs[0].Endpoint != "https://push/a" {
		t.Fatalf("after prune: %+v", subs)
	}
	p.Unsubscribe("https://push/a")
	if subs, _ := p.Subscriptions("owner"); len(subs) != 0 {
		t.Fatal("unsubscribe kept the row")
	}
}

func TestPayloadFor(t *testing.T) {
	// SPEC 0.5 V0.15, design/mobile rule 12: the meta word comes first.
	pl := PayloadFor("t1", "Fix lasso", "asking", "2 questions", "Which gesture should close the filter sheet?")
	if pl.Title != "Fix lasso" || pl.ThreadID != "t1" || pl.Body != "2 questions · Which gesture should close the filter sheet?" {
		t.Fatalf("%+v", pl)
	}
	if pl := PayloadFor("t1", "x", "failed", "Failed", "API error 500"); pl.Body != "Failed · API error 500" {
		t.Fatalf("%+v", pl)
	}
	long := PayloadFor("t1", "x", "asking", "1 question", strings.Repeat("å", 400))
	if r := []rune(long.Body); len(r) > 180 || r[len(r)-1] != '…' {
		t.Fatalf("not clipped by runes: %d", len(r))
	}
}

// V0.notification-polish: the body is one plain line, and a part that is
// empty leaves no separator.
func TestPayloadForIsOnePlainLine(t *testing.T) {
	for _, c := range []struct{ meta, detail, want string }{
		{"Done", "", "Done"},
		{"", "Add login: Merge", "Add login: Merge"},
		{"Done", "Fixed **both** tests in `rows.ts`.\n\nNext:  the phone.", "Done · Fixed both tests in rows.ts. Next: the phone."},
		{"Done", "kept __init__.py and a*b", "Done · kept __init__.py and a*b"},
		{"Done", "See [PR #42](https://example.com/pr/42) and ![icon](https://example.com/a.png)", "Done · See PR #42 and icon"},
		{"Done", "## Summary\n- _italic_ and *also italic* and ~~old~~\n> quoted\n```go\nfmt.Println(1)\n```", "Done · Summary italic and also italic and old quoted fmt.Println(1)"},
		{"Done", "keep snake_case_var and __bold__ word", "Done · keep snake_case_var and bold word"},
		{"", "", ""},
	} {
		if got := PayloadFor("t1", "x", "done", c.meta, c.detail).Body; got != c.want {
			t.Errorf("%q + %q: body %q, want %q", c.meta, c.detail, got, c.want)
		}
	}
}

// V0.notification-polish: a device that turned finished threads off gets
// everything else; the test reaches only the device that asked; a finished
// thread is not urgent and a thread's pushes share one topic.
func TestFinishedIsAChoicePerDevice(t *testing.T) {
	p, out := newPusher(t, nil)
	p.Subscribe("owner", sub("https://push/phone"), "phone")
	p.Subscribe("owner", sub("https://push/desk"), "desk")
	if ok, err := p.SetPrefs("https://push/phone", Prefs{Finished: false}); !ok || err != nil {
		t.Fatalf("SetPrefs: %v %v", ok, err)
	}
	for _, c := range []struct {
		state string
		want  int
	}{{"done", 1}, {"asking", 2}, {"failed", 2}, {"blocked", 2}, {"test", 2}} {
		if n := p.Notify("owner", Payload{Title: "x", ThreadID: "t1", State: c.state}); n != c.want {
			t.Errorf("%s: delivered %d, want %d", c.state, n, c.want)
		}
	}
	p.SetPrefs("https://push/phone", Prefs{Finished: true})
	if n := p.Notify("owner", Payload{Title: "x", State: "done"}); n != 2 {
		t.Fatalf("after turning it on again: delivered %d", n)
	}
	// SetPrefs keeps what the device hides, and SetHidden keeps the choice.
	p.SetHidden("https://push/phone", Hidden{Hosts: []string{"lab"}})
	p.SetPrefs("https://push/phone", Prefs{Finished: false})
	p.SetHidden("https://push/phone", Hidden{Hosts: []string{"lab", "attic"}})
	subs, _ := p.Subscriptions("owner")
	for _, s := range subs {
		if s.Endpoint == "https://push/phone" && (!s.NoFinished || s.Hidden == nil || len(s.Hidden.Hosts) != 2) {
			t.Fatalf("one setting lost the other: %+v", s)
		}
	}
	if ok, _ := p.SetPrefs("https://push/gone", Prefs{}); ok {
		t.Fatal("SetPrefs on an unknown endpoint reported ok")
	}

	*out = nil
	if n := p.NotifyOne("owner", "https://push/desk", Payload{Title: "Fyr", State: "test"}); n != 1 || len(*out) != 1 || (*out)[0].endpoint != "https://push/desk" {
		t.Fatalf("NotifyOne: delivered %d to %+v", n, *out)
	}
	if n := p.NotifyOne("owner", "https://push/nobody", Payload{Title: "Fyr"}); n != 0 {
		t.Fatalf("NotifyOne to an unknown endpoint: %d", n)
	}

	if Urgency(Payload{State: "done"}) != "normal" || Urgency(Payload{State: "summary"}) != "normal" || Urgency(Payload{State: "asking"}) != "high" || Urgency(Payload{State: "blocked"}) != "high" {
		t.Fatal("urgency: finished and summary may wait, others wake")
	}
	a, b := Topic(Payload{ThreadID: "t_1"}), Topic(Payload{ThreadID: "t_2"})
	if a == b || len(a) != 32 || a != Topic(Payload{ThreadID: "t_1", State: "done"}) || Topic(Payload{}) != "" {
		t.Fatalf("topic: %q %q", a, b)
	}
	// Summary pushes get a stable topic per title so newer batches replace old ones instead of stacking.
	s1, s2, s3 := Topic(Payload{Title: "Fyr", State: "summary"}), Topic(Payload{Title: "Fyr", State: "summary"}), Topic(Payload{Title: "Acme", State: "summary"})
	if s1 == "" || len(s1) != 32 || s1 != s2 || s1 == s3 {
		t.Fatalf("summary topic: %q %q %q", s1, s2, s3)
	}
	// V0.client-refs: one id on two hosts is two threads, so two topics.
	if x, y := Topic(Payload{ThreadID: "t_1", Host: "AAAA"}), Topic(Payload{ThreadID: "t_1", Host: "BBBB"}); x == y || x == a {
		t.Fatalf("topic by host: %q %q", x, y)
	}
}

// V0.207: a device that hides a host or project gets no push about it; a push
// about no thread still reaches it, and showing it again restores the pushes.
func TestHiddenLeavesTheDeviceOut(t *testing.T) {
	p, out := newPusher(t, nil)
	p.Subscribe("owner", sub("https://push/phone"), "phone")
	p.Subscribe("owner", sub("https://push/desk"), "desk")
	if ok, err := p.SetHidden("https://push/phone", Hidden{Hosts: []string{"lab"}, Projects: []HiddenProject{{Host: "desk", ID: "p_garden"}}}); !ok || err != nil {
		t.Fatalf("SetHidden: %v %v", ok, err)
	}
	for _, c := range []struct {
		name string
		o    *Origin
		want int
	}{
		{"hidden project", &Origin{Host: "desk", ProjectID: "p_garden"}, 1},
		{"same id on another host", &Origin{Host: "other", ProjectID: "p_garden"}, 2},
		{"hidden host", &Origin{Host: "lab", ProjectID: "p_x"}, 1},
		{"shown", &Origin{Host: "desk", ProjectID: "p_fyr"}, 2},
		{"about no thread", nil, 2},
	} {
		if n := p.Notify("owner", Payload{Title: "x", Origin: c.o}); n != c.want {
			t.Errorf("%s: delivered %d, want %d", c.name, n, c.want)
		}
	}
	*out = nil
	p.SetHidden("https://push/phone", Hidden{})
	if n := p.Notify("owner", Payload{Title: "x", Origin: &Origin{Host: "lab"}}); n != 2 {
		t.Fatalf("after showing again: delivered %d", n)
	}
	if ok, _ := p.SetHidden("https://push/gone", Hidden{}); ok {
		t.Fatal("SetHidden on an unknown endpoint reported ok")
	}
	subs, _ := p.Subscriptions("owner")
	if len(subs) != 2 || subs[0].Keys.Auth == "" {
		t.Fatalf("SetHidden damaged the subscriptions: %+v", subs)
	}
}

// V0.quota-reset-wake: a quota reset push goes only to devices that turned it on.
func TestQuotaResetIsOptInPerDevice(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "fyr.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	var got []string
	var mu sync.Mutex
	p := &Pusher{DB: st, Subject: "mailto:x@example.com", Send: func(sub Subscription, _ []byte, _ Keys) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		got = append(got, sub.Endpoint)
		return 201, nil
	}}
	if err := p.Init(); err != nil {
		t.Fatal(err)
	}
	sub := func(ep string) Subscription {
		return Subscription{Endpoint: ep, Keys: SubKeys{P256dh: "p", Auth: "a"}}
	}
	p.Subscribe("owner", sub("https://push/default"), "Phone")
	p.Subscribe("owner", sub("https://push/opted"), "Laptop")
	if ok, err := p.SetPrefs("https://push/opted", Prefs{Finished: true, QuotaReset: true}); !ok || err != nil {
		t.Fatalf("SetPrefs: %v %v", ok, err)
	}
	n := p.Notify("owner", PayloadFor("t1", "Fix build", "quota", "Quota reset", "The 5 h window reset; this thread still waits"))
	if n != 1 || len(got) != 1 || got[0] != "https://push/opted" {
		t.Fatalf("delivered %d to %v, want only opted", n, got)
	}
}

// V0.push-summary-batch: a payload with For is made per device; false leaves
// the device out, and what For returns is still filtered by its prefs.
func TestForMakesThePayloadPerDevice(t *testing.T) {
	p, out := newPusher(t, nil)
	p.Subscribe("owner", sub("https://push/phone"), "phone")
	p.Subscribe("owner", sub("https://push/desk"), "desk")
	p.Subscribe("owner", sub("https://push/lab"), "lab")
	p.SetPrefs("https://push/phone", Prefs{Finished: false})
	p.SetHidden("https://push/lab", Hidden{Hosts: []string{"a"}})
	n := p.Notify("owner", Payload{For: func(s Subscription) (Payload, bool) {
		switch {
		case s.Hidden != nil:
			return Payload{}, false
		case s.NoFinished:
			return Payload{Title: "Acme", Body: "1 asking", State: "summary"}, true
		}
		return Payload{Title: "Acme", Body: "1 asking, 2 done", State: "summary"}, true
	}})
	if n != 2 || len(*out) != 2 {
		t.Fatalf("delivered %d: %+v", n, *out)
	}
	for _, s := range *out {
		want := map[string]string{"https://push/phone": "1 asking", "https://push/desk": "1 asking, 2 done"}[s.endpoint]
		if s.payload.Body != want {
			t.Errorf("%s got %q want %q", s.endpoint, s.payload.Body, want)
		}
	}
	*out = nil
	if n := p.Notify("owner", Payload{For: func(Subscription) (Payload, bool) { return Payload{Title: "x", State: "done"}, true }}); n != 2 {
		t.Fatalf("a done payload from For reached %d devices, want all but the one without finished: %+v", n, *out)
	}
}
