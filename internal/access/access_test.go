package access

import "testing"

// V0.access-classes (decision 0042 rule 2): what the table does not name is
// write, and the method decides nothing.
func TestWhatIsNotInTheTableIsWrite(t *testing.T) {
	for _, c := range []struct {
		got, want Class
		what      string
	}{
		{Kind("thread.markSeen"), View, "a read mark"},
		{Kind("pr.merge"), Write, "a merge"},
		{Kind("thread.somethingNew"), Write, "a kind nobody classified"},
		{HostRoute("GET", "/api/state"), Read, "the state"},
		{HostRoute("POST", "/api/threads/t_1/files/stat"), Read, "a POST that reads"},
		{HostRoute("POST", "/api/board/visit"), View, "a POST that changes the view"},
		{HostRoute("POST", "/api/command"), ByKind, "a command"},
		{HostRoute("GET", "/api/command"), Write, "a method the route does not take"},
		{HostRoute("PUT", "/api/state"), Write, "another method on a read's path"},
		{HostRoute("GET", "/api/nothing/here"), Write, "a route nobody classified"},
		{FrontRoute("POST", "/api/front/push/prefs"), View, "this device's push prefs"},
		{FrontRoute("POST", "/api/front/peer/join"), Trust, "joining an install"},
		{FrontRoute("POST", "/api/front/auth/readonly"), Trust, "a read-only switch"},
		{Kind("front.hostId"), Trust, "trusting an install under a host's name"},
	} {
		if c.got != c.want {
			t.Errorf("%s: %s (want %s)", c.what, c.got, c.want)
		}
	}
	if Read.Allows() != true || View.Allows() != true || Write.Allows() || Trust.Allows() || ByKind.Allows() || ByHost.Allows() {
		t.Error("only read and view are allowed to a caller who may not write")
	}
	// V0.passkey-unlock (rule 5): an unlocked read-only client writes, and
	// never changes who is trusted.
	if !Read.AllowsUnlocked() || !View.AllowsUnlocked() || !Write.AllowsUnlocked() || Trust.AllowsUnlocked() || ByKind.AllowsUnlocked() || ByHost.AllowsUnlocked() {
		t.Error("an unlocked client is allowed read, view and write, never trust")
	}
}
