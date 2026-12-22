package peerwire

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/meros/fyr/internal/session"
)

type memKV struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *memKV) GetKV(key string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.m[key], nil
}

func (k *memKV) SetKV(key, v string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.m[key] = v
	return nil
}

// V0.readonly-from-the-start: a phone let in while the roster changes is
// read-only here and in the roster, also when another change of the roster is
// taken between the store's switch and the roster's statement.
func TestANewPhoneStaysReadOnlyWhileTheRosterChanges(t *testing.T) {
	r := newRig(t)
	now := time.Now()
	st, err := session.Open(&memKV{m: map[string]string{}}, func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	var undone []string
	st.OnReadOnly(func(c session.ClientRef, on bool) { // told before the roster is (wireClients comes after)
		if !on {
			undone = append(undone, c.ID)
			return
		}
		r.ros.SetClient(c.ID, c.Name, c.How, true) // the roster lists the phone, and says nothing of a switch
		if !st.ReadOnly(c.ID) {
			undone = append(undone, c.ID+" at once")
		}
	})
	wireClients(r.ros, st)
	for i := range 5 {
		tok := st.OnceFor(session.HowLink, fmt.Sprint("phone ", i), "", time.Minute)
		_, d, err := st.Redeem(tok, "", "Chrome on Android")
		if err != nil {
			t.Fatal(err)
		}
		st.SyncReadOnly(func() []session.Switch { return nil }) // the last switch is told
		if !st.ReadOnly(d.Client()) || !r.ros.ClientReadOnly(d.Client()) {
			t.Fatalf("phone %d: read-only here %v, in the roster %v", i, st.ReadOnly(d.Client()), r.ros.ClientReadOnly(d.Client()))
		}
	}
	if len(undone) > 0 {
		t.Fatalf("the roster undid the switch: %v", undone)
	}
}
