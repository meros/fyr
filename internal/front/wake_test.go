package front

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// V0.link-wake: a host whose link comes up is read at once, not when the
// front's own wait between tries ends. The wait here is an hour.
func TestTheFrontTriesAHostWhenItsLinkComesUp(t *testing.T) {
	t.Parallel()
	fk, hk := mustKey(t), mustKey(t)
	asked := make(chan struct{}, 16)
	host := newTestInstall(t, hk, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked <- struct{}{}
		http.Error(w, "not yet", http.StatusServiceUnavailable)
	}))
	in := newTestInstall(t, fk, nil)
	f := New(Options{MinBackoff: time.Hour}, nil)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go f.Run(ctx)
	linked(t, in, host)
	f.UsePeerLink(hk.ID(), "host-b", PeerEndpoint{ID: hk.ID(), Mesh: in.mesh})
	hear := func(what string) {
		t.Helper()
		select {
		case <-asked:
		case <-time.After(10 * time.Second):
			t.Fatal("the host was not asked " + what)
		}
	}
	hear("at first")
	for len(asked) > 0 {
		<-asked
	}
	in.mesh.Close(hk.ID()) // the link breaks; the mesh opens another
	hear("after its link came back")
}
