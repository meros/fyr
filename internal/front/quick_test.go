package front

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/session"
)

// Decision 0057: quick entry lists the projects and starts a thread in one, as
// the app's client, once per commandId.
func TestQuickEntry(t *testing.T) {
	t.Parallel()
	a, err := session.Open(&memKV{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	tok, win := a.Mint(session.HowLocal, "Fyr on desk")
	r := newNativeRig(t, a)
	r.register(`,"cookie":"` + tok + `"`)
	dir := t.TempDir()
	rep := r.host.eng.Command(api.Cmd{CommandID: "p", Action: "project.create", Args: core.Args{"name": "Acme", "folder": dir}})
	if !rep.OK {
		t.Fatal(rep)
	}
	var ps []map[string]any
	eventually(t, "the project", func() bool {
		ps = nil
		return getDoc(t, r.own.URL+"/quick/projects", &ps) == http.StatusOK && len(ps) == 1
	})
	if ps[0]["name"] != "Acme" || ps[0]["host"] != "a" || ps[0]["online"] != true {
		t.Fatalf("projects: %v", ps)
	}
	send := func(cmd, project, text string) (int, map[string]any) {
		b, _ := json.Marshal(map[string]any{"endpoint": r.ep, "project": project, "text": text, "commandId": cmd,
			"images": []any{map[string]any{"mediaType": "image/png", "data": "aGk="}}})
		return post(t, r.own.URL+"/quick/thread", string(b))
	}
	ref := ps[0]["ref"].(string)
	_, m := send("c1", ref, "Fix the login")
	if m["code"] != codeDone || m["ok"] != true || m["ref"] == nil {
		t.Fatalf("start: %v", m)
	}
	if _, again := send("c1", ref, "Fix the login"); again["ref"] != m["ref"] {
		t.Fatalf("the same command made another thread: %v, was %v", again, m)
	}
	threads := func() int {
		var st struct{ Threads []any }
		getDoc(t, r.host.hs.URL+"/api/state", &st)
		return len(st.Threads)
	}
	if n := threads(); n != 1 {
		t.Fatalf("%d threads", n)
	}
	if _, m := send("c2", "id-a/p_gone", "x"); m["code"] != codeChanged {
		t.Fatalf("a project that is gone: %v", m)
	}
	if code, _ := send("c3", "nonsense", "x"); code != 400 {
		t.Fatalf("no ref: %d", code)
	}
	if _, err := a.SetReadOnly(win.Client(), true, "test"); err != nil {
		t.Fatal(err)
	}
	if _, m := send("c4", ref, "x"); m["code"] != codeLocked {
		t.Fatalf("a read-only client: %v", m)
	}
	if n := threads(); n != 1 {
		t.Fatalf("a refused start made a thread: %d", n)
	}
}
