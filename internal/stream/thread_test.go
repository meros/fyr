package stream

import (
	"bytes"
	"testing"
)

// V0.fyrd-idle-cpu: the streams share one decode of a thread frame and one
// patch per previous frame.
func TestThreadFrameIsDecodedAndDiffedOncePerPrevious(t *testing.T) {
	h := NewHub()
	a, b := h.Subscribe(), h.Subscribe()
	big := string(bytes.Repeat([]byte("x"), 200))
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":1,"title":"a","body":"`+big+`"}`))
	h.Publish(FrameThread, []byte(`{"id":"t1","rev":2,"title":"b","body":"`+big+`"}`))
	a1, a2, b1, b2 := <-a, <-a, <-b, <-b
	if a1.Thread != b1.Thread || a2.Thread != b2.Thread {
		t.Fatal("subscribers got their own decode")
	}
	p := a2.Thread.patchFrom(a1.Thread)
	if p == nil {
		t.Fatal("no patch")
	}
	if q := b2.Thread.patchFrom(b1.Thread); &q[0] != &p[0] {
		t.Fatal("the patch was made twice")
	}
	if !bytes.Contains(p, []byte(`"patch":{"rev":2,"title":"b"}`)) || !bytes.Contains(p, []byte(`"base":1`)) {
		t.Fatalf("patch %s", p)
	}
}
