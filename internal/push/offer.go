package push

import (
	"bytes"
	"encoding/json"
	"slices"
	"time"
)

// Decision 0057: what a notification offers. A native app that says offers: 1
// when it registers gets, on each notification, the actions the front offers,
// and two more kinds of line: withdraw and waiting. An app that does not say it
// gets the bytes it always got: it shows every line as a notification, so a
// line it does not know would be an empty one.

// OffersVersion is the version of the contract this fyrd speaks.
const OffersVersion = 1

// The roles of an action, for a client to choose a look and a place by.
const (
	RoleAnswer  = "answer"
	RoleMerge   = "merge"
	RoleDecline = "decline"
	RoleSettle  = "settle"
	RoleSnooze  = "snooze"
	RoleOpen    = "open"
)

// Action is one button of a notification.
type Action struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Role  string `json:"role"`
	// Suggested: the agent recommends this answer.
	Suggested bool `json:"suggested,omitempty"`
}

// ReplyField: the owner may answer in their own words.
type ReplyField struct {
	Placeholder string `json:"placeholder"`
}

// Offer is what a notification offers, beside today's payload.
type Offer struct {
	// Notice is the offer's id; "" when there is nothing to press but open.
	Notice string `json:"notice,omitempty"`
	// Actions are best first.
	Actions []Action    `json:"actions"`
	Reply   *ReplyField `json:"reply,omitempty"`
	// Complete is false when the actions are not every choice there is.
	Complete bool `json:"complete"`
	// Private is the neutral text for a locked screen.
	Private string `json:"private"`
	// Live says whether the offer still stands. It is asked in the same step as
	// the hand-over to the device, so a withdraw that came first is not
	// followed by its notification.
	Live func() bool `json:"-"`
}

// OpenAction is the action every client does itself: it opens the thread.
func OpenAction(label string) Action { return Action{ID: RoleOpen, Label: label, Role: RoleOpen} }

// PrivateText is the text for a locked screen: it names no thread.
func PrivateText(state string) string {
	if state == "done" {
		return "A thread finished"
	}
	return "Something waits for you"
}

// offerOf is a payload's offer; one about nothing the owner can answer (a
// summary, the test) can only be opened.
func offerOf(pl Payload) Offer {
	if pl.Offer != nil {
		return *pl.Offer
	}
	return Offer{Actions: []Action{OpenAction("Open")}, Private: PrivateText(pl.State)}
}

// withdrawLine tells a client to close a notification.
type withdrawLine struct {
	Type   string `json:"type"` // "withdraw"
	Notice string `json:"notice"`
	Ref    string `json:"ref"`
	Why    string `json:"why,omitempty"`
}

// line is the message as a device with this version of the offers reads it;
// nil when it is not for that device.
func (m nativeMsg) line(offers int) []byte {
	switch {
	case offers < 1 && m.Withdraw != nil:
		return nil
	case m.Withdraw != nil:
		return m.Withdraw
	case offers < 1 || len(m.Offer) < 3 || !bytes.HasSuffix(m.Body, []byte("}")):
		return m.Body
	}
	// two JSON objects as one: the payload's fields first, as they always were
	out := append(slices.Clone(m.Body[:len(m.Body)-1]), ',')
	return append(out, m.Offer[1:]...)
}

const (
	nativeShownKey = "push.nativeShown"
	// nativeShownKeep is how many notices one device is remembered to show.
	nativeShownKeep = 50
)

// shownNotice is a notification a device was sent: a withdraw goes to the
// devices that have it.
type shownNotice struct {
	Notice string `json:"notice"`
	Topic  string `json:"topic,omitempty"` // a newer one of the topic replaces it on the device
}

func (q *nativeQueue) noteShown(m nativeMsg) bool {
	if m.Withdraw != nil || len(m.Body) == 0 {
		return false
	}
	n := len(q.shown)
	if m.Topic != "" {
		q.shown = slices.DeleteFunc(q.shown, func(s shownNotice) bool { return s.Topic == m.Topic })
	}
	if m.Notice == "" {
		return n != len(q.shown)
	}
	q.shown = append(q.shown, shownNotice{Notice: m.Notice, Topic: m.Topic})
	if len(q.shown) > nativeShownKeep {
		q.shown = q.shown[len(q.shown)-nativeShownKeep:]
	}
	return true
}

func (p *Pusher) loadShownLocked() {
	raw, _ := p.DB.GetKV(nativeShownKey)
	var m map[string][]shownNotice
	if raw == "" || json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	for ep, s := range m {
		p.native.queue(ep).shown = s
	}
}

func (p *Pusher) saveShownLocked() {
	if p.DB == nil {
		return
	}
	out := map[string][]shownNotice{}
	for ep, q := range p.native.q {
		if len(q.shown) > 0 {
			out[ep] = q.shown
		}
	}
	if len(out) == 0 {
		p.DB.SetKV(nativeShownKey, "")
		return
	}
	if b, err := json.Marshal(out); err == nil {
		p.DB.SetKV(nativeShownKey, string(b))
	}
}

// Withdraw takes a notice back from every native device: one still waiting in
// a device's queue is dropped, and a device that was sent it is told to close
// it, now or when it listens again.
func (p *Pusher) Withdraw(notice, ref, why string) {
	line, err := json.Marshal(withdrawLine{Type: "withdraw", Notice: notice, Ref: ref, Why: why})
	if err != nil || notice == "" {
		return
	}
	p.native.mu.Lock()
	defer p.native.mu.Unlock()
	p.loadNativeLocked()
	queued, shown := false, false
	for _, q := range p.native.q {
		n := len(q.waiting)
		q.waiting = slices.DeleteFunc(q.waiting, func(m nativeMsg) bool { return m.Notice == notice })
		queued = queued || n != len(q.waiting)
		i := slices.IndexFunc(q.shown, func(s shownNotice) bool { return s.Notice == notice })
		if i < 0 {
			continue
		}
		q.shown, shown = slices.Delete(q.shown, i, i+1), true
		m := nativeMsg{At: p.now(), Withdraw: line}
		if !q.hand(m, OffersVersion) {
			q.keep(m)
			queued = true
		}
	}
	// The queue first: a crash between the two sends a withdraw twice, never not at all.
	if queued {
		p.saveNativeLocked()
	}
	if shown {
		p.saveShownLocked()
	}
}

// NativeSub is a stored native device.
func (p *Pusher) NativeSub(endpoint string) (Subscription, bool) {
	var s Subscription
	if !IsNative(endpoint) {
		return s, false
	}
	raw, ok, err := p.DB.PushSubData(endpoint)
	if err != nil || !ok || json.Unmarshal(raw, &s) != nil {
		return s, false
	}
	return s, true
}

// WantsOffers: some device of user reads offers, so the front keeps notices.
func (p *Pusher) WantsOffers(user string) bool {
	subs, err := p.Subscriptions(user)
	return err == nil && slices.ContainsFunc(subs, func(s Subscription) bool { return s.Offers > 0 && !s.Quiet && IsNative(s.Endpoint) })
}

// hand gives a message to the listener; false when none takes it now.
func (q *nativeQueue) hand(m nativeMsg, offers int) bool {
	if q.listen == nil {
		return false
	}
	b := m.line(offers)
	if b == nil {
		return true
	}
	select {
	case q.listen <- b:
		return true
	default: // the app is not reading: keep it with the rest
		return false
	}
}

// keep puts a message in the queue. A thread's newer push replaces its older
// one; pushes and withdraws each have their own limit, so neither pushes the
// other out.
func (q *nativeQueue) keep(m nativeMsg) {
	if m.Topic != "" {
		q.waiting = slices.DeleteFunc(q.waiting, func(w nativeMsg) bool { return w.Topic == m.Topic })
	}
	q.waiting = append(q.waiting, m)
	q.waiting = trimWaiting(q.waiting)
}

func trimWaiting(ms []nativeMsg) []nativeMsg {
	var n [2]int
	kind := func(m nativeMsg) int {
		if m.Withdraw != nil {
			return 1
		}
		return 0
	}
	for _, m := range ms {
		n[kind(m)]++
	}
	return slices.DeleteFunc(ms, func(m nativeMsg) bool { // the oldest first
		k := kind(m)
		if n[k] <= nativeKeep {
			return false
		}
		n[k]--
		return true
	})
}

// fresh are the messages younger than nativeTTL.
func fresh(ms []nativeMsg, now time.Time) []nativeMsg {
	cutoff := now.Add(-nativeTTL)
	var out []nativeMsg
	for _, m := range ms {
		if m.At.After(cutoff) {
			out = append(out, m)
		}
	}
	return out
}
