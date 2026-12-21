package peerwire

import (
	"flag"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite testdata/*.golden from what the routes answer now")

// TestOwnerReplyBytesGolden pins the status, content type and body of the
// owner socket's roster routes, success and every error path, byte for byte:
// the fyr CLI reads them. Run with -update to rewrite the file after a change
// that means to change them.
func TestOwnerReplyBytesGolden(t *testing.T) {
	r := newRig(t)
	b := r.member(t, "laptop", "laptop.lan", 7443)
	mux := http.NewServeMux()
	OwnerRoutes(Owner{Env: r.env, Key: r.key, Data: r.dir})(mux)
	var out strings.Builder
	for _, c := range []struct{ name, method, path, body string }{
		{"auth/owner: bad JSON", "POST", "/auth/owner", `{`},
		{"auth/owner: blank", "POST", "/auth/owner", `{"Login":" "}`},
		{"auth/owner: ok", "POST", "/auth/owner", `{"Login":"you@example.com"}`},
		{"auth/owner: read", "GET", "/auth/owner", ``},
		{"pair/join: bad JSON", "POST", "/pair/join", `{`},
		{"pair/join: no invite", "POST", "/pair/join", `{"Code":"nonsense"}`},
		{"host/drive: bad JSON", "POST", "/host/drive", `{"ID":"` + b + `","On":"true"}`},
		{"host/drive: empty", "POST", "/host/drive", ``},
		{"host/drive: too large", "POST", "/host/drive", `{"ID":"` + strings.Repeat("a", 5000) + `"}`},
		{"host/drive: unknown", "POST", "/host/drive", `{"ID":"nobody","On":true}`},
		{"host/drive: self", "POST", "/host/drive", `{"ID":"` + r.key.ID() + `","On":true}`},
		{"host/drive: ok", "POST", "/host/drive", `{"ID":"` + b + `","On":false}`},
		{"host/remove: bad JSON", "POST", "/host/remove", `{`},
		{"host/remove: unknown", "POST", "/host/remove", `{"ID":"nobody"}`},
		{"host/remove: ok", "POST", "/host/remove", `{"ID":"` + b + `"}`},
	} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest(c.method, c.path, strings.NewReader(c.body)))
		body := strings.NewReplacer(b, "$MEMBER", r.key.ID(), "$SELF").Replace(w.Body.String())
		fmt.Fprintf(&out, "== %s\n%d %s\n%s", c.name, w.Code, w.Header().Get("Content-Type"), body)
		if !strings.HasSuffix(body, "\n") {
			out.WriteString("\n")
		}
	}
	const path = "testdata/owner_replies.golden"
	if *updateGolden {
		os.MkdirAll("testdata", 0o755)
		if err := os.WriteFile(path, []byte(out.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to write it)", err)
	}
	if got := out.String(); got != string(want) {
		t.Errorf("owner replies changed:\n--- got\n%s\n--- want\n%s", got, want)
	}
}
