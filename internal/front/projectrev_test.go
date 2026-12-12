// V0.front-project-rev: the host sends a project's frames from concurrent
// writes in any order; the front keeps the copy with the higher rev.
package front

import (
	"context"
	"testing"
)

func frontProject(t *testing.T, f *Front, l *link, id string) map[string]any {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, p := range l.projects {
		if p["id"] == id {
			return p
		}
	}
	t.Fatalf("no project %s in the front's copy", id)
	return nil
}

func TestProjectFrameOlderRevKeepsNewer(t *testing.T) {
	t.Parallel()
	f := New(Options{}, []HostConfig{{URL: "http://127.0.0.1:1"}})
	l := f.all()[0]
	conn := map[string]map[string]any{}
	f.load(l, map[string]any{"projects": []any{map[string]any{"id": "p1", "rev": int64(1)}}})

	// The group write's copy (rev 3) arrives before an older write's (rev 2).
	f.apply(context.Background(), l, conn, "project", []byte(`{"id":"p1","rev":3,"groupId":"g_acme"}`))
	f.apply(context.Background(), l, conn, "project", []byte(`{"id":"p1","rev":2}`))
	if p := frontProject(t, f, l, "p1"); p["groupId"] != "g_acme" {
		t.Fatalf("an older frame replaced the newer copy: %v", p)
	}

	// A newer frame still replaces it, and so does one of the same rev.
	f.apply(context.Background(), l, conn, "project", []byte(`{"id":"p1","rev":4,"groupId":""}`))
	if p := frontProject(t, f, l, "p1"); p["groupId"] != "" {
		t.Fatalf("a newer frame was dropped: %v", p)
	}

	// A snapshot loaded beside the live stream (a stalled host) keeps the
	// newer copy the stream brought, and drops what the snapshot lacks.
	f.load(l, map[string]any{"projects": []any{map[string]any{"id": "p1", "rev": int64(3), "groupId": "g_acme"}, map[string]any{"id": "p2", "rev": int64(3)}}})
	if p := frontProject(t, f, l, "p1"); p["groupId"] != "" {
		t.Fatalf("an older snapshot replaced the newer copy: %v", p)
	}
	frontProject(t, f, l, "p2")
	f.load(l, map[string]any{"projects": []any{map[string]any{"id": "p2", "rev": int64(5)}}})
	f.mu.Lock()
	n := len(l.projects)
	f.mu.Unlock()
	if n != 1 {
		t.Fatalf("a project the snapshot lacks was kept: %d projects", n)
	}
}
