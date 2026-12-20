package front

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// V0.owner-host-busy: GET /host/busy on the owner socket says what runs on
// this host, with no session and whatever the auth modes; a front with no
// host has no such route.
func TestOwnerHostBusy(t *testing.T) {
	busy := HostBusy{Runs: 2, Tasks: 1, Deploy: true}
	f := New(Options{Name: "desk", HostBusy: func() HostBusy { return busy }}, nil)
	srv := httptest.NewServer(f.OwnerHandler("http://fyr.localhost:7777"))
	t.Cleanup(srv.Close)
	get := func() (int, map[string]any) {
		t.Helper()
		resp, err := http.Get(srv.URL + "/host/busy")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	if code, out := get(); code != 200 || out["runs"] != 2.0 || out["tasks"] != 1.0 || out["deploy"] != true {
		t.Fatalf("busy: %d %v", code, out)
	}
	busy = HostBusy{}
	if code, out := get(); code != 200 || out["runs"] != 0.0 || out["tasks"] != 0.0 || out["deploy"] != false {
		t.Fatalf("idle: %d %v", code, out)
	}

	bare := httptest.NewServer(New(Options{Name: "front"}, nil).OwnerHandler("http://fyr.localhost:7777"))
	t.Cleanup(bare.Close)
	resp, err := http.Get(bare.URL + "/host/busy")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 404 {
		t.Fatalf("a front with no host: %d, want 404", resp.StatusCode)
	}
}
