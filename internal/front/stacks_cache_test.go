package front

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/meros/fyr/internal/stream"
)

func TestFrontCachesStacksAndLiveSlotsFrames(t *testing.T) {
	t.Parallel()
	f := New(Options{ID: "front-a", Name: "front-a"}, []HostConfig{{Name: "host-a", URL: "http://127.0.0.1:1"}})
	l := f.all()[0]
	f.load(l, map[string]any{
		"host":   "host-a",
		"hostId": "h_a",
		"stacks": []any{map[string]any{"id": "stk_1", "name": "acme"}},
		"liveSlots": []any{map[string]any{
			"stackId":     "stk_1",
			"workspaceId": "goal_1",
			"heads":       map[string]any{"p_1": "abc123"},
		}},
		"threads":  []any{},
		"projects": []any{},
	})

	// Update stacks and liveSlots through SSE frames.
	conn := map[string]map[string]any{}
	f.apply(context.Background(), l, conn, stream.FrameStacks, []byte(`{"stacks":[{"id":"stk_1","name":"acme v2"}]}`))
	f.apply(context.Background(), l, conn, stream.FrameLiveSlots, []byte(`{"liveSlots":[{"stackId":"stk_1","workspaceId":"goal_2","heads":{"p_1":"def456"}}]}`))

	// Offline cachedState must serve the updated stacks and liveSlots.
	f.mu.Lock()
	l.online = false
	f.mu.Unlock()
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	f.cachedState(w, req, l)
	if w.Code != 200 {
		t.Fatalf("cachedState status %d: %s", w.Code, w.Body.String())
	}
	var got struct {
		Stacks    []map[string]any `json:"stacks"`
		LiveSlots []map[string]any `json:"liveSlots"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Stacks) != 1 || got.Stacks[0]["name"] != "acme v2" {
		t.Fatalf("cached stacks = %+v", got.Stacks)
	}
	if len(got.LiveSlots) != 1 || got.LiveSlots[0]["workspaceId"] != "goal_2" {
		t.Fatalf("cached liveSlots = %+v", got.LiveSlots)
	}

	// Empty liveSlots frame clears the cached key.
	f.apply(context.Background(), l, conn, stream.FrameLiveSlots, []byte(`{"liveSlots":[]}`))
	w = httptest.NewRecorder()
	f.cachedState(w, req, l)
	got = struct {
		Stacks    []map[string]any `json:"stacks"`
		LiveSlots []map[string]any `json:"liveSlots"`
	}{}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.LiveSlots) != 0 {
		t.Fatalf("expected cleared liveSlots, got %+v", got.LiveSlots)
	}
}
