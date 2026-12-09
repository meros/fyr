// V0.instant-gate-hold: a short finished foreground CLI helper is not blamed
// for a peer process's memory spike, a tiny-memory learned class is not
// hardened on a misattributed spike, and unwarranted Hard flags are demoted on
// load and when measured runs update.
package heavy

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/meros/fyr/internal/guard/resource"
)

func TestCallsCauseSkipsShortFinishedHelper(t *testing.T) {
	var c Calls
	base := time.Date(2026, 12, 9, 13, 25, 0, 0, time.UTC)

	// A long-running command is active while a 1 s helper runs and finishes.
	c.NoteCall("t_a", "tu_heavy", "tools/bundle build", false, base)
	c.NoteCall("t_a", "tu_helper", "acme-board move 42", false, base.Add(35*time.Second))
	c.Done("t_a", "tu_helper", base.Add(36*time.Second))
	if got := c.Cause("t_a", base.Add(45*time.Second)); got != "tools/bundle build" {
		t.Fatalf("Cause picked %q, want long-running heavy command", got)
	}

	// Even when the short helper straddles start, the concurrent long command wins.
	c.NoteCall("t_b", "tu_long", "tools/bundle build", false, base)
	c.Done("t_b", "tu_long", base.Add(90*time.Second))
	c.NoteCall("t_b", "tu_quick", "acme-board status", false, base.Add(44*time.Second))
	c.Done("t_b", "tu_quick", base.Add(46*time.Second))
	if got := c.Cause("t_b", base.Add(45*time.Second)); got != "tools/bundle build" {
		t.Fatalf("Cause picked %q, want concurrent long command", got)
	}

	// When an older/untracked process spikes and only a short helper ran before
	// start (or after start), Cause returns "" so the caller keeps ep.Command.
	c.NoteCall("t_c", "tu_before", "acme-board move 42", false, base.Add(35*time.Second))
	c.Done("t_c", "tu_before", base.Add(36*time.Second))
	c.NoteCall("t_c", "tu_after", "local-mark review", false, base.Add(46*time.Second))
	c.Done("t_c", "tu_after", base.Add(47*time.Second))
	if got := c.Cause("t_c", base.Add(45*time.Second)); got != "" {
		t.Fatalf("Cause blamed short helper %q instead of falling back to process command", got)
	}

	// A detached/background command that returned from Bash in 0.2 s is still a cause.
	c.NoteCall("t_d", "tu_bg", "nohup tools/worker run &", true, base.Add(10*time.Second))
	c.Done("t_d", "tu_bg", base.Add(10*time.Second+200*time.Millisecond))
	if got := c.Cause("t_d", base.Add(45*time.Second)); got != "nohup tools/worker run &" {
		t.Fatalf("detached command skipped: got %q", got)
	}

	// A quick command that was actually running at start (e.g. fast memory bomb
	// flagged by FlagNow) is still returned when no longer command exists.
	c.NoteCall("t_e", "tu_bomb", "python3 alloc.py", false, base)
	c.Done("t_e", "tu_bomb", base.Add(8*time.Second))
	if got := c.Cause("t_e", base.Add(6*time.Second)); got != "python3 alloc.py" {
		t.Fatalf("active fast bomb skipped: got %q", got)
	}
}

func TestBookSkipsHardeningTinyAndDemotesOnLoadAndUpdate(t *testing.T) {
	tiny := map[string]bool{"acme-board move": true}
	b, m, kv := newBook(t)
	b.TinyMemory = func(class string) bool { return tiny[class] }

	// Learn acme-board move as soft, then feed a misattributed 3 GB spike: it must stay soft.
	for range LearnAfter {
		b.Saw(Seen{Thread: "t_a", Command: "acme-board move 1", At: t0, Memory: 1 << 30})
	}
	if !m.Soft("acme-board move") {
		t.Fatal("not learned soft")
	}
	b.Saw(Seen{Thread: "t_b", Command: "acme-board move 2", At: t0, Memory: 3 << 30})
	if !m.Soft("acme-board move") {
		t.Fatal("tiny-memory learned class was hardened on a peer spike")
	}

	// A brand-new command whose measured runs already prove tiny memory is learned soft, not hard.
	tiny["local-mark review"] = true
	b.Saw(Seen{Thread: "t_b", Command: "local-mark review 7", At: t0, Memory: 3 << 30})
	if c := m.Class("local-mark review 7"); c != "local-mark review" || !m.Soft(c) {
		t.Fatalf("brand-new tiny command hardened: class=%q soft=%v", c, m.Soft(c))
	}

	// Load demotes an unwarranted Hard: true learned class from KV, while keeping
	// genuinely heavy learned classes and owner-added patterns intact.
	raw, _ := json.Marshal([]resource.Added{
		{Pattern: `acme-board move`, Kind: "test", Name: "acme-board move", Learned: true, Hard: true},
		{Pattern: `tools/qa smoke`, Kind: "test", Name: "tools/qa smoke", Learned: true, Hard: true},
		{Pattern: `owner-tool run`, Kind: "test", Name: "owner-tool run", Learned: false, Hard: false},
	})
	kv[addedKey] = string(raw)
	m2 := Default()
	b2 := &Book{KV: kv, Matcher: m2, TinyMemory: func(class string) bool { return tiny[class] }}
	b2.Load()
	if !m2.Soft("acme-board move") {
		t.Fatal("Book.Load did not demote hardened tiny class")
	}
	if m2.Soft("tools/qa smoke") {
		t.Fatal("Book.Load demoted a genuinely heavy hardened class")
	}
	if m2.Soft("owner-tool run") {
		t.Fatal("Book.Load touched an owner-added pattern")
	}

	// DemoteTiny(class) demotes a class once its own runs prove tiny, without touching others.
	tiny["tools/qa smoke"] = true
	if n := b2.DemoteTiny("unrelated"); n != 0 || m2.Soft("tools/qa smoke") {
		t.Fatalf("DemoteTiny touched unlisted class: n=%d soft=%v", n, m2.Soft("tools/qa smoke"))
	}
	if n := b2.DemoteTiny("tools/qa smoke"); n != 1 || !m2.Soft("tools/qa smoke") {
		t.Fatalf("DemoteTiny did not demote named class: n=%d soft=%v", n, m2.Soft("tools/qa smoke"))
	}
}
