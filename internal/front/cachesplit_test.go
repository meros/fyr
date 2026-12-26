package front

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// splitFront is a front with one host of n threads of about 1 KB, saved once
// at t0, so it has a base.
func splitFront(t *testing.T, n int, t0 time.Time) (f *Front, l *link, main, base string) {
	t.Helper()
	dir := t.TempDir()
	f = New(Options{CacheDir: dir}, []HostConfig{{Name: "host-a", URL: "http://127.0.0.1:1"}})
	l = f.all()[0]
	for i := range n {
		f.take(l, big(i, 1, "settled"))
	}
	f.save(t0, false)
	return f, l, filepath.Join(dir, "host-a.json"), filepath.Join(dir, baseDir, "host-a.json")
}

func big(i, rev int, title string) map[string]any {
	return map[string]any{"id": fmt.Sprintf("t_%04d", i), "rev": int64(rev), "title": title, "pad": strings.Repeat("x", 1000)}
}

func stat(t *testing.T, path string) os.FileInfo {
	t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// again is a front started on the same cache.
func again(f *Front) *link {
	return New(Options{CacheDir: f.opt.CacheDir}, []HostConfig{{Name: "host-a", URL: "http://127.0.0.1:1"}}).all()[0]
}

func title(l *link, i int) any {
	d := l.raw[fmt.Sprintf("t_%04d", i)]
	if d == nil {
		return nil
	}
	return d.m()["title"]
}

// V0.front-cache-split: one changed thread of many writes that thread, not
// the cache; nothing changed writes nothing.
func TestCacheOneChangedThreadDoesNotRewriteTheRest(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	f, l, main, base := splitFront(t, 1000, t0)
	b0, m0 := stat(t, base), stat(t, main)
	if b0.Size() < 1000*1000 || m0.Size() > 4096 {
		t.Fatalf("base %d bytes, host file %d", b0.Size(), m0.Size())
	}

	f.mu.Lock()
	l.dirty = true // marked, but nothing changed
	f.mu.Unlock()
	f.save(t0.Add(time.Minute), false)
	if !os.SameFile(m0, stat(t, main)) || !os.SameFile(b0, stat(t, base)) {
		t.Fatal("an unchanged host was written")
	}

	f.take(l, big(7, 2, "working"))
	f.save(t0.Add(2*time.Minute), false)
	m1 := stat(t, main)
	if os.SameFile(m0, m1) {
		t.Fatal("the changed thread was not written")
	}
	if m1.Size() > 8192 {
		t.Fatalf("one changed thread wrote %d bytes", m1.Size())
	}
	if !os.SameFile(b0, stat(t, base)) {
		t.Fatal("one changed thread rewrote the base")
	}

	g := again(f)
	if len(g.raw) != 1000 || title(g, 7) != "working" || title(g, 8) != "settled" {
		t.Fatalf("restored %d threads, %v, %v", len(g.raw), title(g, 7), title(g, 8))
	}
	if g.settled == nil || g.settled.path != base {
		t.Fatal("a restart forgot the base, so its first save would rewrite it")
	}
}

// The base is written again once the changed threads outgrow their share,
// and a thread the host dropped does not come back from it.
func TestCacheBaseIsRewrittenWhenOutgrownAndForgetsGoneThreads(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	f, l, main, base := splitFront(t, 1000, t0)
	b0 := stat(t, base)

	f.mu.Lock()
	delete(l.raw, "t_0003")
	l.dirty = true
	f.mu.Unlock()
	f.save(t0.Add(time.Minute), false)
	if !os.SameFile(b0, stat(t, base)) {
		t.Fatal("one dropped thread rewrote the base")
	}
	if g := again(f); len(g.raw) != 999 || title(g, 3) != nil {
		t.Fatalf("a dropped thread came back: %d threads", len(g.raw))
	}

	for i := 100; i < 100+1000/baseShare+10; i++ {
		f.take(l, big(i, 2, "working"))
	}
	f.save(t0.Add(2*time.Minute), false)
	if os.SameFile(b0, stat(t, base)) || stat(t, main).Size() > 4096 {
		t.Fatal("the outgrown base was not written again")
	}
	if g := again(f); len(g.raw) != 999 || title(g, 100) != "working" {
		t.Fatalf("after the new base: %d threads, %v", len(g.raw), title(g, 100))
	}
}

// A stop between the two writes leaves a base newer than the host's file:
// the newer copy of a thread wins. A base that is gone costs only the
// settled threads, and the next save writes it again.
func TestCacheRestoresAcrossACutSaveAndALostBase(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	f, l, main, base := splitFront(t, 400, t0)
	f.take(l, big(1, 2, "older"))
	f.save(t0.Add(time.Minute), false)
	old, err := os.ReadFile(main)
	if err != nil {
		t.Fatal(err)
	}
	for i := range 100 {
		f.take(l, big(i, 3, "newer"))
	}
	f.save(t0.Add(2*time.Minute), false) // a new base
	if err := os.WriteFile(main, old, 0o600); err != nil {
		t.Fatal(err)
	}
	if g := again(f); len(g.raw) != 400 || title(g, 1) != "newer" {
		t.Fatalf("after a cut save: %d threads, %v", len(g.raw), title(g, 1))
	}

	if err := os.Remove(base); err != nil {
		t.Fatal(err)
	}
	g := again(f)
	if len(g.raw) != 1 || g.settled != nil {
		t.Fatalf("without a base: %d threads, base %v", len(g.raw), g.settled)
	}
}

// A failed write leaves nothing taken for granted: the next save writes both.
func TestCacheWritesTheBaseAgainAfterAFailure(t *testing.T) {
	t.Parallel()
	t0 := time.Date(2026, 12, 26, 8, 0, 0, 0, time.UTC)
	f, l, main, base := splitFront(t, 400, t0)
	if err := os.RemoveAll(filepath.Dir(base)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Dir(base), nil, 0o600); err != nil { // a file where the folder goes
		t.Fatal(err)
	}
	for i := range 100 {
		f.take(l, big(i, 2, "working"))
	}
	f.save(t0.Add(time.Minute), false)
	if l.settled != nil || !l.dirty {
		t.Fatal("a failed base was taken as written")
	}
	os.Remove(filepath.Dir(base))
	f.save(t0.Add(2*time.Minute), false)
	stat(t, main)
	if g := again(f); len(g.raw) != 400 || title(g, 5) != "working" {
		t.Fatalf("after the retry: %d threads", len(g.raw))
	}
}
