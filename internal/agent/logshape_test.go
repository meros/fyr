package agent

import (
	"bufio"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// Decision 0045 (3), V0.typed-events-readers: the thread log keeps each
// message as it always has. testdata/logshape/log.golden.jsonl is what the
// reader before the change (trimMsg over raw stream-json) wrote for
// stream.jsonl, a recorded mix of claude and agy messages. The agent now
// writes it from typed events; the bytes must be the same, so a log written
// before the upgrade reads the same after it, and a log written after it
// reads the same in a build rolled back to before it.
func TestLogShapeIsUnchanged(t *testing.T) {
	t.Parallel()
	host := &recordHost{th: core.Thread{ID: "t1", Profile: "p", Cwd: t.TempDir()}}
	m := New(host, Config{Profile: func(id string) provider.Profile { return provider.Profile{ID: id} }})
	s := &session{thread: "t1", digest: newDigest(), cwd: host.th.Cwd}
	f, err := os.Open("testdata/logshape/stream.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<22)
	for sc.Scan() {
		var msg map[string]any
		if err := json.Unmarshal(sc.Bytes(), &msg); err != nil {
			t.Fatal(err)
		}
		m.handle(s, msg)
	}
	var got []string
	for _, in := range host.snapshot() {
		d, ok := in.Args.(core.DigestArgs)
		if in.Kind != core.KindDigest || !ok {
			continue
		}
		for _, e := range d.Log {
			if e.Type == "msg" {
				b, _ := json.Marshal(e.Data)
				got = append(got, string(b))
			}
		}
	}
	golden, err := os.ReadFile("testdata/logshape/log.golden.jsonl")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Split(strings.TrimRight(string(golden), "\n"), "\n")
	if len(got) != len(want) {
		t.Fatalf("logged %d messages, golden has %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("message %d:\ngot  %.400s\nwant %.400s", i, got[i], want[i])
		}
	}
}
