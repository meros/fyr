package desktop

import (
	"crypto/rand"
	"encoding/hex"
	"log"
	"strings"
	"sync"

	"github.com/meros/fyr/internal/core"
)

// Note is one notification as the server gets it.
type Note struct {
	Summary, Body string
	Urgency       byte   // 0 low, 1 normal, 2 critical
	Replaces      uint32 // the notification it takes the place of, 0 for none
	Buttons       []Button
	Placeholder   string // in the reply's text field
	Silent        bool   // no sound: it changes one that is there
}

// Screen is the desktop's notification server.
type Screen interface {
	Post(Note) (uint32, error)
	CloseNote(id uint32)
}

// Pressed is fyrd's answer to a press (POST /push/native/act).
type Pressed struct {
	Code string // done, handled, changed, locked, offline or unsure
	Word string // the line for the owner
}

// Center keeps the desktop's notifications in step with fyrd's feed: one per
// thread (or per summary title), so a newer notice takes the older one's
// place. It holds no rule about threads: it draws what the front offered,
// sends back what was pressed, and shows the front's word when a press was
// refused. Nothing it does opens a window or takes the focus but the owner's
// own press (U26).
type Center struct {
	Screen Screen
	// Act sends a press. The same id again is the same press.
	Act func(notice, action, text, id string) (Pressed, error)
	// Open shows Fyr's window on a page.
	Open func(path string)

	mu     sync.Mutex
	server Server
	locked bool
	byKey  map[string]*shown
	byID   map[uint32]*shown
}

// shown is one notification on the screen, or a press of it on its way.
type shown struct {
	n        Notice
	key      string // what a newer one replaces it by: the ref, or a summary's title
	id       uint32
	hidden   bool              // shown with neutral text: the screen was locked
	word     string            // the front's word on a refused press, in the text's place
	typed    string            // the reply that was refused
	over     bool              // the offer no longer stands: no action, and no withdraw is about it
	pressing bool              // a press is on its way
	commands map[string]string // the id of each press made, by what was pressed
}

const (
	neutral    = "Something is new in Fyr"
	maxReply   = 8192
	typedShown = 300 // runes of a refused reply shown again
)

// SetServer: the notification server is another one now, or has other
// capabilities. What the old one showed went with it.
func (c *Center) SetServer(s Server) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.server = s
	c.byKey, c.byID = map[string]*shown{}, map[uint32]*shown{}
}

// Show posts a notice.
func (c *Center) Show(n Notice) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if n.Title == "" {
		n.Title = "Fyr"
	}
	key := n.Ref
	if key == "" && n.State == "summary" {
		key = "summary:" + n.Title
	}
	it := &shown{n: n, key: key}
	if old := c.byKey[key]; key != "" && old != nil {
		it.id = old.id
		c.drop(old)
	}
	c.post(it, false)
}

// post draws it. c.mu is held.
func (c *Center) post(it *shown, silent bool) {
	n := it.n
	note := Note{Summary: n.Title, Body: n.Body, Replaces: it.id, Silent: silent, Urgency: 1}
	// Critical would pass Do Not Disturb, which quiet hours are for, so
	// everything is normal; a finished thread or away summary is low.
	if n.State == "done" || n.State == "summary" {
		note.Urgency = 0
	}
	it.hidden = c.locked
	switch {
	case c.locked:
		note.Summary, note.Body = "Fyr", n.Private
		if note.Body == "" {
			note.Body = neutral
		}
	case it.over:
		note.Buttons = c.server.Buttons(Notice{})
	default:
		note.Buttons = c.server.Buttons(n)
		if n.Reply != nil {
			note.Placeholder = n.Reply.Placeholder
		}
	}
	if !c.locked && it.word != "" {
		note.Body = it.word
		if it.typed != "" {
			t := []rune(it.typed)
			if len(t) > typedShown {
				t = append(t[:typedShown], '…')
			}
			note.Body += "\nYour answer: " + string(t)
		}
	}
	if c.server.can("body-markup") {
		note.Body = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(note.Body)
	}
	id, err := c.Screen.Post(note)
	if err != nil {
		log.Printf("fyr-desktop: notify: %v", err)
		return
	}
	if c.byKey == nil {
		c.byKey, c.byID = map[string]*shown{}, map[uint32]*shown{}
	}
	delete(c.byID, it.id)
	it.id = id
	c.byID[id] = it
	if it.key != "" {
		c.byKey[it.key] = it
	}
}

// drop forgets it. c.mu is held.
func (c *Center) drop(it *shown) {
	if c.byID[it.id] == it {
		delete(c.byID, it.id)
	}
	if c.byKey[it.key] == it {
		delete(c.byKey, it.key)
	}
}

func (c *Center) close(it *shown) {
	c.drop(it)
	c.Screen.CloseNote(it.id)
}

// Closed: the server closed a notification. Most do that at a press too; the
// press's answer then puts its word in a new one.
func (c *Center) Closed(id uint32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if it := c.byID[id]; it != nil && !it.pressing {
		c.drop(it)
	}
}

// Withdraw: the thing was handled, here or elsewhere.
func (c *Center) Withdraw(notice string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, it := range c.byID {
		if notice != "" && it.n.ID == notice && !it.over {
			c.close(it)
		}
	}
}

// Stale closes the notifications that no longer fit thread threadID, now in
// state: those shown for another one (web/src/push.ts notificationIsStale,
// which the page applies to the service worker's). No thread and the state
// "summary" closes the summaries, as opening Fyr does.
func (c *Center) Stale(threadID, state string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, it := range c.byID {
		stale := false
		switch {
		case threadID == "" && state == "summary":
			stale = it.n.State == "summary"
		case it.n.Ref == "" || !RefHasThread(it.n.Ref, threadID):
		case it.n.State == "quota":
			stale = state == string(core.Working) || state == string(core.Settled) || state == string(core.Archived)
		default:
			stale = it.n.State != state
		}
		if stale {
			c.close(it)
		}
	}
}

// SetLocked: the screen is known to be locked, or no longer. False proves
// nothing (Sway's and Hyprland's lockers may not say so), and is no
// permission: there the lock screen covers the notifications.
func (c *Center) SetLocked(locked bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.locked = locked
	if locked {
		return
	}
	for _, it := range c.byID {
		if it.hidden {
			c.post(it, true)
		}
	}
}

// Invoked: the owner pressed a button of notification id, or the notification
// itself. It takes the press, and returns what is slow about it for the caller
// to run beside the server's next signals: the server closes a notification
// right after a press, and that must not come first.
func (c *Center) Invoked(id uint32, key string) func() {
	c.mu.Lock()
	defer c.mu.Unlock()
	it := c.byID[id]
	if it == nil || c.locked { // another app's, or nobody who unlocked
		return func() {}
	}
	switch key {
	case keyDefault, keyOpen, keyReplyOpen:
		path := pagePath(it.n.URL, it.n.Ref)
		return func() { c.Open(path) }
	case keyReply: // the text comes with NotificationReplied
		return func() {}
	}
	return c.press(it, key, "")
}

// Replied: the owner typed an answer in notification id. As Invoked.
func (c *Center) Replied(id uint32, text string) func() {
	text = strings.TrimSpace(text)
	c.mu.Lock()
	defer c.mu.Unlock()
	it := c.byID[id]
	if it == nil || c.locked || it.over || text == "" {
		return func() {}
	}
	if len(text) > maxReply {
		return func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			it.word, it.typed = "That answer is too long to send from here. Open Fyr.", text
			c.post(it, true)
		}
	}
	return c.press(it, "reply", text)
}

// press takes a press. c.mu is held; the func it returns sends it.
func (c *Center) press(it *shown, action, text string) func() {
	if it.pressing || it.over || it.n.ID == "" {
		return func() {}
	}
	it.pressing = true
	what := action + "\x00" + text
	if it.commands == nil {
		it.commands = map[string]string{}
	}
	cmd := it.commands[what]
	if cmd == "" {
		b := make([]byte, 16)
		rand.Read(b)
		cmd = "note-" + hex.EncodeToString(b)
		it.commands[what] = cmd
	}
	return func() { c.send(it, action, text, cmd) }
}

func (c *Center) send(it *shown, action, text, cmd string) {
	r, err := c.Act(it.n.ID, action, text, cmd)
	if err != nil {
		log.Printf("fyr-desktop: a press on a notification: %v", err)
		r = Pressed{Code: "unsure", Word: "Fyr did not answer. Press again, or open Fyr."}
	}

	if r.Code == "locked" {
		defer c.Open(pagePath(it.n.URL, it.n.Ref)) // the card, where the unlock asks
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	it.pressing = false
	here := c.byID[it.id] == it
	newer := it.key != "" && c.byKey[it.key] != nil && c.byKey[it.key] != it
	switch {
	case r.Code == "done" || r.Code == "locked":
		if here {
			c.close(it)
		}
	case newer: // the word would hide it
	case r.Code == "offline" || r.Code == "unsure":
		if here { // else it was withdrawn: handled after all
			it.word, it.typed = r.Word, text
			c.post(it, true)
		}
	default:
		it.word, it.typed, it.over = r.Word, text, true
		c.post(it, true)
	}
}
