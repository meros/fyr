package core

// One action model (#31; SPEC 5.1, decision 0018).
//
// ActionSpec is one thing the owner does with one press: id, label, how it
// runs (fyr: one of FyrEffects; script: an exact argv; agent: a prompt), and
// the digest of every field the owner saw; a press with another digest is 409.
// Actions {offers, runs} is the one component that holds specs and their last
// runs. Change, Thread and LiveView embed it; Holder declares, guards, starts
// and ends them the same way for all three.
// FyrEffects are the effects Fyr runs itself. Each has one Guard, used by
// every way to start it: the owner's command (the registry's Available), the
// press of a built-in offer, and the owner's yes to an agent's
// change_request. A PR effect asks the change that has the PR (#32).
// The registry stays the list of owner commands, each with Available.
// The agent hears the result of every fyr and script action.

import (
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"
	"time"
)

const (
	// maxOffers bounds the open actions of a holder: a Run card that ran
	// and ended does not count.
	maxOffers = 12
	// maxEndedCards is how many ended Run cards a holder keeps; a new card
	// drops the oldest beyond it. Their runs stay in the log.
	maxEndedCards = 20
	maxRuns       = 10
	maxScriptSec  = 3600
)

// ActionSpec is something the owner can do with one press.
type ActionSpec struct {
	ID string `json:"id"`
	// On is the holder for thread and view actions; a change's leave it empty.
	On     string   `json:"on,omitempty"`
	Label  string   `json:"label"`
	Run    RunKind  `json:"run"`
	Effect string   `json:"effect,omitempty"` // fyr: a key of FyrEffects
	Argv   []string `json:"argv,omitempty"`   // script
	Env    []string `json:"env,omitempty"`    // extra KEY=VALUE environment entries passed via exec.Cmd.Env
	Cwd    string   `json:"cwd,omitempty"`
	// TimeoutSec bounds a script; 0 is 600.
	TimeoutSec int    `json:"timeoutSec,omitempty"`
	Prompt     string `json:"prompt,omitempty"` // agent
	In         string `json:"in,omitempty"`     // agent: "this" or "new"
	// Settle is the agent's word on an in: "new" chip of the thread, or on a
	// Run card, that it is its last step: a successful start or an exit 0 does what
	// settle_request would, and SettleAuto is the project's setting for
	// that, read at the offer as for a merge ask's settle: true.
	Settle     bool `json:"settle,omitempty"`
	SettleAuto bool `json:"settleAuto,omitempty"`
	// When, Revision and OnOK exist only on a change: the phases it shows
	// in, the revision a script is bound to (like a saved plan), the phase a
	// successful script moves the change to.
	When     []Phase `json:"when,omitempty"`
	Revision string  `json:"revision,omitempty"`
	OnOK     Phase   `json:"onOk,omitempty"`
	Primary  bool    `json:"primary,omitempty"`
	// Request, Command, Why and Root are a run request's: the
	// shell text the owner sees and runs (argv is bash -c it), one line
	// why, and whether it runs as root through pkexec.
	Request bool   `json:"request,omitempty"`
	Command string `json:"command,omitempty"`
	Why     string `json:"why,omitempty"`
	Root    bool   `json:"root,omitempty"`
	// Optional is a run request nothing waits on: a
	// chip under the newest message, never in Your move or the dock.
	Optional bool `json:"optional,omitempty"`
	// AskedAt is when a run request was asked: one newer than a snooze ends
	// it. Nil on a card from before it was kept.
	AskedAt *time.Time `json:"askedAt,omitempty"`
	By      string     `json:"by"` // agent or observed
	Digest  string     `json:"digest"`
}

// ActionRun is one press of an action and its result. On names the holder
// ("thread" or "view"; "" on a change).
type ActionRun struct {
	On      string    `json:"on,omitempty"`
	Action  string    `json:"action"`
	Label   string    `json:"label"`
	By      string    `json:"by"`
	At      time.Time `json:"at"`
	Running bool      `json:"running,omitempty"`
	// Request marks a run of a Run card (ran).
	Request bool       `json:"request,omitempty"`
	OK      bool       `json:"ok"`
	Exit    int        `json:"exit,omitempty"`
	Output  string     `json:"output,omitempty"` // the last 4 KB
	EndedAt *time.Time `json:"endedAt,omitempty"`
}

// Actions are a holder's actions and their last runs. It has no methods, so
// embedding it adds only the two fields.
type Actions struct {
	Offers []ActionSpec `json:"offers,omitempty"`
	Runs   []ActionRun  `json:"runs,omitempty"`
}

func (a ActionSpec) digest() string {
	h := fnv.New64a()
	fmt.Fprintf(h, "%s\x00%s\x00%s\x00%s\x00%q\x00%s\x00%d\x00%s\x00%s\x00%q\x00%s\x00%s", a.On, a.Label, a.Run, a.Effect, a.Argv, a.Cwd, a.TimeoutSec, a.Prompt, a.In, a.When, a.Revision, a.OnOK)
	if a.Request { // what the card shows; older digests stay as they were
		fmt.Fprintf(h, "\x00%q\x00%q\x00%t", a.Command, a.Why, a.Root)
		if a.Optional { // older digests stay as they were
			fmt.Fprint(h, "\x00optional")
		}
	}
	if len(a.Env) > 0 { // older digests without Env stay identical
		fmt.Fprintf(h, "\x00%q", a.Env)
	}
	return fmt.Sprintf("%016x", h.Sum64())
}

// Holder is one Actions with what guards it: a change, the thread or its view.
type Holder struct {
	*Actions
	// Change is set when the holder is a change: phases, revisions and
	// conditions apply.
	Change *Change
	On     string
	t      *Thread
}

// HolderOf finds the holder for on: "thread", "view", or a change id or key.
func HolderOf(t *Thread, on string) (Holder, error) {
	switch on {
	case OnThread:
		return Holder{Actions: &t.Actions, On: on, t: t}, nil
	case OnView:
		if !t.ViewOn() {
			return Holder{}, errors.New("this thread has no live view; publish one with view_publish first, or use on: \"thread\"")
		}
		return Holder{Actions: &t.Live.Actions, On: on, t: t}, nil
	}
	if c := FindChange(t, on); c != nil {
		return Holder{Actions: &c.Actions, Change: c, t: t}, nil
	}
	return Holder{}, fmt.Errorf("no change %q in this thread; on is \"thread\", \"view\" or a change's id or key", on)
}

// Declare adds or replaces an action the agent declared. A script
// needs argv; an agent action a prompt; ids starting with "fyr." are Fyr's.
// The digest covers every field, so an action changed after the owner looked
// does not run on the old press.
func (h Holder) Declare(a ActionSpec) error { return h.declare(a, false, nil) }

// declare is Declare; request: run_request declares it, and only
// it may. skip names actions that go once it is declared (the waiting cards
// a new Run card replaces): they hold no slot for it.
func (h Holder) declare(a ActionSpec, request bool, skip map[string]bool) error {
	if a.Request != request {
		return errors.New("a run request is declared with run_request")
	}
	if !request {
		a.Command, a.Why, a.Root, a.Optional = "", "", false, false
	}
	a.ID, a.Label = strings.TrimSpace(a.ID), strings.TrimSpace(a.Label)
	if a.ID == "" || a.Label == "" {
		return errors.New("an action needs an id and a label")
	}
	if strings.HasPrefix(a.ID, "fyr.") {
		return errors.New(`action ids starting with "fyr." are Fyr's own`)
	}
	switch a.Run {
	case RunScript:
		if len(a.Argv) == 0 || strings.TrimSpace(a.Argv[0]) == "" {
			return errors.New("a script action needs argv: the program and its arguments, as a list")
		}
		if a.TimeoutSec < 0 || a.TimeoutSec > maxScriptSec {
			return fmt.Errorf("timeoutSec must be 0 to %d", maxScriptSec)
		}
		a.Prompt, a.In = "", ""
		if !a.Request || !a.Settle { // a Run card's settle: true
			a.Settle, a.SettleAuto = false, false
		}
	case RunAgent:
		if strings.TrimSpace(a.Prompt) == "" {
			return errors.New("an agent action needs a prompt")
		}
		if a.In == "" {
			a.In = "this"
		}
		if a.In != "this" && a.In != "new" {
			return errors.New(`in must be "this" or "new"`)
		}
		if a.Settle && (a.In != "new" || h.On != OnThread) {
			return errors.New(`settle is only for a chip on: "thread" with in: "new"`)
		}
		if !a.Settle {
			a.SettleAuto = false
		}
		a.Argv, a.Cwd, a.TimeoutSec, a.OnOK = nil, "", 0, ""
	default:
		return errors.New(`run must be "script" or "agent"`)
	}
	if h.Change == nil {
		if len(a.When) > 0 || a.Revision != "" || a.OnOK != "" {
			return errors.New("when, bind and onOk are for actions on a change")
		}
	} else {
		for _, p := range a.When {
			if !p.Valid() {
				return fmt.Errorf("when: unknown phase %q", p)
			}
		}
		if a.OnOK != "" && !a.OnOK.Valid() {
			return fmt.Errorf("onOk: unknown phase %q", a.OnOK)
		}
		if a.Revision == "newest" {
			if len(h.Change.Revisions) == 0 {
				return errors.New("the change has no revision to bind to; add one with change_update {revision}")
			}
			a.Revision = h.Change.Revisions[len(h.Change.Revisions)-1].ID
		}
	}
	a.On, a.By, a.Effect = h.On, ByAgent, ""
	a.Digest = a.digest()
	for i := range h.Offers {
		if h.Offers[i].ID == a.ID {
			h.Offers[i] = a
			return nil
		}
	}
	if h.openCount(skip) >= maxOffers {
		if a.Request {
			return fmt.Errorf("at most %d open actions here (Run cards that wait or run, and chips). Ask without alongside: true, and the new card replaces the cards that wait on the owner; or remove one with offer_action {on: %q, id, remove: true}", maxOffers, h.On)
		}
		return fmt.Errorf("at most %d open actions here; remove one with offer_action {on, id, remove: true}", maxOffers)
	}
	h.Offers = append(h.Offers, a)
	if a.Request {
		h.dropOldEnded()
	}
	return nil
}

// ended reports whether o is a Run card that ran and no longer runs: it
// keeps its place and result in the conversation but holds no slot.
func (h Holder) ended(o ActionSpec) bool {
	if !o.Request {
		return false
	}
	r := lastRunOf(h.Runs, o.ID, h.On)
	return r != nil && !r.Running
}

// openCount is how many of the holder's actions count toward maxOffers:
// all but ended Run cards and those in skip.
func (h Holder) openCount(skip map[string]bool) int {
	n := 0
	for _, o := range h.Offers {
		if !h.ended(o) && !skip[o.ID] {
			n++
		}
	}
	return n
}

// dropOldEnded keeps the newest maxEndedCards ended Run cards and drops the
// older ones; what they ran stays in the thread's log.
func (h Holder) dropOldEnded() {
	n := 0
	for _, o := range h.Offers {
		if h.ended(o) {
			n++
		}
	}
	if n <= maxEndedCards {
		return
	}
	drop := n - maxEndedCards
	keep := h.Offers[:0:0]
	for _, o := range h.Offers {
		if drop > 0 && h.ended(o) {
			drop--
			continue
		}
		keep = append(keep, o)
	}
	h.Offers = keep
}

// Remove drops an action the agent declared, and on a change its
// action:<id> condition (#35); its runs stay as history.
func (h Holder) Remove(id string) bool {
	for i, a := range h.Offers {
		if a.ID == id && a.By == ByAgent {
			h.Offers = append(h.Offers[:i:i], h.Offers[i+1:]...)
			if h.Change != nil {
				dropConditions(h.Change, CondAction(id))
			}
			return true
		}
	}
	return false
}

// Find is the action with id, or nil.
func (h Holder) Find(id string) *ActionSpec {
	for i := range h.Offers {
		if h.Offers[i].ID == id {
			return &h.Offers[i]
		}
	}
	return nil
}

// Available reports why the owner cannot press a now, or "". A fyr action
// also needs its effect's guard.
func (h Holder) Available(a ActionSpec) string {
	if c := h.Change; c != nil {
		if len(a.When) == 0 {
			if c.Phase.Ended() {
				return "The change is " + string(c.Phase)
			}
		} else if !slices.Contains(a.When, c.Phase) {
			return "Not while the change is " + string(c.Phase)
		}
		if a.Revision != "" && (len(c.Revisions) == 0 || c.Revisions[len(c.Revisions)-1].ID != a.Revision) {
			return "The change has a newer revision than " + a.Revision
		}
	}
	for _, r := range h.Runs {
		if r.Action == a.ID && r.Running {
			return "It is running"
		}
	}
	if c := h.Change; c != nil && a.Run == RunFyr && a.Effect == FyrMerge && c.InMerge() {
		return "It is merging" // however the merge was started
	}
	if a.Run == RunFyr {
		fx := FyrEffects[a.Effect]
		if fx == nil {
			return "Fyr has no effect " + a.Effect
		}
		return fx.Blocked(h.t, h.EffectArgs(a))
	}
	return ""
}

// EffectArgs are the arguments a fyr action runs its effect with: the PR of
// the change that holds it.
func (h Holder) EffectArgs(a ActionSpec) map[string]any {
	args := map[string]any{}
	if h.Change != nil {
		args["change"] = h.Change.ID
		if pr := h.Change.PRURL(); pr != "" {
			args["pr"] = pr
		}
	}
	return args
}

// Started records a press; Ended its result. On a change, a script that ends
// ok sets its condition ok and moves the change to OnOK, and a failed one
// sets it to fail, which blocks the thread. A failed script on the thread or
// its view is a failure line only; it moves ActivityAt so the owner sees it.
func (h Holder) Started(a ActionSpec, now time.Time) {
	h.Runs = append(h.Runs, ActionRun{On: h.On, Action: a.ID, Label: a.Label, By: ByOwner, At: now, Running: true, Request: a.Request})
	h.Runs = trimRuns(h.Runs, h.Offers)
	if h.Change != nil {
		h.Change.UpdatedAt = now
	}
}

func (h Holder) Ended(a ActionSpec, ok bool, exit int, output string, now time.Time) {
	output = TruncTail(output, 4096)
	for i := len(h.Runs) - 1; i >= 0; i-- {
		if r := &h.Runs[i]; r.Action == a.ID && r.Running {
			r.Running, r.OK, r.Exit, r.Output, r.EndedAt = false, ok, exit, output, &now
			break
		}
	}
	if !ok {
		h.t.ActivityAt = now
	}
	c := h.Change
	if c == nil || a.Run != RunScript {
		return
	}
	if ok {
		setCondition(c, CondAction(a.ID), CondOK, "", ByObserved, now)
		if a.OnOK != "" {
			setPhase(h.t, c, a.OnOK, ByOwner, now)
		}
	} else {
		setCondition(c, CondAction(a.ID), CondFail, fmt.Sprintf("%s failed (exit %d)", a.Label, exit), ByObserved, now)
	}
	c.UpdatedAt = now
}

// FyrEffect is an effect Fyr runs itself, whoever started it.
type FyrEffect struct {
	ID    string
	Label string
	// Ask is the change_request ask that requests it, or "".
	Ask ChangeAsk
	// OnPR: it acts on args.pr; the poller looks at the PR again after it.
	OnPR bool
	// Guard is why it cannot run now with these args, or "". It is checked
	// when it is offered, asked for, pressed and run.
	Guard func(t *Thread, args map[string]any) string
	// Gate is why the owner's yes or press, or Fyr's own approval, cannot
	// run it now, or "": what must also hold when it runs, but not when the
	// agent asks for it. A merge waits for CI.
	Gate func(t *Thread, args map[string]any) string
	// Check validates and completes the args.
	Check   func(args map[string]any) error
	Timeout time.Duration
}

// Blocked is why the effect cannot run now with these args: its Guard, then
// its Gate.
func (fx *FyrEffect) Blocked(t *Thread, args map[string]any) string {
	if why := fx.Guard(t, args); why != "" {
		return why
	}
	if fx.Gate != nil {
		return fx.Gate(t, args)
	}
	return ""
}

// FyrEffects are every effect Fyr runs, by id.
var FyrEffects = map[string]*FyrEffect{
	FyrMerge: {ID: FyrMerge, Label: "Merge PR", Ask: AskMerge, OnPR: true, Guard: prGuard(true), Gate: checksWait, Timeout: 10 * time.Minute,
		Check: func(a map[string]any) error {
			if err := needPR(a); err != nil {
				return err
			}
			if err := needHead(a); err != nil { // a merge is bound to a head
				return err
			}
			if err := checkSensitive(a); err != nil {
				return err
			}
			switch m, _ := a["method"].(string); m {
			case "":
				a["method"] = "squash"
			case "squash", "merge", "rebase":
			default:
				return fmt.Errorf("method %q must be squash, merge or rebase", m)
			}
			return nil
		}},
	FyrRerun: {ID: FyrRerun, Label: "Re-run failed checks", OnPR: true, Guard: prGuard(false), Check: needPR, Timeout: 10 * time.Minute},
	// A deploy installs a release, or builds a checkout, then drains for up
	// to 30 minutes (decision 0027).
	// Only a thread on Fyr's own repo may ask for it (reduceChangeRequest); the owner's own deploy is host.deploy.
	FyrDeploy: {ID: FyrDeploy, Label: "Deploy Fyr", Ask: AskFyrDeploy, Timeout: 60 * time.Minute,
		Guard: func(*Thread, map[string]any) string { return "" },
		Check: func(a map[string]any) error {
			if d, ok := a["dir"]; ok {
				if s, _ := d.(string); s == "" {
					return errors.New("args.dir, when given, must be the Fyr checkout to build")
				}
			}
			return nil
		}},
}

// fyrEffectByAsk is FyrEffects by their change_request ask; two effects
// with one ask stop the build's first run.
var fyrEffectByAsk = func() map[ChangeAsk]*FyrEffect {
	m := map[ChangeAsk]*FyrEffect{}
	for _, fx := range FyrEffects {
		if fx.Ask == "" {
			continue
		}
		if m[fx.Ask] != nil {
			panic("two Fyr effects for the ask " + string(fx.Ask))
		}
		m[fx.Ask] = fx
	}
	return m
}()

// FyrEffectFor is the effect a change_request ask runs, or nil.
func FyrEffectFor(ask ChangeAsk) *FyrEffect { return fyrEffectByAsk[ask] }

func deployPrompt(c *Change) string {
	p := "The deploy of " + c.Title
	if pr := c.PRURL(); pr != "" {
		p += " (" + pr + ")"
	}
	if sha, _ := c.LandedCommit(); sha != "" {
		p += ", merge commit " + sha + ","
	}
	if k := condition(c, CondDeploy); k != nil && k.Reason != "" {
		p += " failed: " + k.Reason + "."
	} else {
		p += " failed."
	}
	for _, ev := range c.Evidence {
		if ev.Kind == "deploy-log" {
			p += " The log: " + ev.URL + "."
		}
	}
	return p + " Read the deployment's log, find the cause, and propose a fix with change_update before you change anything."
}

func reduceOffer(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[OfferArgs](in)
	if err != nil {
		return Result{}, err
	}
	h, err := HolderOf(r.T, a.On)
	if err != nil {
		return Result{}, err
	}
	where := a.On
	if h.Change != nil {
		where = fmt.Sprintf("the change %q", h.Change.Title)
		h.Change.UpdatedAt = now
	}
	if a.Remove {
		if !h.Remove(a.Spec.ID) {
			return Result{}, fmt.Errorf("no action %q of yours on %s", a.Spec.ID, where)
		}
		return Result{Reply: OfferReply{Where: where, Removed: true}}, nil
	}
	if err := h.Declare(a.Spec); err != nil {
		return Result{}, err
	}
	return Result{Reply: OfferReply{Label: h.Find(a.Spec.ID).Label, Where: where}}, nil
}

// reducePress is the owner's press (command action.run {on, action,
// digest}): the digest must be the one the owner saw, and the
// action must be available. The press starts the run; its effect does the
// work and its result ends it.
func reducePress(r Rec, in Input, now time.Time) (Result, error) {
	args := mapArgs(in)
	t := r.T
	on := args.Str("on")
	if on == "" {
		on = args.Str("change") // the first form
	}
	h, err := HolderOf(t, on)
	if err != nil {
		return Result{}, &Rejection{Code: RejectNotFound, Reason: err.Error()}
	}
	act := h.Find(args.Str("action"))
	if act == nil {
		return Result{}, reject(RejectNotFound, "no action %s", args.Str("action"))
	}
	if d := args.Str("digest"); d == "" || d != act.Digest {
		return Result{}, reject(RejectUnavailable, "The action changed since you saw it; look at it again.")
	}
	if why := h.Available(*act); why != "" {
		return Result{}, &Rejection{Code: RejectUnavailable, Reason: why}
	}
	// a passkey's approval is for a root script alone, and then
	// it runs through the root helper only.
	approval, approved := RootApprovalOf(args)
	if _, has := args["rootToken"]; (has || args["assertion"] != nil) && !approved {
		return Result{}, fmt.Errorf("%w: a root approval needs rootToken and a whole assertion", ErrBadArgs)
	}
	if approved && (act.Run != RunScript || !act.Root) {
		return Result{}, reject(RejectUnavailable, "a passkey approves only a Run as root card")
	}
	if last := lastRunOf(h.Runs, act.ID, h.On); last != nil && now.Sub(last.At) < PressTwice {
		// a page or a double tap that sends one press twice
		return Result{}, &Rejection{Code: RejectUnavailable, Reason: "It was just pressed"}
	}
	if last := lastRunOf(h.Runs, act.ID, h.On); act.Request && last != nil && !last.Running && last.OK && args["again"] != true {
		// a succeeded card runs again only after Fyr's
		// confirmation, which sends again: true.
		return Result{}, &Rejection{Code: RejectUnavailable, Reason: "It already succeeded; press Run again on its card and confirm"}
	}
	a, title := *act, "this thread"
	if h.Change != nil {
		on, title = h.Change.ID, fmt.Sprintf("the change %q", h.Change.Title)
	} else if on == OnView {
		title = "the live view"
	}
	req := h.EffectArgs(a)
	if a.Run == RunFyr && a.Effect == FyrMerge { // bound to the head the owner saw
		req["head"] = args.Str("head")
		if err := needHead(req); err != nil {
			return Result{}, fmt.Errorf("%w: %v", ErrBadArgs, err)
		}
		if why := headMoved(t, req); why != "" {
			return Result{}, &Rejection{Code: RejectUnavailable, Reason: why}
		}
	}
	h.Started(a, now)
	res := Result{Reply: map[string]any{"on": on, "action": a.ID},
		Events: []Event{{"action", withActor(pressData(on, title, a, map[string]any{"by": "owner"}), in)}}}
	press := &Press{On: on, Title: title, Action: a}
	switch a.Run {
	case RunFyr:
		res.Effects = []Effect{{Kind: EffectRun, Allow: true, Press: press, RunFx: &RunFx{Request: &EffectReq{Action: a.Effect, Args: req}}}}
	case RunAgent:
		msg := PressNotice(a.Label, title, a.Prompt)
		// every press runs until its result lands, so a second
		// press is "It is running"; a new thread follows this one.
		if a.In == "new" {
			res.Effects = []Effect{{Kind: EffectThread, Press: press, SendFx: &SendFx{Text: msg}, ThreadFx: &ThreadFx{Cwd: t.Cwd, Project: t.ProjectID}}}
		} else {
			res.Effects = []Effect{{Kind: EffectSend, Press: press, SendFx: &SendFx{Text: msg}}}
			markStarting(t, now) // the press starts a turn
		}
	case RunScript:
		dir := a.Cwd
		if dir == "" {
			dir = t.Cwd
		}
		sc := &Script{Argv: a.Argv, Env: slices.Clone(a.Env), Dir: dir, TimeoutSec: a.TimeoutSec, Root: a.Root}
		if approved {
			sc.Approval = &approval
		}
		res.Effects = []Effect{{Kind: EffectScript, Press: press, ScriptFx: &ScriptFx{Script: sc}}}
	}
	return res, nil
}

// PressTwice is how close a second press of one action counts as the same
// press.
const PressTwice = 2 * time.Second

// trimRuns keeps a holder's newest maxRuns runs, and the newest run of every
// action it still offers: a standing card whose run is
// dropped looks as if it never ran, so it would wait in the dock again with a
// plain Run, and a running one could be started a second time.
func trimRuns(runs []ActionRun, offers []ActionSpec) []ActionRun {
	if len(runs) <= maxRuns {
		return runs
	}
	standing := map[string]bool{}
	for _, o := range offers {
		standing[o.ID] = true
	}
	keep := make([]bool, len(runs))
	seen := map[string]bool{}
	for i := len(runs) - 1; i >= 0; i-- {
		r := runs[i]
		if len(runs)-i <= maxRuns || (standing[r.Action] && !seen[r.On+"\x00"+r.Action]) || r.Running {
			keep[i] = true
		}
		seen[r.On+"\x00"+r.Action] = true
	}
	out := runs[:0]
	for i, r := range runs {
		if keep[i] {
			out = append(out, r)
		}
	}
	return out
}

func lastRunOf(runs []ActionRun, action, on string) *ActionRun {
	for i := len(runs) - 1; i >= 0; i-- {
		if runs[i].Action == action && runs[i].On == on {
			return &runs[i]
		}
	}
	return nil
}

const (
	KindActionOffer = "action.offer"
	KindActionPress = "action.run"
)

type (
	OfferArgs struct {
		On     string
		Spec   ActionSpec
		Remove bool
	}
	OfferReply struct {
		Label, Where string
		Removed      bool
		// Replaced: the whys of the earlier cards this run request replaced.
		Replaced []string
	}
)

func init() {
	RegisterKind(&InputKind{Name: KindActionOffer, From: agentOnly, Reduce: reduceOffer})
	RegisterKind(&InputKind{Name: KindActionPress, From: ownerOnly, Reduce: reducePress})
}
