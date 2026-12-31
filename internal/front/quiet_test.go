package front

import (
	"net/http"
	"testing"

	"github.com/meros/fyr/internal/session"
)

// An app whose owner turned notifications off keeps its endpoint, the list and
// quick entry, and gets no notification.
func TestAQuietAppKeepsItsListAndQuickEntry(t *testing.T) {
	t.Parallel()
	a, err := session.Open(&memKV{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, _ := a.Mint(session.HowLocal, "Fyr on desk")
	r := newNativeRig(t, a)
	if m := r.register(`,"offers":1,"quiet":true,"cookie":"` + tok + `"`); m["quiet"] != true || m["signedIn"] != true {
		t.Fatalf("register: %v", m)
	}
	r.listen()
	r.nth("waiting", 1)
	id := r.thread("Pick a colour")
	r.ask(id, "d1")
	eventually(t, "the ask in the list", func() bool {
		ls := r.lines("waiting")
		return ls[len(ls)-1]["count"] == float64(1)
	})
	if code, m := post(t, r.own.URL+"/quick/thread", `{"endpoint":"`+r.ep+`","project":"id-a/p_gone","text":"x","commandId":"c1"}`); code != http.StatusOK || m["code"] != codeChanged {
		t.Fatalf("quick entry: %d %v", code, m)
	}

	ep := r.ep
	if m := r.register(`,"offers":1`); m["quiet"] != false || r.ep != ep { // on again, on the same stream
		t.Fatalf("on again: %v", m)
	}
	r.ask(r.thread("Pick another"), "d2")
	if m := r.nth("", 1); m["title"] != "Pick another" {
		t.Fatalf("the first notification: %v", m)
	}
}
