package core

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// OldViewTyped is the mark a message typed on the View tab carried before
// V0.128 (V0.49). A send with it is an ordinary message, and a stored one
// reads as the owner's own.
const OldViewTyped = "view-typed"

// Args are the arguments of one command, as decoded from JSON.
type Args map[string]any

// The arguments the command's reduce sets for Apply, over anything the
// client sent: the sender's principal and the Input's actor.
const (
	ArgSentBy = "core.sentBy"
	ArgActor  = "core.actor"
)

func (a Args) Str(k string) string { s, _ := a[k].(string); return s }

// FromView marks a message sent by a press in the live view (V0.37).
const FromView = "view"

// FromHandover marks the messages Fyr sends during a handover (V0.45).
const FromHandover = "handover"

// Effect is work an owner command or an Input kind asks the host to do
// after its state change is stored. Apply never performs effects itself,
// so it stays pure.
type Effect struct {
	// ID names the effect for its runner and its result (effect:<id>); the
	// engine sets it when it stores the reduce that returned it.
	ID     string     `json:"id,omitempty"`
	Kind   EffectKind `json:"kind"`
	Text   string     `json:"text,omitempty"`
	Images []Image    `json:"images,omitempty"`
	// From is the thread whose agent sent this message (V0.22).
	From string `json:"from,omitempty"`
	// Resend: a send whose message the conversation already shows; only its
	// delivery is owed (V0.first-message-restart).
	Resend bool `json:"resend,omitempty"`
	// Attachments are ids of stored files (SPEC 0.5 V0.18).
	Attachments []string          `json:"attachments,omitempty"`
	DecisionID  string            `json:"decisionId,omitempty"`
	Answers     map[string]string `json:"answers,omitempty"`
	// Skipped are the questions of an ask the owner left unanswered on
	// purpose (V0.ask-cancel).
	Skipped []string `json:"skipped,omitempty"`
	Allow   bool     `json:"allow,omitempty"`
	Model   string   `json:"model,omitempty"`
	// Effort is the effort level of a setModel (V0.50); nil leaves it.
	Effort *string `json:"effort,omitempty"`
	// Profile is the target of a handover (V0.45).
	Profile string `json:"profile,omitempty"`
	// AutoFallback marks an automatic mid-thread quota fallback handover (decision 0046 §5).
	AutoFallback bool `json:"autoFallback,omitempty"`
	// NoBrief skips rung 3 (brief) during handover: never ask an out-of-quota provider for a brief (decision 0046 §5).
	NoBrief bool `json:"noBrief,omitempty"`
	// FallbackReason and FallbackUntil carry the calm reason and reset time for an automatic quota fallback divider (decision 0046 §5).
	FallbackReason string     `json:"fallbackReason,omitempty"`
	FallbackUntil  *time.Time `json:"fallbackUntil,omitempty"`
	// Request is the approved effect for Kind EffectRun.
	Request *EffectReq `json:"request,omitempty"`
	// ByOwner marks an effect the owner started (V0.43): its result is
	// recorded in the thread and not sent to the agent.
	ByOwner bool `json:"byOwner,omitempty"`
	// MessageID names the message of a send, or the one to cancel (V0.33).
	MessageID string `json:"messageId,omitempty"`
	// Script is what EffectScript runs; Cwd is where EffectThread starts.
	Script *Script `json:"script,omitempty"`
	Cwd    string  `json:"cwd,omitempty"`
	// Project files the thread EffectThread starts.
	Project string `json:"project,omitempty"`
	// Press is the owner's press this effect runs, when it is one: its
	// result ends the action's run.
	Press *Press `json:"press,omitempty"`
	// Git is the folder's facts of an EffectGit, read by the agent manager
	// at the run's end.
	Git *GitFacts `json:"git,omitempty"`
	// Run is the run count an EffectMergeText reads.
	Run int `json:"run,omitempty"`
	// TitleAuto marks an EffectTitle Fyr asked for by itself, and when:
	// TitleAutoStart or TitleAutoGoal (V0.auto-title).
	TitleAuto string `json:"titleAuto,omitempty"`
	// Settle and Then snapshot the change's V0.merge-settle / V0.merge-then-stage
	// intent when a merge effect starts (V0.merge-settle-land-race), so a
	// concurrent PR poll observing the merge before effect.result lands cannot
	// erase the intent before reduceEffectResult checks it.
	Settle bool   `json:"settle,omitempty"`
	Then   string `json:"then,omitempty"`
}

// Script is an exact command: argv in dir, within a time limit.
type Script struct {
	Argv       []string `json:"argv"`
	Dir        string   `json:"dir,omitempty"`
	TimeoutSec int      `json:"timeoutSec,omitempty"`
	// Root runs argv as root through pkexec (V0.149).
	Root bool `json:"root,omitempty"`
	// Approval runs it through the root helper instead, with the passkey's
	// answer to the challenge the helper gave (V0.root-run, decision 0051 2):
	// never through pkexec, and never without root.
	Approval *RootApproval `json:"approval,omitempty"`
}

// RootApproval is a passkey's answer to the root helper's challenge for one
// Run as root press: the token names the request the host keeps open with
// the helper (V0.root-run).
type RootApproval struct {
	Token     string        `json:"token"`
	Assertion RootAssertion `json:"assertion"`
}

// RootAssertion is navigator.credentials.get's answer, base64url.
type RootAssertion struct {
	ID                string `json:"id"`
	ClientDataJSON    string `json:"clientDataJSON"`
	AuthenticatorData string `json:"authenticatorData"`
	Signature         string `json:"signature"`
}

// RootApprovalOf reads a press's root approval from its args: rootToken and
// assertion. ok is false when the press carries none.
func RootApprovalOf(args map[string]any) (RootApproval, bool) {
	tok, _ := args["rootToken"].(string)
	m, _ := args["assertion"].(map[string]any)
	if tok == "" || m == nil {
		return RootApproval{}, false
	}
	str := func(k string) string { s, _ := m[k].(string); return s }
	a := RootApproval{Token: tok, Assertion: RootAssertion{ID: str("id"), ClientDataJSON: str("clientDataJSON"), AuthenticatorData: str("authenticatorData"), Signature: str("signature")}}
	if a.Assertion.ID == "" || a.Assertion.ClientDataJSON == "" || a.Assertion.AuthenticatorData == "" || a.Assertion.Signature == "" {
		return RootApproval{}, false
	}
	return a, true
}

// Press is an action the owner pressed: where, and what it was.
type Press struct {
	On     string     `json:"on"`
	Title  string     `json:"title"`
	Action ActionSpec `json:"action"`
}

// Image is a pasted image, base64 encoded, sent to the agent as a content block.
type Image struct {
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

// OwnerCommand is one entry in the registry. Every surface (keys, buttons,
// palette, bulk selection) calls OwnerCommands through one command path.
type OwnerCommand struct {
	Name  string `json:"name"`
	Label string `json:"label"`
	Key   string `json:"key,omitempty"`
	Bulk  bool   `json:"bulk,omitempty"`
	// Available returns "" when the action can run, else the reason it cannot.
	Available func(t *Thread, v *View, now time.Time) string `json:"-"`
	// Apply changes t and v in place and returns what happened: the events
	// to log (an answer, a kept message) and the effects to run. The
	// command's reduce puts its "command" event first.
	Apply func(t *Thread, v *View, a Args, now time.Time) (Result, error) `json:"-"`
	// Agent: another thread's agent may send it too (thread_send,
	// thread_new), as an agent-source Input that names its thread in from.
	Agent bool `json:"-"`
	// Fields are the fields an argument writes, checked against Rights for
	// the sender (5.2).
	Fields map[string]Field `json:"-"`
}

var ErrBadArgs = errors.New("bad arguments")

// ErrReportLater tells the engine that an effect reports its own result
// later (a deploy reports from the new daemon, SPEC 0.5 V0.13).
var ErrReportLater = errors.New("the effect reports its result later")

func always(*Thread, *View, time.Time) string { return "" }

func notArchived(t *Thread, _ *View, _ time.Time) string {
	if t.ArchivedAt != nil {
		return "The thread is archived"
	}
	return ""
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
	by, actor := a.Str(ArgSentBy), a.Str(ArgActor)
	// Fyr's own messages go in as the owner's too, without a person's actor.
	if by == ByOwner && (strings.HasPrefix(actor, "device:") || strings.HasPrefix(actor, "local:")) {
		t.LastAsker = actor
	}
	if by == ByOwner { // V0.thread-issues: an issue the owner's message gives
		for _, u := range IssueURLsIn(a.Str("text")) {
			LinkIssue(t, Issue{URL: u, Via: IssueViaOwner}, now)
		}
	}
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
			dropNotYet(t)       // V0.quiet-void-notyet (2): the owner's message may be the go-ahead; another thread's is not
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

// OwnerCommands is the one list of owner commands.
var OwnerCommands = map[string]*OwnerCommand{}

// Ordered lists the registry in a stable order for clients.
func Ordered() []*OwnerCommand {
	out := make([]*OwnerCommand, 0, len(OwnerCommands))
	for _, a := range OwnerCommands {
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// register adds an owner command: to OwnerCommands (the list clients show)
// and as an Input kind the owner sends (decision 0020); an Agent command
// also from another thread's agent. Each argument in Fields is checked
// against Rights for the sender, and a sender that may not write the
// owner's seenAt leaves it as it was.
func register(a *OwnerCommand) {
	if a.Available == nil {
		a.Available = always
	}
	OwnerCommands[a.Name] = a
	from := ownerOnly
	if a.Agent {
		from = []string{ByOwner, ByAgent}
	}
	RegisterKind(&InputKind{Name: a.Name, From: from, Available: a.Available, Touch: true,
		Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
			by := in.Source.Principal()
			args := maps.Clone(mapArgs(in))
			if args == nil {
				args = Args{}
			}
			for k, f := range a.Fields {
				if _, set := args[k]; set {
					if err := CanWrite(f, by, "", "this thread"); err != nil {
						return Result{}, err
					}
				}
			}
			// Another thread's agent: the sending thread is the Input's, never
			// an argument; a thread it starts is its child.
			if by == ByAgent {
				args["from"], args["parent"] = in.From, in.From
			}
			// Who sent it, for an Apply that reads the sender (thread.send's
			// asker): set here, never taken from the client.
			args[ArgSentBy], args[ArgActor] = by, in.Actor
			if r.T.Profile == "" {
				r.T.Profile = r.DefaultProfile // before Apply, so a send reads the thread's account
			}
			seen := r.V.SeenAt
			out, err := a.Apply(r.T, r.V, args, now)
			if err != nil {
				return Result{}, err
			}
			if CanWrite(FieldViewSeen, by, "", "") != nil {
				r.V.SeenAt = seen
			}
			if r.T.Profile == "" {
				r.T.Profile = r.DefaultProfile // a command may have cleared it
			}
			ev := withActor(map[string]any{"action": a.Name, "commandId": in.CmdID}, in)
			if by != ByOwner {
				ev["by"], ev["from"] = by, in.From
			}
			res := Result{Events: append([]Event{{"command", ev}}, out.Events...), Effects: out.Effects}
			return res, nil
		}})
}

func init() {
	register(sendCommand("thread.create", "New thread"))
	register(sendCommand("thread.send", "Send"))

	register(&OwnerCommand{Name: "thread.answer", Label: "Answer",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if len(t.Decisions) == 0 {
				return "Nothing to answer"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			id := a.Str("decisionId")
			idx := -1
			for i, d := range t.Decisions {
				if d.ID == id {
					idx = i
				}
			}
			if idx < 0 {
				return Result{}, fmt.Errorf("%w: no open decision %q", ErrBadArgs, id)
			}
			d := t.Decisions[idx]
			e := Effect{Kind: EffectAnswer, DecisionID: id}
			if d.Kind == DecisionAsk {
				raw, _ := a["answers"].(map[string]any)
				// V0.ask-cancel: a question may be sent unanswered, named in skipped.
				skip := map[string]bool{}
				for _, s := range stringsOf(a["skipped"]) {
					skip[s] = true
				}
				e.Answers = map[string]string{}
				for _, q := range d.Questions {
					s, _ := raw[q.Question].(string)
					if skip[q.Question] {
						if strings.TrimSpace(s) != "" {
							return Result{}, fmt.Errorf("%w: question %q is answered and skipped", ErrBadArgs, q.Question)
						}
						e.Skipped = append(e.Skipped, q.Question)
						continue
					}
					if strings.TrimSpace(s) == "" {
						return Result{}, fmt.Errorf("%w: question %q has no answer", ErrBadArgs, q.Question)
					}
					e.Answers[q.Question] = s
				}
				for s := range skip {
					if !slices.Contains(e.Skipped, s) {
						return Result{}, fmt.Errorf("%w: %q is not a question of this card", ErrBadArgs, s)
					}
				}
				if len(e.Answers) == 0 {
					return Result{}, fmt.Errorf("%w: a card needs an answer to at least one question; cancel it to close it without one", ErrBadArgs)
				}
				e.Allow = true
			} else {
				e.Allow, _ = a["allow"].(bool)
			}
			var decline Decline
			if d.Kind == DecisionEffect && !e.Allow {
				var err error
				if decline, err = declineOf(a); err != nil {
					return Result{}, err
				}
			}
			if d.Kind == DecisionEffect {
				// V0.112: a yes whose effect must wait (a merge on pending
				// checks) is refused, and the ask stays open.
				if fx := FyrEffects[d.Effect.Action]; e.Allow && fx != nil && fx.Gate != nil {
					if why := fx.Gate(t, d.Effect.Args); why != "" {
						return Result{}, &Rejection{Code: RejectUnavailable, Reason: why}
					}
				}
			}
			t.Decisions = append(t.Decisions[:idx:idx], t.Decisions[idx+1:]...)
			if len(t.Decisions) == 0 {
				t.Decisions = nil
			}
			v.SeenAt = now
			var res Result
			switch {
			case d.Kind == DecisionEffect:
				// SPEC 5.10: the agent is not waiting; the owner's answer
				// settles here, or becomes the Fyr effect it approved.
				req := *d.Effect
				req.Ask = d.ID // V0.merge-pending-held
				answerEffect(t, &res, req, e.Allow, decline, now)
			case d.Kind == DecisionAsk && d.Async:
				// V0.ask-tool: nobody waits in a tool call; the answer is logged.
				answered(&res, d, e.Answers, e.Skipped)
				stageAnswered(t, d, e.Answers) // V0.playbook-moments
			default:
				res.Effects = []Effect{e}
			}
			return res, nil
		}})

	// V0.ask-cancel: the owner closes a question card without answering it.
	// The agent hears it, so it is not left waiting; a run that waits in the
	// tool call hears a deny.
	register(&OwnerCommand{Name: "thread.cancelAsk", Label: "Cancel question",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			for _, d := range t.Decisions {
				if d.Kind == DecisionAsk {
					return ""
				}
			}
			return "No question to cancel"
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			id := a.Str("decisionId")
			idx := -1
			for i, d := range t.Decisions {
				if d.ID == id {
					idx = i
				}
			}
			if idx < 0 {
				return Result{}, fmt.Errorf("%w: no open decision %q", ErrBadArgs, id)
			}
			d := t.Decisions[idx]
			if d.Kind != DecisionAsk {
				return Result{}, fmt.Errorf("%w: %q is not a question; answer it instead", ErrBadArgs, id)
			}
			t.Decisions = append(t.Decisions[:idx:idx], t.Decisions[idx+1:]...)
			if len(t.Decisions) == 0 {
				t.Decisions = nil
			}
			v.SeenAt = now
			var res Result
			cancelled(&res, d)
			if !d.Async { // a run waits in its tool call: withdraw it there
				res.Effects = []Effect{{Kind: EffectCancel, DecisionID: id}}
			}
			return res, nil
		}})

	register(&OwnerCommand{Name: "thread.interrupt", Label: "Stop run", Key: "Escape",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if !t.Running && t.Starting == nil {
				return "No run is going"
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, _ time.Time) (Result, error) {
			return Result{Effects: []Effect{{Kind: EffectInterrupt}}}, nil
		}})

	register(&OwnerCommand{Name: "thread.retry", Label: "Retry", Key: "r",
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Failure == nil {
				return "The last run did not fail"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			msg := "The last run stopped with an error (" + t.Failure.Message + "). Continue from where you stopped."
			revive(t, v, now)
			if !t.Running && t.Starting == nil {
				t.Starting = &now
			}
			return Result{Effects: []Effect{{Kind: EffectSend, Text: msg}}}, nil
		}})

	// V0.143: the agent process does not take what Fyr writes; end it and
	// resume the session, delivering the unread messages again.
	register(&OwnerCommand{Name: "thread.restart", Label: "Restart agent",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.Unresponsive == nil {
				return "The agent is responding"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			v.SeenAt = now
			return Result{Effects: []Effect{{Kind: EffectRestart}}}, nil
		}})

	register(&OwnerCommand{Name: KindChangeEnd, Label: "End this change",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			for i := range t.Changes {
				if !t.Changes[i].Phase.Ended() {
					return ""
				}
			}
			return "No change to end"
		},
		Apply: endChange})

	register(&OwnerCommand{Name: "thread.dismiss", Label: "Dismiss failure",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.Failure == nil {
				return "No failure to dismiss"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			t.Failure = nil
			resetAutoResumes(t)
			t.FallbackVisited = nil
			v.SeenAt = now
			return Result{}, nil
		}})

	// V0.203: Settle settles, now, whatever the thread is doing. A settled
	// thread does not run: a live run is stopped and the messages the agent
	// has not read are withdrawn. Args{"now": true} is the bulk form, which
	// leaves pinned and running threads alone.
	register(&OwnerCommand{Name: "thread.settle", Label: "Settle", Key: "e", Bulk: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Settle.At != nil {
				return "Already settled"
			}
			if t.Handover != nil {
				return "Wait for the handover to finish"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			bulk, _ := a["now"].(bool)
			if bulk && t.PinnedAt != nil {
				// V0.162: a bulk settle skips a pinned thread; only the
				// thread's own Settle (or unpin) lets it go.
				return Result{}, reject(RejectConflict, "A pinned thread settles only by its own Settle")
			}
			if bulk && (t.Running || t.Starting != nil) {
				return Result{}, reject(RejectConflict, "A running thread settles only by its own Settle")
			}
			var fx []Effect
			for _, m := range t.Outbox {
				fx = append(fx, Effect{Kind: EffectCancelMessage, MessageID: m.ID})
			}
			if t.Running || t.Starting != nil {
				fx = append(fx, Effect{Kind: EffectInterrupt})
			}
			settleNow(t, now)
			t.Failure = nil
			resetAutoResumes(t)
			t.FallbackVisited = nil
			v.SeenAt = now
			Unsnooze(v)
			return Result{Effects: fx}, nil
		}})

	// V0.203: the explicit wait. The thread settles when its work is done
	// (WorkDone). Off with a reason when there is nothing it could wait for.
	register(&OwnerCommand{Name: "thread.settleWhenDone", Label: "Settle when done",
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Settle.At != nil {
				return "Already settled"
			}
			if r := notArchived(t, v, now); r != "" {
				return r
			}
			switch {
			case settlesWhenDoneByOwner(t):
				return "Already set"
			case t.Failure != nil && ProviderWaitText(t, now) == "":
				return "The last run failed"
			case WorkDoneAt(t, now):
				return SettleDoneIdle
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, now time.Time) (Result, error) {
			SettleWhenDone(t, ByOwner, now)
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.unsettle", Label: "Unsettle", Bulk: true,
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.Settle.At == nil && !Settling(t) {
				return "Not settled"
			}
			return ""
		},
		// #33: clears the settle and every settle Rule, the agent's too.
		Apply: func(t *Thread, _ *View, _ Args, _ time.Time) (Result, error) {
			t.Settle = Settle{}
			t.SettleAsk = nil
			DropSettleRules(t)
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.settleWhenMerged", Label: "Settle when merged", Key: "m",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if OpenMain(t) == nil {
				return "No open PR"
			}
			if SettlesWhenMerged(t) {
				return "Already set"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			SettleWhenMerged(t, ByOwner, now)
			v.SeenAt = now
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.snooze", Label: "Snooze", Key: "s", Bulk: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Settle.At != nil {
				return "Settled threads do not snooze"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			until, err := time.Parse(time.RFC3339, a.Str("until"))
			if err != nil || !until.After(now) {
				return Result{}, fmt.Errorf("%w: until must be a future RFC 3339 time", ErrBadArgs)
			}
			Snooze(v, until, now)
			t.PinnedAt = nil // V0.104
			v.SeenAt = now
			return Result{}, nil
		}})

	// V0.185: until work is done. Off with a reason when no work goes on or
	// the thread needs the owner, so nothing is hidden silently.
	register(&OwnerCommand{Name: "thread.snoozeWhenDone", Label: "Snooze until work is done", Bulk: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.Settle.At != nil {
				return "Settled threads do not snooze"
			}
			if r := notArchived(t, v, now); r != "" {
				return r
			}
			return snoozeDoneReason(t, now)
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			SnoozeWhenDone(v, now)
			t.PinnedAt = nil // V0.104
			v.SeenAt = now
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.unsnooze", Label: "Unsnooze", Bulk: true,
		Available: func(_ *Thread, v *View, now time.Time) string {
			if until, _ := SnoozeOf(v); until == nil || !until.After(now) {
				return "Not snoozed"
			}
			return ""
		},
		Apply: func(_ *Thread, v *View, _ Args, _ time.Time) (Result, error) {
			Unsnooze(v)
			return Result{}, nil
		}})

	// V0.104: the owner pins a thread above every other; agents cannot.
	register(&OwnerCommand{Name: "thread.pin", Label: "Pin", Bulk: true,
		Available: func(t *Thread, v *View, now time.Time) string {
			if t.PinnedAt != nil {
				return "Already pinned"
			}
			if t.Settle.At != nil {
				return "Settled threads do not pin"
			}
			if until, _ := SnoozeOf(v); until != nil && until.After(now) {
				return "Snoozed threads do not pin"
			}
			return notArchived(t, v, now)
		},
		Apply: func(t *Thread, _ *View, _ Args, now time.Time) (Result, error) {
			t.PinnedAt = &now
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.unpin", Label: "Unpin", Bulk: true,
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.PinnedAt == nil {
				return "Not pinned"
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, _ time.Time) (Result, error) {
			t.PinnedAt = nil
			DropAutoSettle(t) // V0.106: what waited for the pin is dropped, not fired
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.archive", Label: "Archive", Key: "#", Bulk: true,
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.ArchivedAt != nil {
				return "Already archived"
			}
			// L3: archived threads have no live work. V0.101: an agent's ask
			// does not hold it; archiving voids the ask.
			if t.Running || t.RunningTasks() > 0 || slices.ContainsFunc(t.Decisions, Decision.NeedsProcess) {
				return "Stop the run first"
			}
			if t.Handover != nil {
				return "Wait for the handover to finish"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			t.ArchivedAt = &now
			t.Starting = nil
			t.MachineWait = nil
			t.PinnedAt = nil // V0.104
			t.SettleAsk = nil
			DropSettleRules(t)
			Unsnooze(v)
			return Result{Effects: []Effect{{Kind: EffectStop}}}, nil
		}})

	register(&OwnerCommand{Name: "thread.unarchive", Label: "Unarchive", Bulk: true,
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if t.ArchivedAt == nil {
				return "Not archived"
			}
			return ""
		},
		Apply: func(t *Thread, _ *View, _ Args, now time.Time) (Result, error) {
			t.ArchivedAt = nil
			// V0.quota-auto-continue: unarchiving a thread whose quota reset
			// already passed surfaces the failure for the owner instead of
			// launching a surprise run.
			if QuotaStopped(t) {
				if at := QuotaResumeAt(t); at != nil && !at.After(now) {
					t.QuotaResumes = MaxQuotaAutoResumes
				}
			}
			// V0.overload-retry: the same for a retry that came due meanwhile.
			if at := OverloadRetryAt(t); at != nil && !at.After(now) {
				f := *t.Failure
				f.Class = ClassAPI
				t.Failure = &f
				t.OverloadRetries, t.OverloadRetriedAt = 0, nil
			}
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.markSeen", Label: "Mark seen",
		// SPEC 6.4: up to the activityAt the client showed, never past now.
		Apply: func(_ *Thread, v *View, a Args, now time.Time) (Result, error) {
			upTo := now
			if s := a.Str("upTo"); s != "" {
				t, err := time.Parse(time.RFC3339Nano, s)
				if err != nil {
					return Result{}, fmt.Errorf("%w: upTo must be RFC 3339", ErrBadArgs)
				}
				if t.Before(now) {
					upTo = t
				}
			}
			if upTo.After(v.SeenAt) {
				v.SeenAt = upTo
			}
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.markUnseen", Label: "Mark unseen", Key: "u", Bulk: true,
		Apply: func(t *Thread, v *View, _ Args, now time.Time) (Result, error) {
			if t.ActivityAt.IsZero() {
				t.ActivityAt = now
			}
			v.SeenAt = t.ActivityAt.Add(-time.Millisecond)
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.setProject", Label: "Move to project", Fields: map[string]Field{"projectId": FieldThreadProject},
		// SPEC 0.5 V0.23: the engine checks that the project exists.
		// V0.30: "" unfiles the thread, still by hand, so matching leaves it.
		Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
			if _, ok := a["projectId"].(string); !ok {
				return Result{}, fmt.Errorf("%w: projectId is required (\"\" for no project)", ErrBadArgs)
			}
			t.ProjectID, t.ProjectManual = a.Str("projectId"), true
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.rename", Label: "Rename",
		Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
			s := strings.TrimSpace(a.Str("title"))
			if s == "" {
				return Result{}, fmt.Errorf("%w: empty title", ErrBadArgs)
			}
			t.Title, t.TitleBy = s, ByOwner
			return Result{}, nil
		}})

	register(&OwnerCommand{Name: "thread.setView", Label: "Live view", Fields: map[string]Field{"on": FieldThreadView},
		// SPEC 0.5 V0.37: the agent's prompt and tools change with the next
		// process, so the host restarts an idle one.
		Available: notArchived,
		Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
			on, ok := a["on"].(bool)
			if !ok {
				return Result{}, fmt.Errorf("%w: on must be true or false", ErrBadArgs)
			}
			if !SetView(t, on) { // V0.60: off drops the view's actions
				return Result{}, nil
			}
			return Result{Effects: []Effect{{Kind: EffectRefresh}}}, nil
		}})

	register(&OwnerCommand{Name: "thread.handover", Label: "Hand over",
		// SPEC 0.5 V0.45, decision 0013: only the owner starts it; the host
		// moves the context by the first rung that works.
		Available: func(t *Thread, v *View, now time.Time) string {
			if r := notArchived(t, v, now); r != "" {
				return r
			}
			switch {
			case t.Handover != nil:
				return "A handover is already going"
			case t.Running:
				return "Wait for the run to end"
			case len(t.Decisions) > 0:
				return "Answer the open question first"
			case len(t.Outbox) > 0:
				return "Wait until the agent has read your message"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			p := a.Str("profile")
			if p == "" {
				return Result{}, fmt.Errorf("%w: profile is required", ErrBadArgs)
			}
			if p == t.Profile {
				return Result{}, fmt.Errorf("%w: the thread already runs on %s", ErrBadArgs, p)
			}
			// V0.handover-revives-settled: handing over revives a settled or
			// snoozed thread (keeping Failure until handover.done so a failed
			// handover does not lose the failure).
			t.Settle = Settle{}
			t.SettleAsk = nil
			t.FallbackVisited = nil
			Unsnooze(v)
			t.Handover = &Handover{To: p, Model: a.Str("model"), At: now}
			v.SeenAt = now
			e := Effect{Kind: EffectHandover, Profile: p, Model: a.Str("model")}
			// V0.model-choice: the effort the owner picked for the target; absent keeps the thread's
			if _, ok := a["effort"]; ok {
				eff := a.Str("effort")
				t.Handover.Effort, e.Effort = &eff, &eff
			}
			return Result{Effects: []Effect{e}}, nil
		}})

	register(&OwnerCommand{Name: "thread.setModel", Label: "Change model",
		Available: notArchived,
		Apply: func(t *Thread, _ *View, a Args, _ time.Time) (Result, error) {
			m := a.Str("model")
			_, hasEffort := a["effort"]
			if m == "" && !hasEffort {
				return Result{}, fmt.Errorf("%w: empty model", ErrBadArgs)
			}
			if m == "" {
				m = t.Model
			}
			t.Model = m
			e := Effect{Kind: EffectSetModel, Model: m}
			if hasEffort {
				eff := a.Str("effort")
				t.Effort, e.Effort = eff, &eff
			}
			return Result{Effects: []Effect{e}}, nil
		}})
}

// placeholderChars is the longest first title before the made one
// (V0.auto-title (6)).
const placeholderChars = 60

// TitleFrom makes a first title from the first line of a prompt: the line,
// or its first sentence when the line is long, else the line cut at a word
// to placeholderChars. It stands until the start title (V0.auto-title).
func TitleFrom(text string) string {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(text), "\n", 2)[0])
	if line == "" {
		return "Image"
	}
	if utf8.RuneCountInString(line) <= placeholderChars {
		return line
	}
	if i := strings.IndexAny(line, ".?!"); i > 0 && i+1 < len(line) && line[i+1] == ' ' {
		if s := line[:i+1]; utf8.RuneCountInString(s) <= placeholderChars && len(strings.Fields(s)) >= 3 {
			return strings.TrimSuffix(s, ".")
		}
	}
	r := []rune(line)[:placeholderChars]
	cut := string(r)
	if i := strings.LastIndexByte(cut, ' '); i >= placeholderChars/2 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:-") + "…"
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
