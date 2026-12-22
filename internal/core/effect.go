package core

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

// Effects run by Fyr (decision 0020 (3), SPEC 5.10). A reduce returns them;
// the engine's runner executes each once and reports its result as an Input
// of kind effect.result with source effect:<id>, which this file reduces.
// This file holds all of it: Effect and its kinds, the agent's EffectReq,
// and the reduce of a result.

// KindEffectResult is the Input kind of an effect's result.
const KindEffectResult = "effect.result"

// Durable is true for an effect that does work outside Fyr (a merge, a
// script, a deploy): the runner stores it and runs it at most once, also
// across a restart. The agent's effects die with its process, as before.
func (e Effect) Durable() bool {
	return (e.Kind == EffectRun && e.AsRun().Request != nil) || e.Kind == EffectScript
}

// EffectResult is what the runner reports for one effect.
type EffectResult struct {
	Effect Effect `json:"effect"`
	OK     bool   `json:"ok"`
	Exit   int    `json:"exit,omitempty"`
	Text   string `json:"text,omitempty"`
}

// LostText is the result of an effect that was running when Fyr stopped:
// it is not run again (at most once).
const LostText = "Fyr restarted while this ran, so Fyr does not know whether it finished; it was not run again. Check its outcome before you retry."

func init() {
	RegisterKind(&InputKind{Name: KindEffectResult, From: observed, Reduce: reduceEffectResult})
}

func reduceEffectResult(r Rec, in Input, now time.Time) (Result, error) {
	x, err := argsOf[EffectResult](in)
	if err != nil {
		return Result{}, err
	}
	var res Result
	ef := x.Effect
	req := ef.AsRun().Request
	// V0.merge-settle: a merge the agent said is its last work needs it no more.
	if held := mergeHeldAgain(r.T, ef, x, now); held != nil {
		// V0.merge-pending-held: CI still runs on the asked head; the ask
		// waits for green again, and nobody hears of a failure.
		mergeResult(r.T, req, false, now)
		res.Events = append(res.Events, held...)
		return res, nil
	}
	settles, then := settlesOnLand(r.T, ef), thenOnLand(r.T, ef)
	if x.OK && ef.Press != nil && ef.Press.Action.Settle && (ef.Kind == EffectThread || ef.Press.Action.Request) { // V0.offer-new-settle, V0.delivered
		settles = true
		res.Events = append(res.Events, settleOnStart(r.T, ef.Press.Action, now)...)
	}
	quiet := x.OK && (settles || then != "") // V0.merge-then-stage: nor one that waits for a stage
	switch {
	case ef.Press != nil:
		p := ef.Press
		if h, err := HolderOf(r.T, p.On); err == nil {
			h.Ended(p.Action, x.OK, x.Exit, x.Text, now)
		}
		short := TruncTail(strings.TrimSpace(x.Text), 2000)
		res.Events = append(res.Events, Event{"action", pressData(p.On, p.Title, p.Action, map[string]any{"ok": x.OK, "exit": x.Exit, "output": short, "ended": true})})
	case ef.Kind == EffectRun && req != nil && ef.ByOwner:
		res.Events = append(res.Events, Event{"effect.result", map[string]any{"action": req.Action, "args": req.Args, "ok": x.OK, "text": ownerLine(*req, x.OK, x.Text), "output": TruncTail(strings.TrimSpace(x.Text), 2000), "by": "owner"}})
	case ef.Kind == EffectRun && req != nil:
		report(&res, *req, ef.Allow, x.OK, x.Text)
	case !x.OK:
		res.Events = append(res.Events, Event{"effect.error", map[string]any{"kind": ef.Kind, "error": x.Text}})
	}
	if quiet {
		for i := range res.Events {
			if d, _ := res.Events[i].Data.(map[string]any); (res.Events[i].Type == "effect.result" || res.Events[i].Type == "action") && d != nil {
				if settles {
					d["settles"] = true
				}
				if then != "" {
					d["then"] = then
				}
			}
		}
	}
	mergeResult(r.T, req, x.OK, now) // V0.merge-in-flight
	// V0.136: a merge Fyr ran that failed, whoever started it, marks the
	// change and tells the agent GitHub's words and the next step.
	if req != nil && req.Action == FyrMerge && !x.OK && (ef.Allow || ef.ByOwner || ef.Press != nil) {
		url, _ := req.Args["pr"].(string)
		res.Events = append(res.Events, mergeRefused(r.T, url, x.Text, now)...)
	}
	return res, nil
}

// report records the result of a request the agent made; the agent feed
// tells the agent (feed.go, the result rule).
func report(res *Result, req EffectReq, allowed, ok bool, text string) {
	if line := autoLine(req); line != "" { // V0.102
		text = strings.TrimSpace(line + " " + text)
	}
	data := map[string]any{"action": req.Action, "args": req.Args, "ok": ok, "text": text}
	if !allowed {
		data["declined"] = true
	}
	res.Events = append(res.Events, Event{"effect.result", data})
}

// ownerLine starts an owner effect's result with one plain sentence.
func ownerLine(req EffectReq, ok bool, text string) string {
	url, _ := req.Args["pr"].(string)
	pr := "the PR"
	if _, n := parsePRURL(url); n != 0 {
		pr = fmt.Sprintf("#%d", n)
	}
	var first string
	switch {
	case req.Action == FyrMerge && ok:
		method, _ := req.Args["method"].(string)
		first = fmt.Sprintf("You merged %s (%s).", pr, method)
	case req.Action == FyrMerge:
		first = fmt.Sprintf("Merging %s failed.", pr)
	case req.Action == FyrRerun && ok:
		first = fmt.Sprintf("You re-ran the failed checks of %s.", pr)
	case req.Action == FyrRerun:
		first = fmt.Sprintf("Re-running the failed checks of %s failed.", pr)
	default:
		return text
	}
	if strings.TrimSpace(text) == "" {
		return first
	}
	return first + "\n\n" + strings.TrimSpace(text)
}

// answerEffect is the owner's answer to an agent's effect request (5.10):
// a decline, and an old change ask Fyr does not run (review, approve,
// apply, revert: gone since V0.changes-code-only, but a stored one may still
// be open), are reported at once; a yes to a Fyr effect runs it.
func answerEffect(t *Thread, res *Result, req EffectReq, allow bool, decline Decline, now time.Time) {
	if ask, ok := strings.CutPrefix(req.Action, "change."); ok {
		title, _ := req.Args["title"].(string)
		if !allow {
			report(res, req, false, false, fmt.Sprintf("The owner said no to %s %q.", ask, title))
			return
		}
		report(res, req, true, true, fmt.Sprintf("The owner said yes to %s %q.", ask, title))
		return
	}
	if !allow {
		report(res, req, false, false, decline.text(req))
		if decline.Reason == DeclineNotYet && req.Action == FyrMerge {
			notYet(t, res, req)
		}
		return
	}
	res.Effects = append(res.Effects, Effect{Kind: EffectRun, Allow: true, RunFx: &RunFx{Request: &req}})
}

// Effect is work an owner command or an Input kind asks the host to do
// after its state change is stored. Apply never performs effects itself,
// so it stays pure.
//
// The fields every kind may carry sit on Effect; what one kind needs sits in
// its payload (EffectPayloads names them): a reduce sets only its kind's
// payloads, and the runner reads them with the As* methods. The payloads are
// embedded without a json tag, so encoding/json flattens their fields into
// the effect's object: the stored and wire JSON hold no payload names. The
// embedding order keeps each kind's keys in the order they have always been
// stored in (testdata/effects.golden), and no two payloads share a key: a
// shared key would make encoding/json drop it from both.
type Effect struct {
	// ID names the effect for its runner and its result (effect:<id>); the
	// engine sets it when it stores the reduce that returned it.
	ID   string     `json:"id,omitempty"`
	Kind EffectKind `json:"kind"`
	*SendFx
	*AnswerFx
	// Allow is the owner's yes: to a permission an EffectAnswer answers, or
	// to the request an EffectRun runs.
	Allow bool `json:"allow,omitempty"`
	*ModelFx
	*HandoverFx
	*RunFx
	// ByOwner marks an effect the owner started (V0.43): its result is
	// recorded in the thread and not sent to the agent.
	ByOwner bool `json:"byOwner,omitempty"`
	*ScriptFx
	*ThreadFx
	// Press is the owner's press this effect runs, when it is one: its
	// result ends the action's run.
	Press *Press `json:"press,omitempty"`
	*GitFx
	*MergeTextFx
	*TitleFx
	*MergeFx
}

// SendFx is a message for the agent: the payload of EffectSend, of
// EffectThread (its first message) and of EffectCancelMessage (MessageID
// only: the send to cancel).
type SendFx struct {
	Text   string  `json:"text,omitempty"`
	Images []Image `json:"images,omitempty"`
	// From is the thread whose agent sent this message (V0.22).
	From string `json:"from,omitempty"`
	// Resend: a send whose message the conversation already shows; only its
	// delivery is owed (V0.first-message-restart).
	Resend bool `json:"resend,omitempty"`
	// Attachments are ids of stored files (SPEC 0.5 V0.18).
	Attachments []string `json:"attachments,omitempty"`
	// MessageID names the message of a send, or the one to cancel (V0.33).
	MessageID string `json:"messageId,omitempty"`
}

// AnswerFx is the owner's answer to an open question: the payload of
// EffectAnswer, and of EffectCancel (DecisionID only: the question it
// withdraws). The owner's yes to a permission is Effect.Allow.
type AnswerFx struct {
	DecisionID string            `json:"decisionId,omitempty"`
	Answers    map[string]string `json:"answers,omitempty"`
	// Skipped are the questions of an ask the owner left unanswered on
	// purpose (V0.ask-cancel).
	Skipped []string `json:"skipped,omitempty"`
}

// ModelFx is a model choice: the payload of EffectSetModel, and the target
// model of an EffectHandover.
type ModelFx struct {
	Model string `json:"model,omitempty"`
	// Effort is the effort level (V0.50); nil leaves it.
	Effort *string `json:"effort,omitempty"`
}

// HandoverFx is the payload of EffectHandover, beside its ModelFx.
type HandoverFx struct {
	// Profile is the target of the handover (V0.45).
	Profile string `json:"profile,omitempty"`
	// AutoFallback marks an automatic mid-thread quota fallback handover (decision 0046 §5).
	AutoFallback bool `json:"autoFallback,omitempty"`
	// NoBrief skips rung 3 (brief) during handover: never ask an out-of-quota provider for a brief (decision 0046 §5).
	NoBrief bool `json:"noBrief,omitempty"`
	// FallbackReason and FallbackUntil carry the calm reason and reset time for an automatic quota fallback divider (decision 0046 §5).
	FallbackReason string     `json:"fallbackReason,omitempty"`
	FallbackUntil  *time.Time `json:"fallbackUntil,omitempty"`
}

// RunFx is the request an EffectRun runs (approved when Effect.Allow), and
// the payload of EffectAutoMergeSet.
type RunFx struct {
	Request *EffectReq `json:"request,omitempty"`
}

// ScriptFx is the payload of EffectScript: what it runs.
type ScriptFx struct {
	Script *Script `json:"script,omitempty"`
}

// ThreadFx is where an EffectThread starts its thread; its first message is
// the effect's SendFx.
type ThreadFx struct {
	Cwd string `json:"cwd,omitempty"`
	// Project files the thread.
	Project string `json:"project,omitempty"`
}

// GitFx is the payload of EffectGit: the folder's facts, read by the agent
// manager at the run's end.
type GitFx struct {
	Git *GitFacts `json:"git,omitempty"`
}

// MergeTextFx is the payload of EffectMergeText: the run count it reads.
type MergeTextFx struct {
	Run int `json:"run,omitempty"`
}

// TitleFx is the payload of EffectTitle: TitleAuto marks a title Fyr asked
// for by itself, and when: TitleAutoStart or TitleAutoGoal (V0.auto-title).
type TitleFx struct {
	TitleAuto string `json:"titleAuto,omitempty"`
}

// MergeFx is the payload of an EffectRun of FyrMerge, beside its RunFx:
// Settle and Then snapshot the change's V0.merge-settle / V0.merge-then-stage
// intent when the merge starts (V0.merge-settle-land-race), so a concurrent
// PR poll observing the merge before effect.result lands cannot erase the
// intent before reduceEffectResult checks it.
type MergeFx struct {
	Settle bool   `json:"settle,omitempty"`
	Then   string `json:"then,omitempty"`
}

// The As* methods read an effect's payload; a payload the effect does not
// carry reads as its zero value (a stored effect whose payload fields were
// all empty decodes without it).

func (e Effect) AsSend() SendFx           { return deref(e.SendFx) }
func (e Effect) AsAnswer() AnswerFx       { return deref(e.AnswerFx) }
func (e Effect) AsModel() ModelFx         { return deref(e.ModelFx) }
func (e Effect) AsHandover() HandoverFx   { return deref(e.HandoverFx) }
func (e Effect) AsRun() RunFx             { return deref(e.RunFx) }
func (e Effect) AsScript() ScriptFx       { return deref(e.ScriptFx) }
func (e Effect) AsThread() ThreadFx       { return deref(e.ThreadFx) }
func (e Effect) AsGit() GitFx             { return deref(e.GitFx) }
func (e Effect) AsMergeText() MergeTextFx { return deref(e.MergeTextFx) }
func (e Effect) AsTitle() TitleFx         { return deref(e.TitleFx) }
func (e Effect) AsMerge() MergeFx         { return deref(e.MergeFx) }

func deref[T any](p *T) T {
	if p == nil {
		var z T
		return z
	}
	return *p
}

// EffectPayloads names the payloads each kind may carry; a kind not listed
// carries none. CheckPayloads holds an effect to it.
var EffectPayloads = map[EffectKind][]string{
	EffectSend:          {"send"},
	EffectThread:        {"send", "thread"},
	EffectCancelMessage: {"send"},
	EffectAnswer:        {"answer"},
	EffectCancel:        {"answer"},
	EffectSetModel:      {"model"},
	EffectHandover:      {"model", "handover"},
	EffectRun:           {"run", "merge"},
	EffectAutoMergeSet:  {"run"},
	EffectScript:        {"script"},
	EffectGit:           {"git"},
	EffectMergeText:     {"mergeText"},
	EffectTitle:         {"title"},
}

// payloads names the payloads e carries.
func (e Effect) payloads() []string {
	var out []string
	for _, p := range []struct {
		name string
		set  bool
	}{{"send", e.SendFx != nil}, {"answer", e.AnswerFx != nil}, {"model", e.ModelFx != nil}, {"handover", e.HandoverFx != nil},
		{"run", e.RunFx != nil}, {"script", e.ScriptFx != nil}, {"thread", e.ThreadFx != nil}, {"git", e.GitFx != nil},
		{"mergeText", e.MergeTextFx != nil}, {"title", e.TitleFx != nil}, {"merge", e.MergeFx != nil}} {
		if p.set {
			out = append(out, p.name)
		}
	}
	return out
}

// checkEffectPayloads makes mustCarryOwnPayloads panic on an effect that
// carries another kind's payload; core's tests set it.
var checkEffectPayloads bool

func mustCarryOwnPayloads(fx []Effect) {
	if !checkEffectPayloads {
		return
	}
	for _, e := range fx {
		if err := e.CheckPayloads(); err != nil {
			panic(err)
		}
	}
}

// CheckPayloads reports a payload e carries that its kind does not take.
func (e Effect) CheckPayloads() error {
	for _, p := range e.payloads() {
		if !slices.Contains(EffectPayloads[e.Kind], p) {
			return fmt.Errorf("effect %s carries a %s payload", e.Kind, p)
		}
	}
	return nil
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

// ErrReportLater tells the engine that an effect reports its own result
// later (a deploy reports from the new daemon, SPEC 0.5 V0.13).
var ErrReportLater = errors.New("the effect reports its result later")

// EffectReq is an effect the agent asked Fyr to run (SPEC 5.10, V0.12).
type EffectReq struct {
	// ID is the effect that runs it, set by the runner; a result reported
	// later (a deploy) names it.
	ID     string         `json:"id,omitempty"`
	Action string         `json:"action"`
	Args   map[string]any `json:"args"`
	Reason string         `json:"reason,omitempty"`
	// Ask is the decision whose yes runs this effect (V0.merge-pending-held):
	// a merge the runner refuses only for pending CI puts that ask back.
	Ask string `json:"ask,omitempty"`
	// V0.merge-brief: on a merge ask, what the agent says of it and what
	// Fyr read of the PR when it was asked.
	Brief *MergeBrief `json:"brief,omitempty"`
	Facts *MergeFacts `json:"facts,omitempty"`
}

// EffectKind is what an Effect does.
type EffectKind string

const (
	EffectSend          EffectKind = "send"
	EffectAnswer        EffectKind = "answer"
	EffectInterrupt     EffectKind = "interrupt"
	EffectStop          EffectKind = "stop"
	EffectSetModel      EffectKind = "setModel"
	EffectRefresh       EffectKind = "refresh"
	EffectCancelMessage EffectKind = "cancelMessage"
	EffectHandover      EffectKind = "handover"
	// EffectRestart ends an unresponsive agent process and resumes its
	// session in a new one (V0.143).
	EffectRestart EffectKind = "restart"
	// EffectCancel withdraws an open question; the agent package sends it
	// to itself when the CLI cancels a request.
	EffectCancel EffectKind = "cancel"
	// EffectRun runs an approved EffectReq (SPEC 5.10): one of FyrEffects.
	EffectRun EffectKind = "effect"
	// EffectScript runs a script action's argv (V0.60).
	EffectScript EffectKind = "script.run"
	// EffectFeed asks the agent manager to deliver the thread's notices
	// (the agent feed, #47): a message that starts a turn when the agent is
	// idle; a running agent takes them at its next tool call.
	EffectFeed EffectKind = "agent.feed"
	// EffectThread starts a new thread with a first message (an agent
	// action pressed with in: "new").
	EffectThread EffectKind = "thread.create"
	// EffectGit reads git after a run (#35): the thread's folder facts it
	// carries, each workspace of its changes, and whether the branches of
	// the records it references merged or went. Each read lands as an
	// Input of a host change record.
	EffectGit EffectKind = "git.observe"
)
