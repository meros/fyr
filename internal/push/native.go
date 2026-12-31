package push

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"
)

// Native devices (decision 0037): Fyr.app's window is a
// WKWebView, which has no Web Push. The app is a subscription like any
// other (its own entry, what it hides, what it wants to be told about), but
// its endpoint is "native:<id>" and its pushes wait in a queue here, which
// the app reads over the owner socket and shows as macOS notifications.

// NativePrefix starts the endpoint of a native device.
const NativePrefix = "native:"

// IsNative reports whether endpoint is a native device's.
func IsNative(endpoint string) bool {
	return strings.HasPrefix(endpoint, NativePrefix) && len(endpoint) > len(NativePrefix)
}

// nativeKeep is how many pushes a native device that is not listening keeps,
// and nativeTTL how long, as a push service keeps a message for an offline
// device (webpushSend's TTL); the newest push of a thread replaces its older
// one (Topic).
const (
	nativeKeep     = 20
	nativeTTL      = 12 * time.Hour
	nativeQueueKey = "push.nativeQueue"
)

type nativeMsg struct {
	Topic string    `json:"topic,omitempty"`
	At    time.Time `json:"at"`
	Body  []byte    `json:"body"`
	// Offer is what the notification offers (offer.go), kept apart from Body so
	// that a device without offers gets Body as it is; Notice is its id.
	Offer  json.RawMessage `json:"offer,omitempty"`
	Notice string          `json:"notice,omitempty"`
	// Withdraw is a whole withdraw line; Body is then empty.
	Withdraw json.RawMessage `json:"withdraw,omitempty"`
}

// nativeQueue is one native device: what waits for it, and its listener.
type nativeQueue struct {
	waiting []nativeMsg
	listen  chan []byte   // nil while the app is not listening
	shown   []shownNotice // the notices the device was sent and not yet told to close
}

type natives struct {
	mu     sync.Mutex
	loaded bool
	q      map[string]*nativeQueue
}

func (p *Pusher) now() time.Time {
	if p.Now != nil {
		return p.Now()
	}
	return time.Now()
}

func (p *Pusher) loadNativeLocked() {
	if p.native.loaded {
		return
	}
	p.native.loaded = true
	if p.DB == nil {
		return
	}
	p.loadShownLocked()
	raw, _ := p.DB.GetKV(nativeQueueKey)
	if raw == "" {
		return
	}
	var m map[string][]nativeMsg
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for ep, ms := range m {
		if keep := trimWaiting(fresh(ms, p.now())); len(keep) > 0 {
			p.native.queue(ep).waiting = keep
		}
	}
}

func (p *Pusher) saveNativeLocked() {
	if p.DB == nil {
		return
	}
	out := map[string][]nativeMsg{}
	for ep, q := range p.native.q {
		q.waiting = fresh(q.waiting, p.now())
		if len(q.waiting) > 0 {
			out[ep] = q.waiting
		}
	}
	if len(out) == 0 {
		p.DB.SetKV(nativeQueueKey, "")
		return
	}
	if b, err := json.Marshal(out); err == nil {
		p.DB.SetKV(nativeQueueKey, string(b))
	}
}

func (n *natives) queue(endpoint string) *nativeQueue {
	if n.q == nil {
		n.q = map[string]*nativeQueue{}
	}
	q := n.q[endpoint]
	if q == nil {
		q = &nativeQueue{}
		n.q[endpoint] = q
	}
	return q
}

// NewNative stores a native device for user and returns its endpoint. An
// endpoint the app already holds and the store still knows is kept, so the
// device's settings survive the app's restarts. offers is the version of the
// offers the app reads now (offer.go), 0 for none: an app that went back to an
// older build gets the older lines again. quiet turns the device's notifications
// off, and what waited for it is dropped, but for the withdraws of what it shows.
func (p *Pusher) NewNative(user, endpoint, device string, offers int, quiet bool) (string, error) {
	offers = min(max(offers, 0), OffersVersion)
	if s, ok := p.NativeSub(endpoint); ok {
		if s.Offers == offers && s.Quiet == quiet {
			return endpoint, nil
		}
		p.native.mu.Lock() // with deliverNative: no push comes after it went quiet
		defer p.native.mu.Unlock()
		_, err := p.edit(endpoint, func(s *Subscription) { s.Offers, s.Quiet = offers, quiet })
		if err == nil && quiet {
			p.loadNativeLocked()
			q := p.native.queue(endpoint)
			n := len(q.waiting)
			q.waiting = slices.DeleteFunc(q.waiting, func(m nativeMsg) bool { return m.Withdraw == nil })
			if n != len(q.waiting) {
				p.saveNativeLocked()
			}
		}
		return endpoint, err
	}
	var b [16]byte
	rand.Read(b[:])
	endpoint = NativePrefix + hex.EncodeToString(b[:])
	raw, _ := json.Marshal(Subscription{Endpoint: endpoint, Offers: offers, Quiet: quiet})
	return endpoint, p.DB.PutPushSub(user, endpoint, device, raw)
}

// Listen returns the pushes for a native device, those that waited first,
// until stop is called. A second listener replaces the first, whose channel
// closes.
func (p *Pusher) Listen(endpoint string) (<-chan []byte, func()) {
	p.native.mu.Lock()
	defer p.native.mu.Unlock()
	p.loadNativeLocked()
	q := p.native.queue(endpoint)
	if q.listen != nil {
		close(q.listen)
	}
	ch := make(chan []byte, 2*nativeKeep) // room for all that can wait: the pushes and the withdraws
	sub, _ := p.NativeSub(endpoint)
	had, shown := len(q.waiting) > 0, false
	for _, m := range fresh(q.waiting, p.now()) {
		if b := m.line(sub.Offers); b != nil {
			ch <- b
			shown = q.noteShown(m) || shown
		}
	}
	q.waiting = nil
	if shown { // before the queue: a crash between the two sends a push twice, never one that cannot be withdrawn
		p.saveShownLocked()
	}
	if had {
		p.saveNativeLocked()
	}
	q.listen = ch
	return ch, func() {
		p.native.mu.Lock()
		defer p.native.mu.Unlock()
		if q.listen == ch {
			close(ch)
			q.listen = nil
		}
	}
}

// deliverNative hands a push to a native device's listener, or keeps it
// until the app listens. It is 1, as a push service that took the message.
func (p *Pusher) deliverNative(s Subscription, pl Payload, body []byte) int {
	p.native.mu.Lock()
	defer p.native.mu.Unlock()
	if now, ok := p.NativeSub(s.Endpoint); !ok || now.Quiet {
		return 0 // removed, or turned off, while the push was on its way
	}
	p.loadNativeLocked()
	q := p.native.queue(s.Endpoint)
	m := nativeMsg{Topic: Topic(pl), At: p.now(), Body: body}
	if s.Offers > 0 {
		o := offerOf(pl)
		if o.Live != nil && !o.Live() {
			return 0 // handled while the push was on its way
		}
		m.Offer, _ = json.Marshal(o)
		m.Notice = o.Notice
	}
	if q.hand(m, s.Offers) {
		if q.noteShown(m) {
			p.saveShownLocked()
		}
		return 1
	}
	q.keep(m)
	p.saveNativeLocked()
	return 1
}

// dropNative forgets a native device's queue (it was unsubscribed).
func (p *Pusher) dropNative(endpoint string) {
	p.native.mu.Lock()
	defer p.native.mu.Unlock()
	p.loadNativeLocked()
	if q := p.native.q[endpoint]; q != nil {
		if q.listen != nil {
			close(q.listen)
			q.listen = nil // its stop finds nothing more to close
		}
		had, shown := len(q.waiting) > 0, len(q.shown) > 0
		delete(p.native.q, endpoint)
		if had {
			p.saveNativeLocked()
		}
		if shown {
			p.saveShownLocked()
		}
	}
}
