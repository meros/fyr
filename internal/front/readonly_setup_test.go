package front

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/meros/fyr/internal/session"
)

// V0.readonly-reopens-setup: the owner socket's read-only switch, pressed on a
// client the roster made read-only already, opens the unlock setup window
// again, says when it ends, and the device list shows it.
func TestOwnerReadOnlyAgainOpensTheSetupWindow(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 21, 20, 0, 0, 0, time.UTC)
	st, err := session.Open(kv{}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	_, d := st.MintFor(session.HowTailnet, "Chrome on Android", "n1", "")
	st.SyncReadOnly(func() []session.Switch { return []session.Switch{{ID: d.Client(), Name: "phone", On: true}} })
	now = now.Add(session.EnrolFor) // that window has ended
	f := New(Options{Name: "desk", BuildID: "b", Auth: st}, nil)
	h := f.OwnerHandler("http://fyr.localhost:7777")

	body, _ := json.Marshal(map[string]any{"id": d.Client(), "on": true})
	resp := serveOne(h, httptest.NewRequest("POST", "http://owner/device/readonly", bytes.NewReader(body)))
	var got struct {
		OK               bool
		UnlockSetupUntil time.Time
	}
	json.NewDecoder(resp.Body).Decode(&got)
	want := now.Add(session.EnrolFor)
	if resp.StatusCode != 200 || !got.OK || !got.UnlockSetupUntil.Equal(want) {
		t.Fatalf("readonly on: %d %+v, want the window until %v", resp.StatusCode, got, want)
	}

	resp = serveOne(h, httptest.NewRequest("GET", "http://owner/device/list", nil))
	var list struct{ Devices []session.DeviceView }
	json.NewDecoder(resp.Body).Decode(&list)
	if len(list.Devices) != 1 || !list.Devices[0].UnlockSetupUntil.Equal(want) {
		t.Fatalf("the list does not show the window: %+v", list.Devices)
	}
}
