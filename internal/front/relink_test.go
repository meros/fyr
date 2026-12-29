package front

// V0.front-relink: the clients get what a host changed while the front's link
// to it was broken, also when the host never showed as offline.

import (
	"encoding/json"
	"fmt"
	"testing"

	"github.com/meros/fyr/internal/stream"
)

func relinkState(threads []any, more map[string]any) map[string]any {
	st := map[string]any{"host": "host-a", "hostId": "h_a", "threads": threads,
		"profiles": []any{map[string]any{"id": "claude"}},
		"projects": []any{map[string]any{"id": "p1", "rev": 1, "name": "acme"}, map[string]any{"id": "p2", "rev": 1}},
		"goals":    []any{map[string]any{"id": "g1", "title": "one"}}}
	for k, v := range more {
		st[k] = v
	}
	// As it comes from the host: decoded JSON.
	b, _ := json.Marshal(st)
	out, _ := decode(b)
	return out
}

func relinkThread(id string, rev int, title string) any {
	return map[string]any{"id": id, "rev": rev, "title": title}
}

// frames reads what was sent to a client; open is false when its stream ended.
func frames(ch chan stream.Frame) (got map[string][]map[string]any, open bool) {
	got = map[string][]map[string]any{}
	for {
		select {
		case fr, ok := <-ch:
			if !ok {
				return got, false
			}
			m, _ := decode(fr.Data)
			got[fr.Event] = append(got[fr.Event], m)
		default:
			return got, true
		}
	}
}

func relinkFront(t *testing.T) (*Front, *link, chan stream.Frame) {
	t.Helper()
	f := New(Options{ID: "front-a", Name: "front-a"}, []HostConfig{{Name: "host-a", URL: "http://127.0.0.1:1"}})
	l := f.all()[0]
	f.load(l, relinkState([]any{relinkThread("t1", 1, "old"), relinkThread("t2", 1, "same")}, nil))
	ch := f.hub.Subscribe()
	t.Cleanup(func() { f.hub.Unsubscribe(ch) })
	return f, l, ch
}

func TestRelinkSendsWhatChanged(t *testing.T) {
	t.Parallel()
	f, l, ch := relinkFront(t)
	f.load(l, relinkState([]any{relinkThread("t1", 2, "new"), relinkThread("t2", 1, "same"), relinkThread("t3", 3, "made")}, map[string]any{
		"projects": []any{map[string]any{"id": "p1", "rev": 2, "name": "acme two"}},
		"goals":    []any{map[string]any{"id": "g1", "title": "two"}},
		"stacks":   []any{map[string]any{"id": "s1"}},
		"profiles": []any{map[string]any{"id": "other"}},
	}))
	got, open := frames(ch)
	if !open {
		t.Fatal("the stream was ended for a small change")
	}
	titles := map[any]any{}
	for _, m := range got["thread"] {
		if m["host"] != "h_a" {
			t.Errorf("a thread frame names host %v", m["host"])
		}
		titles[m["id"]] = m["title"]
	}
	if fmt.Sprint(titles) != "map[t1:new t3:made]" {
		t.Errorf("threads sent: %v", titles)
	}
	ps := map[any]any{}
	for _, m := range got["project"] {
		ps[m["id"]] = m["name"]
		if m["deleted"] == true {
			ps[m["id"]] = "gone"
		}
	}
	if fmt.Sprint(ps) != "map[p1:acme two p2:gone]" {
		t.Errorf("projects sent: %v", ps)
	}
	if g := got["goals"]; len(g) != 1 || fmt.Sprint(g[0]["goals"]) != "[map[id:g1 title:two]]" || g[0]["host"] != "h_a" {
		t.Errorf("goals sent: %v", g)
	}
	if s := got["stacks"]; len(s) != 1 || fmt.Sprint(s[0]["stacks"]) != "[map[id:s1]]" {
		t.Errorf("stacks sent: %v", s)
	}
	if p := got["profiles"]; len(p) != 1 || fmt.Sprint(p[0]["profiles"]) != "[map[id:other]]" {
		t.Errorf("profiles sent: %v", p)
	}
	// A list that is gone goes out empty.
	f.load(l, relinkState([]any{relinkThread("t1", 2, "new"), relinkThread("t2", 1, "same"), relinkThread("t3", 3, "made")}, map[string]any{
		"projects": []any{map[string]any{"id": "p1", "rev": 2, "name": "acme two"}}, "goals": nil}))
	got, _ = frames(ch)
	if g, s := got["goals"], got["stacks"]; len(g) != 1 || len(s) != 1 || fmt.Sprint(g[0]["goals"], s[0]["stacks"]) != "[] []" || len(got["thread"]) != 0 {
		t.Errorf("after the lists went: %v", got)
	}
}

func TestRelinkWithNoChangeSendsNoRecord(t *testing.T) {
	t.Parallel()
	f, l, ch := relinkFront(t)
	f.load(l, relinkState([]any{relinkThread("t1", 1, "old"), relinkThread("t2", 1, "same")}, nil))
	got, open := frames(ch)
	if !open || len(got["thread"])+len(got["project"])+len(got["goals"]) != 0 {
		t.Errorf("open %v, sent %v", open, got)
	}
}

// What no frame can say, or too much of it, ends the streams: a client reads
// again when it opens the next one.
func TestRelinkEndsTheStreamsWhenFramesCannotSayIt(t *testing.T) {
	t.Parallel()
	same := []any{relinkThread("t1", 1, "old"), relinkThread("t2", 1, "same")}
	many := append([]any{}, same...)
	for i := range maxRelinkThreads + 1 {
		many = append(many, relinkThread(fmt.Sprintf("n%d", i), 5, "x"))
	}
	for name, st := range map[string]map[string]any{
		"a thread is gone": relinkState(same[:1], nil),
		"other actions":    relinkState(same, map[string]any{"actions": []any{map[string]any{"name": "other"}}}),
		"many threads":     relinkState(many, nil),
	} {
		f, l, ch := relinkFront(t)
		f.load(l, st)
		if _, open := frames(ch); open {
			t.Errorf("%s: the stream stayed open", name)
		}
	}
}

// Attention can move with the clock, under the same rev.
func TestRelinkSendsAttentionUnderTheSameRev(t *testing.T) {
	t.Parallel()
	f, l, ch := relinkFront(t)
	f.load(l, relinkState([]any{map[string]any{"id": "t1", "rev": 1, "attention": map[string]any{"state": "done"}}, relinkThread("t2", 1, "same")}, nil))
	if got, _ := frames(ch); len(got["thread"]) != 1 || got["thread"][0]["id"] != "t1" {
		t.Errorf("sent %v", got["thread"])
	}
}

// A host that showed as offline needs none of it: its return makes the clients
// read its state.
func TestReturnFromOfflineSendsNoFrames(t *testing.T) {
	t.Parallel()
	f, l, ch := relinkFront(t)
	f.setOffline(l, nil)
	f.load(l, relinkState([]any{relinkThread("t1", 2, "new")}, nil))
	got, open := frames(ch)
	if !open || len(got["thread"]) != 0 || len(got["hosts"]) != 2 {
		t.Errorf("open %v, sent %v", open, got)
	}
}
