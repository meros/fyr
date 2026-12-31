package core

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"time"
)

// A question asked with Fyr's ask tool. It is the same
// ask Decision the CLI's AskUserQuestion opens, with one difference: the
// agent is not waiting in a tool call. The Decision lives in the thread, not
// in the process, so it survives a restart and the agent can go on with
// other work; the owner's answer reaches the agent as a notice.
const (
	// KindAsk is the agent's ask {questions}.
	KindAsk = "ask.open"
	// SkippedAnswer is the answer logged for a question the owner skipped: no answer, and the agent is told so.
	SkippedAnswer = "(skipped)"

	// The limits of one ask: the card shows one question at a time with its
	// options in a row of four.
	maxAskQuestions = 4
	maxAskOptions   = 4
	// maxOpenAsks bounds the questions that wait at once on one thread.
	maxOpenAsks = 4
)

// AskArgs are ask's.
type AskArgs struct {
	ID        string     `json:"id"`
	Questions []Question `json:"questions"`
}

// NeedsProcess reports a Decision the agent process waits on in a request
// of its own (AskUserQuestion, a permission): it dies with the process. An
// effect ask and a question asked with Fyr's tool do not.
func (d Decision) NeedsProcess() bool { return d.Kind != DecisionEffect && !d.Async }

func init() {
	RegisterKind(&InputKind{Name: KindAsk, From: agentOnly, Reduce: reduceAsk})
}

func reduceAsk(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[AskArgs](in)
	if err != nil {
		return Result{}, err
	}
	t := r.T
	if t.ArchivedAt != nil {
		return Result{}, reject(RejectUnavailable, "The thread is archived")
	}
	qs, err := cleanQuestions(a.Questions)
	if err != nil {
		return Result{}, err
	}
	open := 0
	for _, d := range t.Decisions {
		if d.Kind != DecisionAsk || !d.Async {
			continue
		}
		if reflect.DeepEqual(d.Questions, qs) {
			return Result{Reply: d}, nil // asked already: one card
		}
		open++
	}
	if open >= maxOpenAsks {
		return Result{}, reject(RejectUnavailable, "%d of your questions already wait for the owner; wait for an answer first", open)
	}
	d := Decision{ID: a.ID, Kind: DecisionAsk, Assignee: Owner, Questions: qs, Async: true, CreatedAt: now}
	DecisionOpened(t, d)
	return Result{Reply: d, Events: []Event{{"decision.opened", map[string]any{"decision": d}}}}, nil
}

// cleanQuestions checks an ask's questions and trims their text. A question
// may have no options: the owner then answers in their own words.
func cleanQuestions(in []Question) ([]Question, error) {
	if len(in) == 0 || len(in) > maxAskQuestions {
		return nil, fmt.Errorf("%w: ask 1 to %d questions", ErrBadArgs, maxAskQuestions)
	}
	seen := map[string]bool{}
	out := make([]Question, 0, len(in))
	for _, q := range in {
		q.Question, q.Header = strings.TrimSpace(q.Question), strings.TrimSpace(q.Header)
		if q.Question == "" {
			return nil, fmt.Errorf("%w: a question has no text", ErrBadArgs)
		}
		if seen[q.Question] {
			return nil, fmt.Errorf("%w: the question %q is asked twice", ErrBadArgs, q.Question)
		}
		seen[q.Question] = true
		if len(q.Options) > maxAskOptions {
			return nil, fmt.Errorf("%w: %q has %d options; give at most %d (the owner can always answer in their own words)", ErrBadArgs, q.Question, len(q.Options), maxAskOptions)
		}
		labels := map[string]bool{}
		opts := make([]Option, 0, len(q.Options))
		for _, o := range q.Options {
			o.Label, o.Description = strings.TrimSpace(o.Label), strings.TrimSpace(o.Description)
			if o.Label == "" || labels[o.Label] {
				return nil, fmt.Errorf("%w: the options of %q need labels that differ", ErrBadArgs, q.Question)
			}
			labels[o.Label] = true
			opts = append(opts, o)
		}
		q.Options = opts
		out = append(out, q)
	}
	return out, nil
}

// stringsOf is the non-empty strings of a JSON list of arguments.
func stringsOf(v any) []string {
	raw, _ := v.([]any)
	out := make([]string, 0, len(raw))
	for _, x := range raw {
		if s, ok := x.(string); ok && strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

// answered logs the owner's answer to a question asked with Fyr's tool. A
// question the owner skipped is logged as skipped, so the agent does not
// take it for an answer.
func answered(res *Result, d Decision, answers map[string]string, skipped []string) {
	skip := map[string]bool{}
	for _, q := range skipped {
		skip[q] = true
	}
	var lines []string
	for _, q := range d.Questions {
		a := SkippedAnswer
		if !skip[q.Question] {
			a = answers[q.Question]
		}
		lines = append(lines, q.Question+" → "+a)
	}
	data := map[string]any{"id": d.ID, "answer": strings.Join(lines, "\n"), "asked": true}
	if len(skipped) > 0 {
		data["skipped"] = skipped
	}
	res.Events = append(res.Events, Event{"decision.closed", data})
}

// cancelled logs a question card the owner closed without answering it: the agent is told, since it waits on no tool call.
func cancelled(res *Result, d Decision) {
	var qs []string
	for _, q := range d.Questions {
		qs = append(qs, q.Question)
	}
	res.Events = append(res.Events, Event{"decision.closed", map[string]any{
		"id": d.ID, "answer": strings.Join(qs, "\n"), "cancelled": true, "asked": d.Async,
	}})
}

// askAnswerText is the agent's notice of the owner's answer.
func askAnswerText(answer string) string {
	s := "The owner answered your question: "
	if strings.Contains(answer, "\n") {
		s = "The owner answered your questions:\n"
	}
	s += answer
	if strings.Contains(answer, " → "+SkippedAnswer) {
		s += "\nA question marked " + SkippedAnswer + " was left without an answer on purpose: decide it yourself if you can, or go on without it; do not ask it again as it is."
	}
	return s
}

// askCancelText is the agent's notice of a question card the owner closed
// without answering: the agent is not left waiting for an answer.
func askCancelText(questions string) string {
	return "The owner cancelled your question without answering it:\n" + questions +
		"\nDecide it yourself if you can, or stop and say what you need; do not ask it again as it is."
}

// canRequest checks an agent's request of a Fyr effect: its args, and the
// effect's guard, the same one the owner's command and press use (#31).
// A merge is bound to the head Fyr reads when the agent asks; the
// guard comes first, so a blocked PR says why before a missing head does.
func canRequest(t *Thread, fx *FyrEffect, args map[string]any) error {
	if fx.ID == FyrMerge {
		fixHead(t, args)
		if why := notYetHeld(t, args); why != "" {
			return errors.New(why)
		}
	}
	guard := fx.Guard
	if fx.ID == FyrMerge {
		guard = prGuardOpts(true, false)
	}
	if why := guard(t, args); why != "" {
		return fmt.Errorf("Fyr cannot %s now: %s", strings.ToLower(fx.Label), why)
	}
	if err := fx.Check(args); err != nil {
		return err
	}
	if fx.ID == FyrMerge {
		return checkSensitiveDone(t, args)
	}
	return nil
}

// openRequest opens the owner's Decision for an agent's request; a merge
// ask goes through the CI gate first.
func openRequest(t *Thread, id string, req EffectReq, now time.Time) (Result, error) {
	d := Decision{ID: id, Kind: DecisionEffect, Assignee: Owner, Effect: &req, CreatedAt: now}
	if req.Action == FyrMerge {
		return openMergeAsk(t, d)
	}
	DecisionOpened(t, d)
	return Result{Events: []Event{{"decision.opened", map[string]any{"decision": d}}}}, nil
}

// NotFyrRepoText is why a thread that is not on Fyr's own repo cannot ask
// to deploy Fyr.
const NotFyrRepoText = "Only a thread that works on Fyr's own repository may ask to deploy Fyr. For a deploy the owner must approve, call run_request with the command and the why."

func reduceChangeRequest(r Rec, in Input, now time.Time) (Result, error) {
	a, err := argsOf[ChangeRequest](in)
	if err != nil {
		return Result{}, err
	}
	if line, gone := goneAsks[a.Ask]; gone {
		return Result{}, errors.New(line)
	}
	if !slices.Contains(ChangeAsks(), a.Ask) {
		return Result{}, fmt.Errorf("ask must be one of %s", strings.Join(Names(ChangeAsks()), ", "))
	}
	if a.Ask == AskFyrDeploy && !a.FyrRepo {
		return Result{}, errors.New(NotFyrRepoText)
	}
	if a.Args == nil {
		a.Args = map[string]any{}
	}
	var c *Change
	var linked []Event
	if a.Change != "" || a.Ask != AskFyrDeploy { // a deploy needs no change
		if c, linked, err = requestedChange(r.T, a.Change, now); err != nil {
			return Result{}, err
		}
		if c.Phase.Ended() {
			return Result{}, fmt.Errorf("%q is %s", c.Title, c.Phase)
		}
	}
	action := "change." + string(a.Ask)
	if fx := FyrEffectFor(a.Ask); fx != nil { // merge, deploy: Fyr runs them
		action = fx.ID
		if _, ok := a.Args["pr"].(string); !ok && fx.OnPR && c != nil && c.PRURL() != "" {
			a.Args["pr"] = c.PRURL()
		}
		if pr, _ := a.Args["pr"].(string); fx.OnPR && pr == "" {
			return Result{}, errors.New(noPRText(c))
		}
		if err := canRequest(r.T, fx, a.Args); err != nil {
			return Result{}, err
		}
	}
	reply := ChangeRequestReply{ID: a.ID}
	if c != nil {
		if why, _ := a.Args["sensitive"].(string); why != "" && action == FyrMerge && c.Sensitive != why {
			c.Sensitive = why // the change keeps the mark
			c.UpdatedAt = now
		}
		a.Args["change"] = c.ID
		if _, ok := a.Args["title"]; !ok {
			a.Args["title"] = c.Title
		}
		cp := *c
		reply.Change = &cp
	}
	if a.Settle && action != FyrMerge {
		return Result{}, errors.New("settle goes only with ask \"merge\"")
	}
	if a.Then != nil && (action != FyrMerge || c == nil) {
		return Result{}, errors.New("then goes only with ask \"merge\" on a change")
	}
	if a.After != "" && (action != FyrMerge || c == nil) {
		return Result{}, errors.New("after goes only with ask \"merge\" on a change")
	}
	var after string
	if action == FyrMerge { // require exactly one of settle, then, or after
		after = cleanAfterOnLand(a.After)
		n := 0
		if a.Settle {
			n++
		}
		if a.Then != nil {
			n++
		}
		if after != "" {
			n++
		}
		if n == 0 {
			return Result{}, errors.New(`ask "merge" requires exactly one of settle: true (nothing is left once it lands), then: "<stage>" (next step is a check on a playbook stage), or after: "<short next step>" (what you will do right after it lands)`)
		}
		if n > 1 {
			return Result{}, errors.New(`settle, then and after exclude each other: pass exactly one of settle: true, then: "<stage>", or after: "<short next step>"`)
		}
	}
	if a.Brief != nil || a.Facts != nil {
		if action != FyrMerge {
			return Result{}, errors.New("brief goes only with ask \"merge\"")
		}
		if err := a.Brief.Check(); err != nil {
			return Result{}, err
		}
	}
	setPostMergeIntent := func() {
		if action != FyrMerge || c == nil {
			return
		}
		c.SettleOnLand, c.ThenOnLand, c.AfterOnLand = nil, nil, ""
		switch {
		case a.Settle:
			c.SettleOnLand = &SettleOnLand{At: now, Why: settleOnLandWhy(c), Auto: a.SettleAuto}
		case a.Then != nil:
			w := *a.Then
			w.At = now
			c.ThenOnLand = &w
		default:
			c.AfterOnLand = after
		}
		cp := *c
		reply.Change = &cp
	}
	req := EffectReq{Action: action, Args: a.Args, Reason: a.Reason, Brief: a.Brief, Facts: a.Facts}
	id, older := openAskLike(r.T, req)
	if id != "" { // a retry: the ask is open already
		setPostMergeIntent()
		reply.ID, reply.Again = id, true
		reply.Rebriefed = rebrief(r.T, id, a.Brief, a.Facts) // the same ask with a newer brief
		return Result{Events: linked, Reply: reply}, nil
	}
	if o := askElsewhere(a.Elsewhere, req); o != nil {
		reply.ID, reply.Elsewhere = o.ID, o
		return Result{Events: linked, Reply: reply}, nil
	}
	res, err := openRequest(r.T, a.ID, req, now)
	if err != nil {
		return Result{}, err
	}
	setPostMergeIntent()
	res.Events = append(append(linked, res.Events...), replaceAsks(r.T, older, a.ID)...)
	res.Reply = reply
	return res, nil
}

// rebrief puts a newer brief (and Fyr's newer read) on the open ask id, so
// an agent that asks again to add its brief or its shots is not told only
// "already asked" with the card unchanged. It reports a change.
func rebrief(t *Thread, id string, b *MergeBrief, f *MergeFacts) bool {
	if b == nil && f == nil {
		return false
	}
	for _, list := range [][]Decision{t.Decisions, t.HeldAsks} {
		for i := range list {
			d := &list[i]
			if d.ID != id || d.Effect == nil {
				continue
			}
			changed := false
			if b != nil {
				d.Effect.Brief, changed = b, true
			}
			if f != nil {
				d.Effect.Facts, changed = f, true
			}
			return changed
		}
	}
	return false
}

// requestedChange is the change a change_request names. A PR URL the thread
// does not track yet becomes its change, so Fyr watches the PR (it was
// effect_request's pr.merge): the thread's one open change on that
// repo that has a branch and no PR yet takes it, else Fyr makes a change for
// it.
func requestedChange(t *Thread, ref string, now time.Time) (*Change, []Event, error) {
	if c := FindChange(t, ref); c != nil {
		return c, nil, nil
	}
	if url, ok := CanonicalPR(ref); ok {
		if repo, n := parsePRURL(url); n != 0 {
			forgeLink(t, url, repo, n, now)
			if c := changeByPR(t, url); c != nil {
				return c, []Event{{"pr.linked", map[string]any{"url": url}}}, nil
			}
		}
	}
	return nil, nil, NoChange(ref)
}

// trackingChange is the thread's one open code change on repo that has a
// branch and no PR yet, or nil when there is none or more than one: the
// work a PR the agent names by URL belongs to.
func trackingChange(t *Thread, repo string) *Change {
	var found *Change
	for i := range t.Changes {
		x := &t.Changes[i]
		if x.Kind != KindCode || x.Branch == "" || x.PRURL() != "" || x.Phase.Ended() || x.IsDone() || x.Dismissed ||
			!sameRepo(x.Targets, repoTargets(prTargetRepo(repo))) {
			continue
		}
		if found != nil {
			return nil
		}
		found = x
	}
	return found
}

// openAskLike is the id of the thread's open or held ask for the same effect
// with the same args, or "": an agent that retries a
// call whose reply it lost gets the ask it made. A merge ask is one per PR: one on the same PR and head (a short SHA names
// the same commit) with the same method is the same ask, whatever change
// record it names; the other merge asks on that PR are older, and the new
// ask replaces them.
func openAskLike(t *Thread, req EffectReq) (string, []string) {
	want, _ := json.Marshal(req.Args)
	var older []string
	for _, d := range slices.Concat(t.Decisions, t.HeldAsks) {
		if d.Kind != DecisionEffect || d.Effect == nil || d.Effect.Action != req.Action {
			continue
		}
		if got, _ := json.Marshal(d.Effect.Args); string(got) == string(want) {
			return d.ID, nil
		}
		if req.Action != FyrMerge || !samePR(d.Effect.Args["pr"], req.Args["pr"]) {
			continue
		}
		if sameMerge(d.Effect.Args, req.Args) {
			return d.ID, nil
		}
		older = append(older, d.ID)
	}
	return "", older
}

// samePR reports two PR URLs that name one PR.
func samePR(a, b any) bool {
	x, _ := a.(string)
	y, _ := b.(string)
	cx, okx := CanonicalPR(x)
	cy, oky := CanonicalPR(y)
	return okx && oky && strings.EqualFold(cx, cy)
}

// sameHead reports two heads that name one commit: equal, or one a prefix
// of at least 7 characters of the other.
func sameHead(a, b any) bool {
	x, _ := a.(string)
	y, _ := b.(string)
	return SameHead(x, y) || SameHead(y, x)
}

// sameMerge reports two merge asks on one PR that ask the same: the same
// head, and the same args besides the change record that names the PR.
func sameMerge(a, b map[string]any) bool {
	if !sameHead(a["head"], b["head"]) {
		return false
	}
	rest := func(m map[string]any) string {
		c := maps.Clone(m)
		for _, k := range []string{"head", "change", "title", "pr"} {
			delete(c, k)
		}
		if c["method"] == "" || c["method"] == nil {
			c["method"] = "squash"
		}
		out, _ := json.Marshal(c)
		return string(out)
	}
	return rest(a) == rest(b)
}

// replaceAsks closes the thread's older asks that the ask by replaced. The owner sees the new ask instead; the
// agent made it, so nothing is told.
func replaceAsks(t *Thread, ids []string, by string) []Event {
	if len(ids) == 0 {
		return nil
	}
	var evs []Event
	drop := func(ds []Decision) []Decision {
		out := ds[:0:0]
		for _, d := range ds {
			if !slices.Contains(ids, d.ID) {
				out = append(out, d)
				continue
			}
			evs = append(evs, Event{"decision.closed", map[string]any{
				"id": d.ID, "answer": "replaced by a newer ask", "replaced": by,
				"action": d.Effect.Action, "args": d.Effect.Args,
			}})
		}
		if len(out) == 0 {
			return nil
		}
		return out
	}
	t.Decisions = drop(t.Decisions)
	t.HeldAsks = drop(t.HeldAsks)
	return evs
}

// AtHead names a merge ask as it stands at one head, for thread.answer's
// decisionId (decision 0057): Fyr updates an open ask in place when its branch
// moves, so its id alone does not say which code the owner saw. It is in the id
// and not an argument beside it, because a host from before it ignores an
// argument it does not know and would merge; such an id it does not find.
func AtHead(id, head string) string { return id + "@" + head }

// HeadNotSeen is the refusal of an answer to another head than the ask names now.
const HeadNotSeen = "The code changed after you saw this ask"

func init() {
	register(&OwnerCommand{Name: "thread.answer", Label: "Answer",
		Available: func(t *Thread, _ *View, _ time.Time) string {
			if len(t.Decisions) == 0 {
				return "Nothing to answer"
			}
			return ""
		},
		Apply: func(t *Thread, v *View, a Args, now time.Time) (Result, error) {
			id, seen, bound := a.Str("decisionId"), "", false
			find := func() int {
				return slices.IndexFunc(t.Decisions, func(d Decision) bool { return d.ID == id })
			}
			idx := find()
			if i := strings.LastIndex(id, "@"); idx < 0 && i > 0 {
				id, seen, bound = id[:i], id[i+1:], true
				idx = find()
			}
			if idx < 0 {
				return Result{}, fmt.Errorf("%w: no open decision %q", ErrBadArgs, id)
			}
			d := t.Decisions[idx]
			if bound && (!isMergeAsk(d) || !sameHead(d.Effect.Args["head"], seen)) {
				return Result{}, reject(RejectConflict, "%s", HeadNotSeen)
			}
			e := Effect{Kind: EffectAnswer, AnswerFx: &AnswerFx{DecisionID: id}}
			if d.Kind == DecisionAsk {
				raw, _ := a["answers"].(map[string]any)
				// a question may be sent unanswered, named in skipped.
				skip := map[string]bool{}
				for _, s := range stringsOf(a["skipped"]) {
					skip[s] = true
				}
				e.AnswerFx.Answers = map[string]string{}
				for _, q := range d.Questions {
					s, _ := raw[q.Question].(string)
					if skip[q.Question] {
						if strings.TrimSpace(s) != "" {
							return Result{}, fmt.Errorf("%w: question %q is answered and skipped", ErrBadArgs, q.Question)
						}
						e.AnswerFx.Skipped = append(e.AnswerFx.Skipped, q.Question)
						continue
					}
					if strings.TrimSpace(s) == "" {
						return Result{}, fmt.Errorf("%w: question %q has no answer", ErrBadArgs, q.Question)
					}
					e.AnswerFx.Answers[q.Question] = s
				}
				for s := range skip {
					if !slices.Contains(e.AnswerFx.Skipped, s) {
						return Result{}, fmt.Errorf("%w: %q is not a question of this card", ErrBadArgs, s)
					}
				}
				if len(e.AnswerFx.Answers) == 0 {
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
				// a yes whose effect must wait (a merge on pending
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
				req.Ask = d.ID
				answerEffect(t, &res, req, e.Allow, decline, now)
			case d.Kind == DecisionAsk && d.Async:
				// nobody waits in a tool call; the answer is logged.
				answered(&res, d, e.AnswerFx.Answers, e.AnswerFx.Skipped)
				stageAnswered(t, d, e.AnswerFx.Answers)
			default:
				res.Effects = []Effect{e}
			}
			return res, nil
		}})

	// the owner closes a question card without answering it.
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
				res.Effects = []Effect{{Kind: EffectCancel, AnswerFx: &AnswerFx{DecisionID: id}}}
			}
			return res, nil
		}})
}

const (
	KindChangeRequest  = "change.request"
	KindDecisionOpened = "decision.opened"
	KindDecisionGone   = "decision.withdrawn"
)

type (
	// ChangeRequest is the agent's change_request: a Decision for the
	// owner. FyrRepo: the thread works on Fyr's own repo (the engine reads
	// it), the only place a fyr.deploy may be asked.
	ChangeRequest struct {
		ID, Change, Reason string
		Ask                ChangeAsk
		Args               map[string]any
		FyrRepo            bool
		// Settle: the agent says nothing is left once the merge lands; SettleAuto is the project's "Agent says done"
		// read by the engine at the ask, as settle_request's auto.
		Settle, SettleAuto bool
		// Then: the agent waits for this playbook stage after the merge
		// lands, resolved by the engine.
		Then *ThenOnLand
		// After: the agent's short description of what it will do right
		// after the merge lands.
		After string
		// Elsewhere are the open and held merge asks of the host's other
		// threads, read by the engine at the ask.
		Elsewhere []OtherAsk
		// Brief is the agent's account of a merge ask and Facts what Fyr
		// read of the PR at the ask; both may be nil.
		Brief *MergeBrief
		Facts *MergeFacts
	}
	// OtherAsk is another thread's merge ask: its thread, its id, its
	// canonical PR URL and the head it asks about.
	OtherAsk struct {
		Thread, ID, PR, Head string
	}
	// ChangeRequestReply is what change_request returns: the change it asks
	// about (nil for a deploy that names none), the ask's id, and Again when
	// an identical ask was still open, so a retry adds nothing.
	ChangeRequestReply struct {
		Change *Change
		ID     string
		Again  bool
		// Elsewhere is the other thread's ask on the same PR and head that
		// stands for this one: no second card.
		Elsewhere *OtherAsk
		// Rebriefed: Again, and the open ask took the newer brief.
		Rebriefed bool
	}
)

func init() {
	RegisterKind(&InputKind{Name: KindChangeRequest, From: agentOnly, Reduce: reduceChangeRequest})
	RegisterKind(&InputKind{Name: KindDecisionOpened, From: observed, Reduce: func(r Rec, in Input, now time.Time) (Result, error) {
		d, err := argsOf[Decision](in)
		if err != nil {
			return Result{}, err
		}
		d.CreatedAt = now
		DecisionOpened(r.T, d)
		return Result{Events: []Event{{"decision.opened", map[string]any{"decision": d}}}}, nil
	}})
	RegisterKind(&InputKind{Name: KindDecisionGone, From: observed, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
		id, _ := in.Args.(string)
		DecisionClosed(r.T, id)
		return Result{Events: []Event{{"decision.closed", map[string]any{"id": id, "answer": "withdrawn"}}}}, nil
	}})
}
