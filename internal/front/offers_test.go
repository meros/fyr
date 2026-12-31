package front

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/coretest"
	"github.com/meros/fyr/internal/push"
	"github.com/meros/fyr/internal/session"
	"github.com/meros/fyr/internal/store"
)

// Decision 0057: a native app gets on each notification what it may do, presses
// it, and hears when the thing was handled elsewhere. These run a real host, a
// real pusher and the owner socket.

const headA, headB = "aaaa1111bbbb2222", "cccc3333dddd4444"

type nativeRig struct {
	t    *testing.T
	st   *store.Store
	host *host
	auth *session.Store
	fr   *runningFront
	own  *httptest.Server
	ep   string
	stop func() // ends the stream
	mu   sync.Mutex
	got  []map[string]any
}

func newNativeRig(t *testing.T, auth *session.Store) *nativeRig {
	st, err := store.Open(filepath.Join(t.TempDir(), "front"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	r := &nativeRig{t: t, st: st, host: fullHost(t, "a", "pa"), auth: auth}
	r.start()
	return r
}

// start runs a front on the rig's store: again after down, it is a restart.
func (r *nativeRig) start() {
	r.t.Helper()
	p := &push.Pusher{DB: r.st, Subject: "mailto:x@example.com", Send: func(push.Subscription, []byte, push.Keys) (int, error) { return 201, nil }}
	if err := p.Init(); err != nil {
		r.t.Fatal(err)
	}
	r.fr = startFront(r.t, Options{Push: p, Store: r.st, Auth: r.auth, NotifyDelay: time.Millisecond}, HostConfig{Name: "a", URL: r.host.hs.URL})
	r.own = httptest.NewServer(r.fr.f.OwnerHandler("http://fyr.localhost:7777"))
	r.t.Cleanup(func() { r.own.CloseClientConnections(); r.own.Close() })
	eventually(r.t, "the host online", func() bool {
		r.fr.f.mu.Lock()
		defer r.fr.f.mu.Unlock()
		return r.fr.f.all()[0].online
	})
}

func (r *nativeRig) down() {
	r.own.CloseClientConnections()
	r.own.Close()
	r.fr.stop()
	r.fr.f.notes.book.wg.Wait()
}

func (r *nativeRig) register(extra string) map[string]any {
	r.t.Helper()
	code, m := post(r.t, r.own.URL+"/push/native", `{"endpoint":"`+r.ep+`","device":"Fyr on desk"`+extra+`}`)
	if code != 200 {
		r.t.Fatalf("register: %d %v", code, m)
	}
	r.ep = m["endpoint"].(string)
	return m
}

func (r *nativeRig) listen() {
	r.t.Helper()
	s, err := http.Get(r.own.URL + "/push/native/stream?endpoint=" + r.ep)
	if err != nil || s.StatusCode != 200 {
		r.t.Fatalf("stream: %v %v", s, err)
	}
	r.t.Cleanup(func() { s.Body.Close() })
	r.stop = func() { s.Body.Close() }
	go func() {
		sc := bufio.NewScanner(s.Body)
		for sc.Scan() {
			var m map[string]any
			if json.Unmarshal(sc.Bytes(), &m) == nil {
				r.mu.Lock()
				r.got = append(r.got, m)
				r.mu.Unlock()
			}
		}
	}()
}

func (r *nativeRig) lines(kind string) (out []map[string]any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, m := range r.got {
		if k, _ := m["type"].(string); k == kind {
			out = append(out, m)
		}
	}
	return out
}

// nth waits for the nth line of a kind ("" is a notification).
func (r *nativeRig) nth(kind string, n int) map[string]any {
	r.t.Helper()
	eventually(r.t, fmt.Sprintf("line %d of kind %q", n, kind), func() bool { return len(r.lines(kind)) >= n })
	return r.lines(kind)[n-1]
}

func (r *nativeRig) press(notice any, action, cmd, text string) (int, map[string]any) {
	r.t.Helper()
	b, _ := json.Marshal(map[string]any{"endpoint": r.ep, "notice": notice, "action": action, "commandId": cmd, "text": text})
	return post(r.t, r.own.URL+"/push/native/act", string(b))
}

func (r *nativeRig) want(m map[string]any, code, word string) {
	r.t.Helper()
	if m["code"] != code || !strings.Contains(fmt.Sprint(m["word"]), word) || m["ok"] != (code == codeDone) {
		r.t.Fatalf("press: %v, want %s %q", m, code, word)
	}
}

// thread makes a thread the front follows.
func (r *nativeRig) thread(name string) string {
	r.t.Helper()
	reply := r.host.eng.Command(api.Cmd{CommandID: name, Action: "thread.create", Args: core.Args{"cwd": "/tmp", "text": name}})
	if !reply.OK {
		r.t.Fatal(reply)
	}
	eventually(r.t, "the thread on the front", func() bool { return r.fr.frontAttention(reply.ThreadID) != "" })
	return reply.ThreadID
}

func (r *nativeRig) patch(id string, fn func(*core.Thread, time.Time)) {
	coretest.Patch(r.host.eng, id, func(th *core.Thread, now time.Time) []core.Event { fn(th, now); return nil })
}

func colour(id string) core.Decision {
	return core.Decision{ID: id, Kind: core.DecisionAsk, Async: true, Questions: []core.Question{{Question: "Which colour?",
		Options: []core.Option{{Label: "Red"}, {Label: "Green", Recommended: true}}}}}
}

func (r *nativeRig) ask(id, decision string) {
	r.patch(id, func(th *core.Thread, now time.Time) { core.DecisionOpened(th, colour(decision)) })
}

func (r *nativeRig) mergeAsk(id, risk, head string) {
	const url = "https://github.com/acme/app/pull/12"
	r.patch(id, func(th *core.Thread, now time.Time) {
		th.Changes = []core.Change{{ID: "c1", Title: "Add login", Phase: core.PhaseReview,
			PR: &core.PR{URL: url, Repo: "acme/app", Number: 12, State: core.PROpen, Checks: core.ChecksPass, Head: head, MergeState: "CLEAN"}}}
		core.DecisionOpened(th, core.Decision{ID: "m1", Kind: core.DecisionEffect, CreatedAt: now, Effect: &core.EffectReq{Action: core.FyrMerge,
			Args: map[string]any{"pr": url, "head": head, "change": "c1"}, Brief: &core.MergeBrief{What: "Login works", Risk: risk}}})
	})
}

func actionIDs(m map[string]any) (out []string) {
	as, _ := m["actions"].([]any)
	for _, a := range as {
		out = append(out, a.(map[string]any)["id"].(string))
	}
	return out
}

func (r *nativeRig) decisions(id string) int {
	var d api.Thread
	getDoc(r.t, r.host.hs.URL+"/api/threads/"+id, &d)
	return len(d.Decisions)
}

func TestANotificationAnswersAQuestion(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register(`,"offers":1`)
	r.listen()
	id := r.thread("colours")
	r.ask(id, "d1")
	n := r.nth("", 1)
	if got := actionIDs(n); !slices.Equal(got, []string{"answer1", "answer2", "snooze"}) || n["complete"] != true || n["reply"] == nil || n["private"] != "Something waits for you" {
		t.Fatalf("offer: %v", n)
	}
	if code, _ := r.press(n["notice"], "merge", "x", ""); code != 400 {
		t.Fatalf("an action that was not offered: %d", code)
	}
	if code, _ := r.press(n["notice"], "answer2", "", ""); code != 400 {
		t.Fatalf("a press with no commandId: %d", code)
	}
	_, m := r.press(n["notice"], "answer2", "c1", "")
	r.want(m, codeDone, "Answered: Green")
	if r.decisions(id) != 0 {
		t.Fatal("the question is still open")
	}
	_, m = r.press(n["notice"], "answer2", "c1", "") // the app did not hear the answer
	r.want(m, codeDone, "Answered: Green")
	_, m = r.press(n["notice"], "answer1", "c2", "")
	r.want(m, codeHandled, "Answered: Green")
	if w := r.nth("withdraw", 1); w["notice"] != n["notice"] || w["ref"] != "id-a/"+id {
		t.Fatalf("withdraw: %v", w)
	}
	// the audit line
	evs, _ := r.host.eng.Events(id, 0, 200)
	found := false
	for _, ev := range evs {
		found = found || strings.Contains(string(ev.Data), `"origin":"notification"`)
	}
	if !found {
		t.Fatal("no event says it came from a notification")
	}
	r.host.focusMu.Lock()
	defer r.host.focusMu.Unlock()
	if len(r.host.actors) != 1 || !strings.Contains(r.host.actors[0], "no-sign-in") {
		t.Fatalf("the press names its device: %q", r.host.actors)
	}
}

func TestANotificationIsWithdrawnWhenAnsweredElsewhere(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register(`,"offers":1`)
	r.listen()
	id := r.thread("elsewhere")
	r.ask(id, "d1")
	n := r.nth("", 1)
	if rep := r.host.eng.Command(api.Cmd{CommandID: "phone", Action: "thread.answer", ThreadID: id, Args: core.Args{"decisionId": "d1", "answers": map[string]any{"Which colour?": "Blue"}}}); !rep.OK {
		t.Fatal(rep)
	}
	if w := r.nth("withdraw", 1); w["notice"] != n["notice"] {
		t.Fatalf("withdraw: %v", w)
	}
	eventually(t, "the word of the answer", func() bool {
		_, m := r.press(n["notice"], "answer1", "late", "")
		return m["code"] == codeHandled && m["word"] == "Answered: Blue"
	})
}

// A restart between the notification and the press, and one between the press
// and its answer.
func TestAPressAfterARestart(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register(`,"offers":1`)
	r.listen()
	id, other := r.thread("restart"), r.thread("handled while down")
	r.ask(id, "d1")
	n := r.nth("", 1)
	r.ask(other, "d2")
	n2 := r.nth("", 2)
	r.down()
	r.patch(other, func(th *core.Thread, _ time.Time) { th.Decisions = nil })
	r.mu.Lock()
	r.got = nil
	r.mu.Unlock()
	r.start()
	r.listen()
	if w := r.nth("withdraw", 1); w["notice"] != n2["notice"] {
		t.Fatalf("handled while fyrd was down: %v", w)
	}
	// The press reached the host, and fyrd stopped before it heard so.
	f := r.fr.f
	p := pressOf(mustNotice(t, f, n["notice"]), "answer1", "", true, time.Now())
	f.notes.book.tried(n["notice"].(string), noticeTry{Action: "answer1", Command: "c9", Args: p.args, Word: p.word}, time.Now())
	if rep := r.host.eng.Command(api.Cmd{CommandID: "c9", Action: p.kind, ThreadID: id, Args: core.Args(p.args)}); !rep.OK {
		t.Fatal(rep)
	}
	r.down()
	r.start()
	_, m := r.press(n["notice"], "answer1", "another-id", "")
	r.want(m, codeDone, "Answered: Red")
}

func mustNotice(t *testing.T, f *Front, id any) notice {
	t.Helper()
	n, ok := f.notes.book.get(id.(string))
	if !ok {
		t.Fatalf("no notice %v", id)
	}
	return n
}

func TestAMergeFromANotificationIsBoundToItsHead(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register(`,"offers":1`)
	r.listen()
	id := r.thread("merge")
	r.mergeAsk(id, core.RiskLow, headA)
	n := r.nth("", 1)
	if got := actionIDs(n); !slices.Equal(got, []string{"merge", "notNow", "open"}) || n["complete"] != true || n["reply"] != nil {
		t.Fatalf("offer: %v", n)
	}
	// The branch moves, and the front has not heard it: the host refuses.
	old := mustNotice(t, r.fr.f, n["notice"])
	r.patch(id, func(th *core.Thread, _ time.Time) {
		th.Changes[0].PR.Head = headB
		th.Decisions[0].Effect.Args["head"] = headB
	})
	p := pressOf(old, actMerge, "", true, time.Now())
	if rep := r.host.eng.Command(api.Cmd{CommandID: "stale", Action: p.kind, ThreadID: id, Args: core.Args(p.args)}); rep.OK || rep.Status != 409 || rep.Error != core.HeadNotSeen {
		t.Fatalf("a merge of another head: %+v", rep)
	}
	_, m := r.press(n["notice"], "merge", "c1", "")
	r.want(m, codeChanged, core.HeadNotSeen)
	if r.decisions(id) != 1 {
		t.Fatal("the ask was answered")
	}
	r.nth("withdraw", 1)
}

func TestANotificationMerges(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register(`,"offers":1`)
	r.listen()
	id := r.thread("merge")
	r.mergeAsk(id, core.RiskLow, headA)
	n := r.nth("", 1)
	_, m := r.press(n["notice"], "merge", "c1", "")
	r.want(m, codeDone, "Merging #12")
	if r.decisions(id) != 0 {
		t.Fatal("the ask is still open")
	}
}

func TestAReadOnlyClientsNotifications(t *testing.T) {
	t.Parallel()
	a, err := session.Open(&memKV{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, win := a.Mint(session.HowLocal, "Fyr on desk")
	r := newNativeRig(t, a)
	if m := r.register(`,"offers":1`); m["signedIn"] != false {
		t.Fatalf("an app with no cookie: %v", m)
	}
	r.listen()
	id := r.thread("locked")
	r.ask(id, "d1")
	n := r.nth("", 1)
	_, m := r.press(n["notice"], "answer1", "c1", "")
	r.want(m, codeLocked, "not signed in")
	if m := r.register(`,"offers":1,"cookie":"` + tok + `"`); m["signedIn"] != true {
		t.Fatalf("with its window's cookie: %v", m)
	}
	if m := r.register(`,"offers":1`); m["signedIn"] != true {
		t.Fatalf("the tie is not kept: %v", m)
	}
	if _, err := a.SetReadOnly(win.Client(), true, "test"); err != nil {
		t.Fatal(err)
	}
	_, m = r.press(n["notice"], "answer1", "c2", "")
	r.want(m, codeLocked, "read-only")
	if r.decisions(id) != 1 {
		t.Fatal("a locked client answered")
	}
	_, m = r.press(n["notice"], "snooze", "c3", "") // its own view
	r.want(m, codeDone, "Snoozed until")
	a.Revoke(win.ID, "test")
	if _, ok := r.fr.f.nativePrincipal(r.ep); ok {
		t.Fatal("a signed-out client still acts")
	}
}

func TestAPressWhileTheHostIsAway(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register(`,"offers":1`)
	r.listen()
	id := r.thread("away")
	r.ask(id, "d1")
	n := r.nth("", 1)
	r.host.setDown(true)
	// Before the front notices, nobody knows whether the press arrived; after,
	// nothing is sent. The same press works when the host is back.
	eventually(t, "offline", func() bool {
		_, m := r.press(n["notice"], "answer1", "c1", "")
		if m["code"] != codeOffline && m["code"] != codeUnsure {
			t.Fatalf("press: %v", m)
		}
		return m["code"] == codeOffline
	})
	r.host.setDown(false)
	eventually(t, "the host back", func() bool {
		_, m := r.press(n["notice"], "answer1", "c1", "")
		return m["code"] == codeDone
	})
}

// An app from before the offers gets the lines it always got.
func TestAnOlderAppGetsNoNewLines(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register("")
	r.listen()
	id := r.thread("old")
	r.ask(id, "d1")
	n := r.nth("", 1)
	for _, k := range []string{"notice", "actions", "reply", "complete", "private"} {
		if _, has := n[k]; has {
			t.Errorf("an older app got %s", k)
		}
	}
	r.patch(id, func(th *core.Thread, _ time.Time) { th.Decisions = nil })
	r.ask(r.thread("second"), "d2")
	r.nth("", 2)
	if len(r.lines("withdraw"))+len(r.lines("waiting")) != 0 {
		t.Fatalf("lines it does not know: %v", r.got)
	}
}

func TestTheListOfWhatWaits(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register(`,"offers":1`)
	r.listen()
	if w := r.nth("waiting", 1); w["count"] != 0.0 || w["rows"] == nil {
		t.Fatalf("the list at connect: %v", w)
	}
	merge, asks := r.thread("merges"), r.thread("asks")
	r.mergeAsk(merge, core.RiskHigh, headA)
	r.ask(asks, "d1")
	last := func() map[string]any { ws := r.lines("waiting"); return ws[len(ws)-1] }
	eventually(t, "two rows", func() bool { return last()["count"] == 2.0 })
	rows := last()["rows"].([]any)
	first, second := rows[0].(map[string]any), rows[1].(map[string]any)
	if first["ref"] != "id-a/"+asks || first["move"] != "1 question" || first["subject"] != "Which colour?" {
		t.Fatalf("the question comes first: %v", first)
	}
	if second["ref"] != "id-a/"+merge || second["move"] != "Merge #12" || second["subject"] != "High risk: Login works" {
		t.Fatalf("the merge: %v", second)
	}
	r.patch(asks, func(th *core.Thread, _ time.Time) { th.Decisions = nil })
	eventually(t, "one row", func() bool { return last()["count"] == 1.0 })
}

// What each situation offers (decision 0057, section 2).
func TestOffersBySituation(t *testing.T) {
	t.Parallel()
	thread := func(st core.State, g core.Group, ds ...core.Decision) api.Thread {
		return api.Thread{Thread: &core.Thread{ID: "t1", Decisions: ds}, Attention: core.Attention{State: st, Group: g}}
	}
	opts := func(n int, label string) []core.Option {
		var out []core.Option
		for i := range n {
			out = append(out, core.Option{Label: fmt.Sprint(label, i)})
		}
		return out
	}
	q := func(multi bool, ps []core.Option) core.Question {
		return core.Question{Question: "Q" + fmt.Sprint(len(ps)), Options: ps, MultiSelect: multi}
	}
	one := func(qs ...core.Question) core.Decision {
		return core.Decision{ID: "d", Kind: core.DecisionAsk, Questions: qs}
	}
	merge := func(edit func(*core.PR, *core.EffectReq)) api.Thread {
		pr := &core.PR{URL: "https://github.com/acme/app/pull/12", Number: 12, State: core.PROpen, Checks: core.ChecksPass, Head: headA}
		e := &core.EffectReq{Action: core.FyrMerge, Args: map[string]any{"pr": pr.URL, "head": headA}, Brief: &core.MergeBrief{What: "x", Risk: core.RiskLow}}
		if edit != nil {
			edit(pr, e)
		}
		d := thread(core.Asking, core.GroupApprove, core.Decision{ID: "m", Kind: core.DecisionEffect, Effect: e})
		d.Changes = []api.ChangeView{{Change: core.Change{ID: "c", PR: pr}}}
		return d
	}
	look := []string{"open", "notNow"}
	pinned := thread(core.Done, "")
	now := time.Now()
	pinned.PinnedAt = &now
	for name, c := range map[string]struct {
		d        api.Thread
		old      bool // a host that does not check the head
		want     []string
		complete bool
		reply    bool
	}{
		"four options":        {d: thread(core.Asking, core.GroupAnswer, one(q(false, opts(4, "o")))), want: []string{"answer1", "answer2", "answer3", "answer4", "snooze"}, complete: true, reply: true},
		"five options":        {d: thread(core.Asking, core.GroupAnswer, one(q(false, opts(5, "o")))), want: []string{"open", "snooze"}, reply: true},
		"a long option":       {d: thread(core.Asking, core.GroupAnswer, one(q(false, opts(2, strings.Repeat("å", 30))))), want: []string{"open", "snooze"}, reply: true},
		"no options":          {d: thread(core.Asking, core.GroupAnswer, one(q(false, nil))), want: []string{"open", "snooze"}, reply: true},
		"several to tick":     {d: thread(core.Asking, core.GroupAnswer, one(q(true, opts(2, "o")))), want: []string{"open"}},
		"two questions":       {d: thread(core.Asking, core.GroupAnswer, one(q(false, opts(2, "o")), q(false, opts(3, "o")))), want: []string{"open"}},
		"a tool approval":     {d: thread(core.Asking, core.GroupApprove, core.Decision{ID: "a", Kind: core.DecisionApproval, Tool: "Bash"}), want: []string{"open"}},
		"another effect":      {d: thread(core.Asking, core.GroupApprove, core.Decision{ID: "a", Kind: core.DecisionEffect, Effect: &core.EffectReq{Action: "fyr.deploy"}}), want: []string{"open"}},
		"a low risk merge":    {d: merge(nil), want: []string{"merge", "notNow", "open"}, complete: true},
		"on an older host":    {d: merge(nil), old: true, want: look},
		"medium risk":         {d: merge(func(_ *core.PR, e *core.EffectReq) { e.Brief.Risk = core.RiskMedium }), want: look},
		"no brief":            {d: merge(func(_ *core.PR, e *core.EffectReq) { e.Brief = nil }), want: look},
		"sensitive":           {d: merge(func(_ *core.PR, e *core.EffectReq) { e.Args["sensitive"] = "production" }), want: look},
		"a sensitive path":    {d: merge(func(_ *core.PR, e *core.EffectReq) { e.Facts = &core.MergeFacts{Sensitive: []string{"x"}} }), want: look},
		"CI still runs":       {d: merge(func(p *core.PR, _ *core.EffectReq) { p.Checks = core.ChecksPending }), want: look},
		"CI on another head":  {d: merge(func(p *core.PR, _ *core.EffectReq) { p.Head = headB }), want: look},
		"finished":            {d: thread(core.Done, ""), want: []string{"settle", "open"}, complete: true, reply: true},
		"finished and pinned": {d: pinned, want: []string{"open"}, reply: true},
		"stopped":             {d: thread(core.Done, core.GroupStopped), want: []string{"open"}, reply: true},
		"an offer to settle":  {d: thread(core.Blocked, core.GroupSettle), want: []string{"settle", "open"}, complete: true, reply: true},
		"a command to run":    {d: thread(core.Blocked, core.GroupApprove), want: []string{"open"}},
		"failed":              {d: thread(core.Failed, core.GroupUnblock), want: []string{"open"}},
	} {
		o := offerFor(c.d, !c.old)
		var ids []string
		for _, a := range o.offer.Actions {
			ids = append(ids, a.ID)
		}
		if !slices.Equal(ids, c.want) || o.offer.Complete != c.complete || (o.offer.Reply != nil) != c.reply {
			t.Errorf("%s: %v complete %v reply %v", name, ids, o.offer.Complete, o.offer.Reply != nil)
		}
	}
}

// The question is answered after the push was made and before its notice is
// kept: no frame closes it, so the front looks again, and sends nothing.
func TestAnOfferHandledBeforeItIsKept(t *testing.T) {
	t.Parallel()
	r := newNativeRig(t, nil)
	r.register(`,"offers":1`)
	id := r.thread("race")
	stale := api.Thread{Thread: &core.Thread{ID: id, Decisions: []core.Decision{colour("d1")}}, Attention: core.Attention{State: core.Asking}}
	o := r.fr.f.notes.offer("a", "id-a", stale, offerFor)
	if o == nil || o.Live() {
		t.Fatalf("the offer of an answered question stands: %+v", o)
	}
}

// One host's threads read at the start keep the inbox's order; a row that comes
// later goes last in its group, whatever its thread's own time.
func TestAWaitingRowKeepsItsPlace(t *testing.T) {
	t.Parallel()
	var w waitingList
	l := &link{}
	t0 := time.Date(2026, 12, 31, 9, 0, 0, 0, time.UTC)
	at := func(rows []waitingRow, now time.Time) []time.Duration {
		w.place(rows, map[*link]bool{l: true}, now)
		var out []time.Duration
		for _, r := range rows {
			out = append(out, r.at.Sub(t0))
		}
		return out
	}
	row := func(ref string, g core.Group, m int) waitingRow {
		return waitingRow{Ref: ref, group: g, at: t0.Add(time.Duration(m) * time.Minute)}
	}
	at([]waitingRow{row("a", core.GroupAnswer, 1), row("b", core.GroupAnswer, 2)}, t0.Add(5*time.Minute))
	got := at([]waitingRow{row("a", core.GroupAnswer, 7), row("b", core.GroupApprove, 2), row("c", core.GroupAnswer, 0)}, t0.Add(9*time.Minute))
	if want := []time.Duration{time.Minute, 9 * time.Minute, 9 * time.Minute}; !slices.Equal(got, want) {
		t.Fatalf("places: %v, want %v", got, want)
	}
}
