package api

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"

	"github.com/meros/fyr/internal/testkit/dtofixture"
)

// V0.change-view: a ChangeView writes the bytes core.Change wrote when
// ready, need, ciStale and threads were its fields. testdata/change-view.json
// was written by core.Change before they moved (every field filled, and the
// zero value); it is never regenerated from ChangeView.
func TestChangeViewWire(t *testing.T) {
	want, err := os.ReadFile("testdata/change-view.json")
	if err != nil {
		t.Fatal(err)
	}
	doc := func(full, zero ChangeView) []byte {
		f, err := json.MarshalIndent(full, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		z, _ := json.MarshalIndent(zero, "", "  ")
		var b bytes.Buffer
		b.WriteString(`{"full": `)
		b.Write(f)
		b.WriteString(",\n\"zero\": ")
		b.Write(z)
		b.WriteString("}\n")
		return b.Bytes()
	}
	if got := doc(dtofixture.Full[ChangeView](), ChangeView{}); !bytes.Equal(got, want) {
		t.Fatalf("the wire changed:\n%s\nwant:\n%s", got, want)
	}
	// A client of the host (a front, the CLI) reads it back whole.
	var back struct{ Full, Zero ChangeView }
	if err := json.Unmarshal(want, &back); err != nil {
		t.Fatal(err)
	}
	if got := doc(back.Full, back.Zero); !bytes.Equal(got, want) {
		t.Fatalf("a round trip changed it:\n%s", got)
	}
}
