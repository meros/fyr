package core

import (
	"fmt"
	"strings"
	"time"
)

// The owner's and other agents' messages to a thread: thread.create and
// thread.send, and what any message does to the thread it reaches.

// OldViewTyped is the mark a message typed on the View tab carried before
// V0.128 (V0.49). A send with it is an ordinary message, and a stored one
// reads as the owner's own.
const OldViewTyped = "view-typed"

// FromView marks a message sent by a press in the live view (V0.37).
const FromView = "view"

// FromHandover marks the messages Fyr sends during a handover (V0.45).
const FromHandover = "handover"

// Image is a pasted image, base64 encoded, sent to the agent as a content block.
type Image struct {
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

func images(a Args) []Image {
	raw, _ := a["images"].([]any)
	var out []Image
	for _, r := range raw {
		m, _ := r.(map[string]any)
		mt, _ := m["mediaType"].(string)
		d, _ := m["data"].(string)
		if mt != "" && d != "" {
			out = append(out, Image{mt, d})
		}
	}
	return out
}

// revive is what any message from the user does to a thread: it clears the
// failure, the settle and the snooze, and counts as seeing the thread.
func revive(t *Thread, v *View, now time.Time) {
	t.Failure = nil
	resetAutoResumes(t)
	t.FallbackVisited = nil
	t.Settle = Settle{}
	dropSettleDone(t) // a new run: "when done" was for the last one
	t.SettleAsk = nil // V0.settle-request: so was the agent's word
	Unsnooze(v)
	v.SeenAt = now
}

func sendCommand(name, label string) *OwnerCommand {
	send := sendApply(name)
	return &OwnerCommand{
		Name: name, Label: label, Agent: true,
		Fields: map[string]Field{"projectId": FieldThreadProject, "view": FieldThreadView, "title": FieldThreadTitle},
		Available: func(t *Thread, v *View, now time.Time) string {
			if r := notArchived(t, v, now); r != "" {
				return r
			}
			if len(t.Decisions) > 0 {
				return "Answer the open question first"
			}
			if t.Handover != nil {
				return "Wait for the handover to finish"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			res, err := send(t, v, a, now)
			if err == nil {
				noteAsker(t, a, now)
			}
			return res, err
		},
	}
}

// noteAsker records who asked by a send: a person's device or Fyr's own
// local sender as the last asker, and the issues the owner's message names.
func noteAsker(t *Thread, a Args, now time.Time) {
	t.LastAsker = ""
	t.AskedByAgent = a.Str(ArgSentBy) == ByAgent
	if personSent(a) {
		t.LastAsker = a.Str(ArgActor)
	}
	if a.Str(ArgSentBy) == ByOwner { // V0.thread-issues: an issue the owner's message gives
		for _, u := range IssueURLsIn(a.Str("text")) {
			LinkIssue(t, Issue{URL: u, Via: IssueViaOwner}, now)
		}
	}
}

// personSent reports a send by the owner's own hand. Fyr's own messages go in
// as the owner's too, without a person's actor.
func personSent(a Args) bool {
	actor := a.Str(ArgActor)
	return a.Str(ArgSentBy) == ByOwner && (strings.HasPrefix(actor, "device:") || strings.HasPrefix(actor, "local:"))
}

// sendApply is thread.send's and thread.create's Apply before noteAsker.
func sendApply(name string) func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
	return func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
		text := strings.TrimSpace(a.Str("text"))
		imgs := images(a)
		atts := AttachmentIDs(a)
		// V0.empty-thread-start: a thread may start with no message; it
		// is made idle, and its agent starts with the first send.
		empty := text == "" && len(imgs) == 0 && len(atts) == 0
		if empty && name != "thread.create" {
			return Result{}, fmt.Errorf("%w: empty message", ErrBadArgs)
		}
		t.QuietMerge = "" // V0.200: whoever wrote wants to hear the answer
		if name == "thread.create" {
			t.Cwd = a.Str("cwd")
			if t.Cwd == "" {
				return Result{}, fmt.Errorf("%w: cwd is required", ErrBadArgs)
			}
			t.Model = a.Str("model")
			t.Effort = a.Str("effort")
			t.Profile = a.Str("profile")
			t.Title = a.Str("title")
			t.Parent = a.Str("parent")
			if on, _ := a["view"].(bool); on {
				SetView(t, true)
			}
			switch {
			case t.Title != "":
			case empty:
				t.Title, t.TitleAuto = EmptyTitle, TitleAutoEmpty // named by its first message
			default:
				t.Title, t.TitleAuto = PlaceholderTitle(text), TitleAutoFirst // V0.auto-title, V0.press-thread-title (2)
			}
			// V0.42: the engine checked that the project exists.
			if pid := a.Str("projectId"); pid != "" {
				t.ProjectID, t.ProjectManual = pid, true
			}
		}
		if empty { // only thread.create gets here: nothing to send, no run starts
			revive(t, v, now)
			return Result{}, nil
		}
		if t.TitleAuto == TitleAutoEmpty && t.TitleBy == "" {
			t.Title, t.TitleAuto = PlaceholderTitle(text), TitleAutoFirst // V0.auto-title, from the first message
		}
		settled := t.Settle.At != nil
		if a.Str("from") == "" {
			dropNotYet(t)      // V0.quiet-void-notyet (2): the owner's message may be the go-ahead; another thread's is not
			if personSent(a) { // V0.hold-and-stopped: the owner's word is the go-ahead
				t.Hold, t.StopAsked = nil, false
			}
			dropSettleOnLand(t) // V0.merge-settle (4), V0.merge-settle-send: only the owner's message drops settle: true; another thread's does not
			// V0.quota-account-out: the owner's message to a thread whose
			// account is out is kept for the reset, not sent to a run the
			// provider refuses.
			if id, held := holdSend(t, v, text, imgs, atts, now); held {
				return Result{Events: []Event{heldEvent(t, id)}}, nil // V0.quota-account-out: kept, not sent
			}
		}
		revive(t, v, now)
		if settled && a.Str("from") != "" {
			// V0.settle-merge-fixes (4): another agent's message to a
			// settled thread is answered, and the thread settles again
			// once its work is done; its own settle Rule fired already.
			SettleWhenDone(t, ByAgent, now)
		}
		if !t.Running && t.Starting == nil {
			// V0.starting-moves: the agent starts for this message;
			// the thread moves from the press, not from its first turn.
			t.Starting = &now
		}
		from := a.Str("from")
		if from == OldViewTyped {
			from = "" // V0.128: a stale client's View-tab message is an ordinary one
		}
		return Result{Effects: []Effect{{Kind: EffectSend, Text: text, Images: imgs, Attachments: atts, From: from}}}, nil
	}
}

// AttachmentIDs reads args.attachments, a list of stored file ids.
func AttachmentIDs(a Args) []string {
	raw, _ := a["attachments"].([]any)
	var out []string
	for _, x := range raw {
		if s, ok := x.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

func init() {
	register(sendCommand("thread.create", "New thread"))

	register(sendCommand("thread.send", "Send"))
}

const (
	KindMessageSent  = "message.sent"
	KindMessageState = "message.state"
	KindSendFailed   = "send.failed"
)

type (
	MessageSentArgs struct {
		ID    string
		First bool
		Log   []Event
		// Text is what went to the CLI (V0.143), kept in the outbox.
		Text string
		// Attachments are stored file ids attached to the message (decision 0046 §5).
		Attachments []string
		// Pending: recorded before the process has it (V0.first-message-restart);
		// From is the sending thread, kept for a resend.
		Pending bool
		From    string
	}
	MessageStateArgs struct{ ID, State string }
	SendFailedArgs   struct {
		Message string
		Log     []Event
	}
)

func init() {
	RegisterKind(&InputKind{Name: KindMessageSent, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, err := argsOf[MessageSentArgs](in)
		if err != nil {
			return Result{}, err
		}
		if a.First {
			// V0.settled-message-first: a run is work again.
			if r.T.Settle.At != nil {
				r.T.Settle = Settle{}
				dropSettleDone(r.T)
			}
			RunStarted(r.T, now)
		}
		SetOutbox(r.T, a.ID, "sent")
		if a.Text != "" {
			SetOutboxText(r.T, a.ID, a.Text)
		}
		if len(a.Attachments) > 0 {
			SetOutboxAttachments(r.T, a.ID, a.Attachments)
		}
		SetOutboxPending(r.T, a.ID, a.Pending, a.From)
		return Result{Events: a.Log}, nil
	}})
	RegisterKind(&InputKind{Name: KindMessageState, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, err := argsOf[MessageStateArgs](in)
		if err != nil {
			return Result{}, err
		}
		SetOutbox(r.T, a.ID, a.State)
		if a.State == "lost" {
			r.T.MessageLostAt = &now
		}
		return Result{Events: []Event{{"message.state", map[string]any{"id": a.ID, "state": a.State}}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindSendFailed, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		a, err := argsOf[SendFailedArgs](in)
		if err != nil {
			return Result{}, err
		}
		// V0.thread-invariants: clear any message marked lost/cancelled/read in the failure log.
		for _, ev := range a.Log {
			if ev.Type != "message.state" {
				continue
			}
			if d, ok := ev.Data.(map[string]any); ok {
				if id, _ := d["id"].(string); id != "" {
					if st, _ := d["state"].(string); st != "" && !Unread(st) {
						SetOutbox(r.T, id, st)
					}
				}
			}
		}
		RunEnded(r.T, &Failure{Class: "process", Message: a.Message, At: now}, now)
		return Result{Events: a.Log}, nil
	}})
}
