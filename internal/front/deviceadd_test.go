package front

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/httpguard"
)

// V0.device-add-origin: fyr device add links a phone to an HTTPS origin it can
// reach (the LAN one, else Tailscale Serve's), and says so when there is none
// instead of handing out a loopback link as if a phone could open it.
func TestDeviceAddLinksWhereAPhoneReaches(t *testing.T) {
	t.Parallel()
	type out struct {
		URL       string
		Reachable bool
		Note      string
	}
	add := func(f *Front) out {
		t.Helper()
		resp := serveOne(f.OwnerHandler("http://fyr.localhost:7777"), httptest.NewRequest("POST", "http://owner/device/add", strings.NewReader(`{"name":"phone"}`)))
		var o out
		if err := json.NewDecoder(resp.Body).Decode(&o); err != nil || resp.StatusCode != 200 {
			t.Fatalf("device add: %d %v", resp.StatusCode, err)
		}
		return o
	}
	for _, c := range []struct {
		name, lan, serve, want string
	}{
		{"Serve only", "", "https://desk.tail-test.ts.net:7443", "https://desk.tail-test.ts.net:7443/auth/once#"},
		{"LAN first", "https://desk.lan:7778", "https://desk.tail-test.ts.net:7443", "https://desk.lan:7778/auth/once#"},
	} {
		f, _ := authFront(t)
		f.SetLANOrigin(c.lan)
		f.SetServeOrigin(c.serve)
		if o := add(f); !strings.HasPrefix(o.URL, c.want) || !o.Reachable || o.Note != "" {
			t.Errorf("%s: %+v, want a link on %s", c.name, o, c.want)
		}
	}
	f, _ := authFront(t)
	o := add(f)
	if o.Reachable || !strings.Contains(o.Note, "fyr device approve CODE") || !strings.Contains(o.Note, "The phone") {
		t.Errorf("no phone origin: %+v, want reachable false and a note", o)
	}
}

func TestLocalHost(t *testing.T) {
	t.Parallel()
	for h, want := range map[string]bool{
		"fyr.localhost:7777": true, "localhost": true, "127.0.0.1:7777": true, "[::1]:7777": true,
		"desk.tail-test.ts.net:7443": false, "192.168.1.5:7778": false, "example.com": false,
	} {
		if got := httpguard.LocalHost(h); got != want {
			t.Errorf("LocalHost(%q) = %v, want %v", h, got, want)
		}
	}
}
