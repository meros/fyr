package core

import (
	"fmt"
	"time"
)

// V0.quota-account-out: a quota stop is the account's fact, not one
// thread's. When a run on an account meets the provider's limit and the
// notice names a reset, the engine marks every thread on that account out
// until the reset (KindQuotaOut). A thread on an out account starts no run:
// notices and other agents wait (V0.quota-held-wakes), and the owner's
// message is kept (Thread.Held) and goes to the agent at the reset, or to the
// new agent when the owner hands the thread over.

// KindQuotaOut is the engine's word that the thread's account is out of quota
// until a time (QuotaOutArgs).
const KindQuotaOut = "quota.out"

// QuotaOut is the account the thread runs on, out of quota until Until.
type QuotaOut struct {
	// Account is the provider's quota identity (two profiles on one login
	// share it); "" when only the thread's own notice is known.
	Account string    `json:"account,omitempty"`
	Profile string    `json:"profile"`
	Until   time.Time `json:"until"`
	// From is the thread whose run met the limit.
	From string `json:"from,omitempty"`
}

// HeldMsg is the owner's message kept while the account is out.
type HeldMsg struct {
	ID          string    `json:"id"`
	Text        string    `json:"text"`
	Images      []Image   `json:"images,omitempty"`
	Attachments []string  `json:"attachments,omitempty"`
	At          time.Time `json:"at"`
}

// QuotaOutArgs are KindQuotaOut's args.
type QuotaOutArgs struct {
	Out QuotaOut
}

// accountOut is the out record that applies to t now, or nil: its own
// account record while it is for the profile t runs on and its time is
// ahead, else its own last quota stop with a reset ahead.
func accountOut(t *Thread, now time.Time) *QuotaOut {
	var out *QuotaOut
	if q := t.QuotaOut; q != nil && q.Profile == t.Profile && q.Until.After(now) {
		c := *q
		out = &c
	}
	if QuotaStopped(t) {
		if r := QuotaReset(t.Failure); r != nil && r.After(now) && (out == nil || r.After(out.Until)) {
			acct := ""
			if out != nil {
				acct = out.Account
			}
			out = &QuotaOut{Account: acct, Profile: t.Profile, Until: *r, From: t.ID}
		}
	}
	return out
}

// AccountOut reports whether the account t runs on is out of quota now
// (V0.quota-account-out): a run started now would meet the limit.
func AccountOut(t *Thread, now time.Time) bool { return accountOut(t, now) != nil }

// quotaUntil is when the quota of a quota-stopped thread comes back: the
// later of its own notice's reset and its account's (V0.quota-account-out),
// so every thread on one account reads the same time.
func quotaUntil(t *Thread) *time.Time {
	r := QuotaReset(t.Failure)
	if q := t.QuotaOut; q != nil && q.Profile == t.Profile && (r == nil || q.Until.After(*r)) {
		if r == nil {
			return nil // a notice without a time stays the owner's to move
		}
		u := q.Until
		return &u
	}
	return r
}

// heldReleaseAt is when the messages t keeps go to the agent: the account's
// reset plus the buffer, or nil when t keeps none.
func heldReleaseAt(t *Thread) *time.Time {
	if len(t.Held) == 0 {
		return nil
	}
	if t.QuotaOut == nil {
		at := t.Held[0].At // nothing holds them: at once
		return &at
	}
	at := t.QuotaOut.Until.Add(QuotaResumeBuffer)
	return &at
}

// heldWaitText is the Waiting reason of a thread that keeps the owner's
// message for the reset, or "".
func heldWaitText(t *Thread, now time.Time) string {
	at := heldReleaseAt(t)
	if at == nil {
		return ""
	}
	n := "your message waits"
	if len(t.Held) > 1 {
		n = fmt.Sprintf("your %d messages wait", len(t.Held))
	}
	if t.QuotaOut == nil || !now.Before(*at) {
		return "Waiting for quota · sending your message"
	}
	return "Waiting for quota · resets " + wakeClock(t.QuotaOut.Until, now) + " · " + n
}

// QuotaAccountOf is the account a thread waits on (V0.quota-account-out):
// the key the fronts group threads by for one Hand over, or "" when the
// thread does not wait for quota.
func QuotaAccountOf(t *Thread, now time.Time) string {
	if QuotaWaitText(t, now) == "" || t.QuotaOut == nil {
		return ""
	}
	if t.QuotaOut.Account != "" {
		return t.QuotaOut.Account
	}
	return t.QuotaOut.Profile
}

// holdSend keeps the owner's message on t when its account is out, and
// reports whether it did. The thread is the owner's again (revive) and
// waits for the reset; no run starts.
func holdSend(t *Thread, v *View, text string, imgs []Image, atts []string, now time.Time) (string, bool) {
	if t.Running || t.Starting != nil {
		return "", false // a live run reads it; the provider answers that one
	}
	out := accountOut(t, now)
	if out == nil {
		return "", false
	}
	revive(t, v, now)
	t.QuotaOut = out
	id := fmt.Sprintf("held-%d", now.UnixNano())
	t.Held = append(t.Held, HeldMsg{ID: id, Text: text, Images: imgs, Attachments: atts, At: now})
	return id, true
}

// effectHeld marks, inside an action's Apply, the message holdSend kept;
// the command's reduce turns it into the conversation's event. It never
// leaves core.
const effectHeld EffectKind = "core.held"

// heldEvent is the conversation's line of a kept message: the owner's words,
// marked as waiting for the account's reset.
func heldEvent(t *Thread, id string) Event {
	d := map[string]any{"id": id, "held": "quota"}
	for _, h := range t.Held {
		if h.ID == id {
			d["text"], d["images"] = h.Text, len(h.Images)
		}
	}
	if t.QuotaOut != nil {
		d["until"] = t.QuotaOut.Until.UTC()
	}
	return Event{"user", d}
}

// releaseHeld turns the kept messages into sends, in order, and clears the
// account's record on t.
func releaseHeld(t *Thread, now time.Time) []Effect {
	var fx []Effect
	for _, h := range t.Held {
		fx = append(fx, Effect{Kind: EffectSend, MessageID: h.ID, Text: h.Text, Images: h.Images, Attachments: h.Attachments})
	}
	t.Held, t.QuotaOut = nil, nil
	if len(fx) > 0 && !t.Running && t.Starting == nil {
		t.Starting = &now
	}
	return fx
}

// heldReleaseAfter runs inside Reduce on KindClock: past the account's reset
// it sends the kept messages (V0.quota-account-out), and it forgets an
// account record whose time has gone by.
func heldReleaseAfter(t *Thread, in Input, now time.Time) ([]Event, []Effect) {
	if in.Kind != KindClock {
		return nil, nil
	}
	if len(t.Held) == 0 {
		if t.QuotaOut != nil && !t.QuotaOut.Until.Add(QuotaResumeBuffer).After(now) && !QuotaStopped(t) {
			t.QuotaOut = nil
		}
		return nil, nil
	}
	at := heldReleaseAt(t)
	if at == nil || now.Before(*at) || t.Asleep() || t.Handover != nil || len(t.Decisions) > 0 {
		return nil, nil
	}
	n := len(t.Held)
	fx := releaseHeld(t, now)
	return []Event{{"quota.released", map[string]any{"messages": n}}}, fx
}

// quotaOutCheck is when the clock must re-reduce t for its account record:
// to send its kept messages, or to forget the record once it has passed.
func quotaOutCheck(t *Thread) *time.Time {
	if at := heldReleaseAt(t); at != nil {
		return at
	}
	if t.QuotaOut != nil && !QuotaStopped(t) {
		at := t.QuotaOut.Until.Add(QuotaResumeBuffer)
		return &at
	}
	return nil
}

func init() {
	RegisterKind(&InputKind{Name: KindQuotaOut, From: observed, Untouched: true, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, err := argsOf[QuotaOutArgs](in)
		if err != nil {
			return Result{}, err
		}
		t := r.T
		if a.Out.Profile != t.Profile || !a.Out.Until.After(now) {
			return Result{}, nil // the thread moved on, or the time has passed
		}
		if q := t.QuotaOut; q != nil && q.Profile == t.Profile && !a.Out.Until.After(q.Until) {
			return Result{}, nil // it knows a time as late
		}
		out := a.Out
		t.QuotaOut = &out
		return Result{}, nil
	}})
}

// KindThreadsHandover is the owner's one press that moves a set of threads to
// one provider (V0.quota-account-out (3)): the engine applies thread.handover
// to each, so each gets the handover it would get alone. Its args are
// {profile, threads: [{id, model?, effort?}]}.
const KindThreadsHandover = "threads.handover"

func init() {
	RegisterKind(&InputKind{Name: KindThreadsHandover, On: RecHost, From: ownerOnly, Reduce: func(Rec, Input, time.Time) (Result, error) { return Result{}, nil }})
}
