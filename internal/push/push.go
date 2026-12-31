// Package push sends Web Push notifications to the owner's devices: VAPID keys made once and kept in the database,
// subscriptions per user, and pruning of subscriptions the push service
// has dropped.
package push

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"regexp"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/meros/fyr/internal/httpguard"
	"github.com/meros/fyr/internal/store"
)

type Keys struct {
	Public  string `json:"public"`
	Private string `json:"private"`
}

type SubKeys struct {
	P256dh string `json:"p256dh"`
	Auth   string `json:"auth"`
}

// Subscription is the browser's PushSubscription.toJSON().
type Subscription struct {
	Endpoint string  `json:"endpoint"`
	Keys     SubKeys `json:"keys"`
	// Hidden is what this device never shows.
	Hidden *Hidden `json:"hidden,omitempty"`
	// NoFinished: this device gets no push for a thread that finished; what needs the owner still arrives.
	NoFinished bool `json:"noFinished,omitempty"`
	// QuotaReset: this device asked for a push when a provider's quota window
	// resets and a thread still waits.
	QuotaReset bool `json:"quotaReset,omitempty"`
	// Offers is the version of the offers this native device reads (offer.go);
	// 0 is an app from before them.
	Offers int `json:"offers,omitempty"`
	// Quiet: notifications are off on this native device. It stays registered
	// for its list and quick entry, and no push goes to it.
	Quiet bool `json:"quiet,omitempty"`
}

// Prefs is what one device chose to be told about.
type Prefs struct {
	// Finished: also a thread that finished and is unread.
	Finished bool `json:"finished"`
	// QuotaReset: also when a provider's quota window resets and a thread still waits.
	QuotaReset bool `json:"quotaReset,omitempty"`
}

// HiddenProject is a project by its host's name and that host's own id. An
// empty Host matches any host.
type HiddenProject struct {
	Host string `json:"host"`
	ID   string `json:"id"`
}

// Hidden is the hosts and projects one device has hidden.
type Hidden struct {
	Hosts    []string        `json:"hosts"`
	Projects []HiddenProject `json:"projects"`
}

// Origin says which host and project a push is about.
type Origin struct {
	Host      string
	ProjectID string
}

// Hides reports whether a device with this list leaves out a push from o.
func (h *Hidden) Hides(o Origin) bool {
	if h == nil {
		return false
	}
	if slices.Contains(h.Hosts, o.Host) {
		return true
	}
	return o.ProjectID != "" && slices.ContainsFunc(h.Projects, func(p HiddenProject) bool {
		return p.ID == o.ProjectID && (p.Host == "" || p.Host == o.Host)
	})
}

// Payload is what the service worker shows.
type Payload struct {
	Title    string `json:"title"`
	Body     string `json:"body"`
	ThreadID string `json:"threadId"`
	// Host is the install id of the thread's host (decision 0031 F15): with it the tap opens <host>/<threadId>, the one
	// thread of that host, though another host has a thread with the id.
	// "" from a host that reports no id; the tap then opens by id alone.
	Host  string `json:"host,omitempty"`
	State string `json:"state"`
	// URL is an optional deep-link path (e.g. "/?ws=<hostId>/<wsId>") when the
	// notification targets a workspace rather than a single thread.
	URL string `json:"url,omitempty"`
	// Offer is what the notification offers, for a native device that reads
	// offers; nothing else is sent it.
	Offer *Offer `json:"-"`
	// Origin is the thread's host and project; nil for a push about no
	// thread, which every device gets. It is not sent.
	Origin *Origin `json:"-"`
	// For, when set, is what one device gets instead, made from what it hides
	// and wants; false sends it nothing (a summary
	// counts only what that device would have been told). It is not sent.
	For func(Subscription) (Payload, bool) `json:"-"`
}

// Sender delivers one encrypted message and returns the HTTP status.
type Sender func(sub Subscription, body []byte, keys Keys) (int, error)

type Pusher struct {
	DB      *store.Store
	Subject string // VAPID subject, mailto: or https:
	Send    Sender
	Now     func() time.Time
	keys    Keys
	native  natives    // the native devices' queues
	editMu  sync.Mutex // one edit of a stored subscription at a time; a leaf
}

// Init loads the VAPID key pair, or makes and stores one.
func (p *Pusher) Init() error {
	raw, err := p.DB.GetKV("vapid")
	if err != nil {
		return err
	}
	if raw != "" {
		return json.Unmarshal([]byte(raw), &p.keys)
	}
	priv, pub, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return err
	}
	p.keys = Keys{Public: pub, Private: priv}
	b, _ := json.Marshal(p.keys)
	return p.DB.SetKV("vapid", string(b))
}

func (p *Pusher) PublicKey() string { return p.keys.Public }

func (p *Pusher) Subscribe(user string, sub Subscription, device string) error {
	if sub.Endpoint == "" || sub.Keys.P256dh == "" || sub.Keys.Auth == "" {
		return fmt.Errorf("subscription needs endpoint, keys.p256dh and keys.auth")
	}
	b, _ := json.Marshal(sub)
	return p.DB.PutPushSub(user, sub.Endpoint, device, b)
}

func (p *Pusher) Unsubscribe(endpoint string) error {
	if IsNative(endpoint) {
		p.dropNative(endpoint)
	}
	return p.DB.DeletePushSub(endpoint)
}

// SetHidden stores what the device behind endpoint hides. It reports
// false when no such subscription is stored.
func (p *Pusher) SetHidden(endpoint string, h Hidden) (bool, error) {
	return p.edit(endpoint, func(s *Subscription) {
		s.Hidden = nil
		if len(h.Hosts) > 0 || len(h.Projects) > 0 {
			s.Hidden = &h
		}
	})
}

// SetPrefs stores what the device behind endpoint wants to be told about. It reports false when no such subscription is
// stored.
func (p *Pusher) SetPrefs(endpoint string, pr Prefs) (bool, error) {
	return p.edit(endpoint, func(s *Subscription) {
		s.NoFinished = !pr.Finished
		s.QuotaReset = pr.QuotaReset
	})
}

// edit changes one stored subscription. Two edits at once both hold: the app
// registers while its window sends what the device hides.
func (p *Pusher) edit(endpoint string, change func(*Subscription)) (bool, error) {
	p.editMu.Lock()
	defer p.editMu.Unlock()
	raw, ok, err := p.DB.PushSubData(endpoint)
	if err != nil || !ok {
		return false, err
	}
	var s Subscription
	if err := json.Unmarshal(raw, &s); err != nil {
		return false, err
	}
	change(&s)
	b, err := json.Marshal(s)
	if err != nil {
		return false, err
	}
	return true, p.DB.SetPushSubData(endpoint, b)
}

// Known reports whether a subscription is still stored for any user. A quiet
// native device is not one: its notifications are off.
func (p *Pusher) Known(endpoint string) bool {
	if IsNative(endpoint) {
		s, ok := p.NativeSub(endpoint)
		return ok && !s.Quiet
	}
	ok, err := p.DB.HasPushSub(endpoint)
	return err == nil && ok
}

func (p *Pusher) Subscriptions(user string) ([]Subscription, error) {
	rows, err := p.DB.PushSubs(user)
	if err != nil {
		return nil, err
	}
	out := make([]Subscription, 0, len(rows))
	for _, r := range rows {
		var s Subscription
		if json.Unmarshal(r.Sub, &s) == nil {
			out = append(out, s)
		}
	}
	return out, nil
}

// Notify sends to every subscription of a user that wants the payload and
// returns how many accepted it: not one that hides the payload's origin, and not a finished thread to a device that turned those off. A 404 or 410 answer deletes the subscription.
func (p *Pusher) Notify(user string, pl Payload) int {
	subs, err := p.Subscriptions(user)
	if err != nil {
		log.Printf("push: %v", err)
		return 0
	}
	var (
		ok   atomic.Int32
		wg   sync.WaitGroup
		gate = make(chan struct{}, sendParallel)
	)
	for _, s := range subs {
		if s.Quiet {
			continue
		}
		pl := pl
		if pl.For != nil {
			var want bool
			if pl, want = pl.For(s); !want {
				continue
			}
		}
		if pl.Origin != nil && s.Hidden.Hides(*pl.Origin) {
			continue
		}
		if pl.State == "done" && s.NoFinished {
			continue
		}
		if pl.State == "quota" && !s.QuotaReset {
			continue
		}
		gate <- struct{}{}
		wg.Go(func() {
			defer func() { <-gate }()
			ok.Add(int32(p.deliver(s, pl)))
		})
	}
	wg.Wait()
	return int(ok.Load())
}

// sendParallel is how many push services Notify waits on at once: one that hangs until sendTimeout must not hold
// back a user's other devices.
const sendParallel = 4

// sendTimeout bounds one send to a push service, the answer included.
const sendTimeout = 15 * time.Second

// pushClient sends to the push services: webpush-go's own default is an
// http.Client without a timeout.
var pushClient = httpguard.NewClient()

// NotifyOne sends to the one subscription of a user with this endpoint
// (the test goes to the device that asked) and
// returns how many accepted it.
func (p *Pusher) NotifyOne(user, endpoint string, pl Payload) int {
	subs, err := p.Subscriptions(user)
	if err != nil {
		log.Printf("push: %v", err)
		return 0
	}
	for _, s := range subs {
		if s.Endpoint == endpoint {
			return p.deliver(s, pl)
		}
	}
	return 0
}

// deliver sends pl to one subscription: 1 when the push service took it.
func (p *Pusher) deliver(s Subscription, pl Payload) int {
	body, _ := json.Marshal(pl)
	if IsNative(s.Endpoint) { // the app reads it over the owner socket
		return p.deliverNative(s, pl, body)
	}
	var code int
	var err error
	if p.Send != nil {
		code, err = p.Send(s, body, p.keys)
	} else {
		code, err = p.webpushSend(s, body, p.keys, pl)
	}
	switch {
	case err != nil:
		log.Printf("push %s: %v", short(s.Endpoint), err)
	case code == 404 || code == 410:
		p.Unsubscribe(s.Endpoint)
		log.Printf("push %s: gone (%d), removed", short(s.Endpoint), code)
	case code >= 200 && code < 300:
		return 1
	default:
		log.Printf("push %s: status %d", short(s.Endpoint), code)
	}
	return 0
}

// Urgency is how hard the push service tries to reach a sleeping device
// (RFC 8030 5.3): a finished thread or summary waits
// for a device in low-battery mode; everything else wakes it.
func Urgency(pl Payload) webpush.Urgency {
	if pl.State == "done" || pl.State == "summary" {
		return webpush.UrgencyNormal
	}
	return webpush.UrgencyHigh
}

// Topic names a thread (or summary group) to the push service (RFC 8030 5.4),
// so a device that was offline gets only the newest push instead of stacking
// stale ones. "" for a push with no thread and no summary group. A topic is at
// most 32 characters of the base64url alphabet, so it is a hash of the key.
func Topic(pl Payload) string {
	var id string
	switch {
	case pl.ThreadID != "":
		id = pl.ThreadID
		if pl.Host != "" {
			id = pl.Host + "/" + id // two hosts' threads with one id are two topics
		}
	case pl.URL != "":
		id = "url:" + pl.URL
	case pl.State == "summary":
		title := pl.Title
		if title == "" {
			title = "Fyr"
		}
		id = "summary:" + title
	default:
		return ""
	}
	h := sha256.Sum256([]byte(id))
	return base64.RawURLEncoding.EncodeToString(h[:])[:32]
}

func (p *Pusher) webpushSend(s Subscription, body []byte, k Keys, pl Payload) (int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), sendTimeout)
	defer cancel()
	resp, err := webpush.SendNotificationWithContext(ctx, body, &webpush.Subscription{Endpoint: s.Endpoint,
		Keys: webpush.Keys{P256dh: s.Keys.P256dh, Auth: s.Keys.Auth}},
		&webpush.Options{HTTPClient: pushClient, Subscriber: p.Subject, VAPIDPublicKey: k.Public, VAPIDPrivateKey: k.Private,
			TTL: int((12 * time.Hour).Seconds()), Urgency: Urgency(pl), Topic: Topic(pl)})
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10)) // reuse the connection; a push service's answer is short
	return resp.StatusCode, nil
}

func short(s string) string {
	if len(s) > 48 {
		return s[:48] + "…"
	}
	return s
}

// PayloadFor builds the notification for a thread entering a state. The
// body starts with the inbox meta word, so the state reads first even when
// the title is long (design/mobile rule 12). the
// text is one plain line (Plain), and a part that is empty leaves no
// separator behind.
func PayloadFor(threadID, title, state, meta, detail string) Payload {
	var parts []string
	for _, x := range []string{meta, Plain(detail)} {
		if x != "" {
			parts = append(parts, x)
		}
	}
	body := strings.Join(parts, " · ")
	r := []rune(body)
	if len(r) > 180 {
		body = string(r[:179]) + "…"
	}
	return Payload{Title: title, Body: body, ThreadID: threadID, State: state}
}

var (
	mdFence   = regexp.MustCompile("(?m)^[ \t]*(?:```|~~~)[^\\n]*$")
	mdPrefix  = regexp.MustCompile(`(?m)^[ \t]*(?:#{1,6}[ \t]+|>[ \t]?|[-*+][ \t]+)`)
	mdLink    = regexp.MustCompile(`!?\[([^\]]+)\]\([^)\s]+\)`)
	mdStrike  = regexp.MustCompile(`~~([^~\n]+)~~`)
	plainMark = strings.NewReplacer("**", "", "`", "")
)

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_'
}

// stripDelim removes balanced Markdown emphasis delimiters (like "_", "*",
// "__") only when they sit on word boundaries, so identifiers such as
// "__init__.py", "foo_bar" and expressions like "a*b" stay intact.
func stripDelim(s, delim string) string {
	rs := []rune(s)
	dr := []rune(delim)
	dl := len(dr)
	if len(rs) < dl*2+1 {
		return s
	}
	matchAt := func(i int) bool {
		if i+dl > len(rs) {
			return false
		}
		for k := 0; k < dl; k++ {
			if rs[i+k] != dr[k] {
				return false
			}
		}
		return true
	}
	var out []rune
	for i := 0; i < len(rs); {
		if matchAt(i) && (i == 0 || !isWordRune(rs[i-1])) && i+dl < len(rs) && !unicode.IsSpace(rs[i+dl]) {
			// Look for matching closing delimiter on the same line.
			closeAt := -1
			for j := i + dl; j+dl <= len(rs); j++ {
				if rs[j] == '\n' {
					break
				}
				if matchAt(j) && j > i+dl && !unicode.IsSpace(rs[j-1]) {
					after := j + dl
					validEnd := after == len(rs) || (!isWordRune(rs[after]) && !(rs[after] == '.' && after+1 < len(rs) && isWordRune(rs[after+1])))
					if validEnd {
						closeAt = j
						break
					}
				}
			}
			if closeAt > 0 {
				out = append(out, rs[i+dl:closeAt]...)
				i = closeAt + dl
				continue
			}
		}
		out = append(out, rs[i])
		i++
	}
	return string(out)
}

// Plain is s as a notification shows it: one line, single spaces, without
// Markdown syntax (code fences, links, headings, bullets, bold, italics,
// strikethrough, inline code) that a notification would print literally.
func Plain(s string) string {
	s = mdFence.ReplaceAllString(s, "")
	s = mdPrefix.ReplaceAllString(s, "")
	s = mdLink.ReplaceAllString(s, "$1")
	s = mdStrike.ReplaceAllString(s, "$1")
	s = plainMark.Replace(s)
	s = stripDelim(s, "__")
	s = stripDelim(s, "_")
	s = stripDelim(s, "*")
	return strings.Join(strings.Fields(s), " ")
}
