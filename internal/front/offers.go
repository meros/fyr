package front

// Decision 0057, section 2: what a notification offers, from the thread as it
// is now, and the command each press is. Pure: the notices (notices.go) and the
// press (nativeact.go) use it.

import (
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/notify"
	"github.com/meros/fyr/internal/push"
)

// The ids of the actions, beside push.RoleOpen's. An answer is answer1…answer4,
// in the question's order.
const (
	actAnswer = "answer"
	actReply  = "reply" // the text field: the press carries text
	actMerge  = "merge"
	actNotNow = "notNow"
	actSettle = "settle"
	actSnooze = "snooze"
	actOpen   = push.RoleOpen
)

const (
	// A question's options are buttons when there are at most this many, each
	// at most this long; else the notification only opens it.
	maxAnswerActions = 4
	maxAnswerRunes   = 30
	// snoozeFor is what the notification's snooze is.
	snoozeFor = time.Hour
	// maxReplyBytes bounds the owner's typed reply.
	maxReplyBytes = 8 << 10
)

// offered is a notice before it is stored: what it is about, and the offer.
type offered struct {
	notice
	offer push.Offer
}

// offerFor is what a notification about d offers. atHead: the thread's host
// checks a merge's head with the answer (api.Capabilities.AnswerAtHead); for one
// that does not, Merge is not offered.
func offerFor(d api.Thread, atHead bool) offered {
	o := offered{notice: notice{Thread: d.ID, State: string(d.Attention.State)},
		offer: push.Offer{Private: push.PrivateText(string(d.Attention.State))}}
	add := func(id, label, role string, suggested bool) {
		o.offer.Actions = append(o.offer.Actions, push.Action{ID: id, Label: label, Role: role, Suggested: suggested})
	}
	open := func(label string) { o.offer.Actions = append(o.offer.Actions, push.OpenAction(label)) }
	reply := func(placeholder string) { o.offer.Reply = &push.ReplyField{Placeholder: placeholder} }
	can := func(kind string) bool { return d.Unavailable[kind] == "" }

	x := notify.FirstAsk(d.Decisions)
	switch {
	case d.Attention.State == core.Asking && x != nil:
		o.Decision = x.ID
		switch {
		case x.Kind == core.DecisionAsk && len(x.Questions) == 1 && !x.Questions[0].MultiSelect:
			q := x.Questions[0]
			o.Question = q.Question
			if answersFit(q.Options) {
				o.offer.Complete = true
				o.Answers = map[string]string{}
				for i, p := range q.Options {
					id := fmt.Sprintf("%s%d", actAnswer, i+1)
					o.Answers[id] = p.Label
					add(id, p.Label, push.RoleAnswer, p.Recommended)
				}
			} else {
				open("Open")
			}
			if can("thread.snooze") {
				add(actSnooze, "Snooze 1 hour", push.RoleSnooze, false)
			}
			reply("Answer in your own words")
		case isMergeAsk(x):
			o.Head, _ = x.Effect.Args["head"].(string)
			if c := mergeChange(d, x); c != nil && c.PR != nil {
				o.PR = c.PR.Number
			}
			if atHead && lowRiskMerge(d, x) {
				o.offer.Complete = true
				add(actMerge, "Merge", push.RoleMerge, false)
				add(actNotNow, "Not now", push.RoleDecline, false)
				open("Look first")
			} else {
				open("Look first")
				add(actNotNow, "Not now", push.RoleDecline, false)
			}
		default: // several questions, an approval, a command, another effect
			open("Open")
		}
	case d.Attention.State == core.Done || settleOffered(d):
		o.Run = runEnd(d)
		if can("thread.settle") && d.Attention.Group != core.GroupStopped && d.PinnedAt == nil {
			o.offer.Complete = true
			add(actSettle, "Settle", push.RoleSettle, false)
		}
		open("Open")
		if can("thread.send") {
			reply("Reply to the agent")
		}
	default:
		o.Run = runEnd(d)
		open("Open")
	}
	for _, a := range o.offer.Actions {
		o.Actions = append(o.Actions, a.ID)
	}
	if o.offer.Reply != nil {
		o.Actions = append(o.Actions, actReply)
	}
	return o
}

// openOffer is an offer about d that can only be opened: a goal that stands
// still, a quota window that reset. It is withdrawn as any other.
func openOffer(d api.Thread) offered {
	o := offered{notice: notice{Thread: d.ID, State: string(d.Attention.State), Actions: []string{actOpen}},
		offer: push.Offer{Actions: []push.Action{push.OpenAction("Open")}, Private: push.PrivateText(string(d.Attention.State))}}
	if x := notify.FirstAsk(d.Decisions); d.Attention.State == core.Asking && x != nil {
		o.Decision = x.ID
	}
	return o
}

// answersFit: every option can be a button. Never some of them (decision 0057:
// never a part as if it were the whole).
func answersFit(ps []core.Option) bool {
	if len(ps) == 0 || len(ps) > maxAnswerActions {
		return false
	}
	return !slices.ContainsFunc(ps, func(p core.Option) bool {
		return strings.TrimSpace(p.Label) == "" || utf8.RuneCountInString(p.Label) > maxAnswerRunes
	})
}

func settleOffered(d api.Thread) bool {
	return d.Attention.State == core.Blocked && d.Attention.Group == core.GroupSettle
}

func runEnd(d api.Thread) *time.Time {
	if d.Failure != nil {
		return &d.Failure.At
	}
	return d.RunEndedAt
}

func isMergeAsk(x *core.Decision) bool {
	return x.Kind == core.DecisionEffect && x.Effect != nil && x.Effect.Action == core.FyrMerge
}

// mergeChange is the thread's change whose pull request the merge ask x names.
func mergeChange(d api.Thread, x *core.Decision) *core.Change {
	url, _ := x.Effect.Args["pr"].(string)
	for i := range d.Changes {
		if c := &d.Changes[i].Change; url != "" && core.OnPR(c, url) {
			return c
		}
	}
	return nil
}

// lowRiskMerge: the merge may be approved on a notification. The agent calls it
// low risk; CI is green on the very head it asks for; and nothing Fyr knows asks
// for a look (a sensitive merge or path, a conflict, another ask on the thread,
// a merge only GitHub can do), as the Round's shared card has it (round.ts
// mergesTogether).
func lowRiskMerge(d api.Thread, x *core.Decision) bool {
	e := x.Effect
	c := mergeChange(d, x)
	if len(d.Decisions) != 1 || c == nil || c.PR == nil || e.Brief == nil || e.Brief.Risk != core.RiskLow || strings.TrimSpace(e.Brief.What) == "" {
		return false
	}
	pr, head := c.PR, ""
	head, _ = e.Args["head"].(string)
	if s, _ := e.Args["sensitive"].(string); s != "" || core.SensitiveWhy(c) != "" || (e.Facts != nil && len(e.Facts.Sensitive) > 0) {
		return false
	}
	return pr.State == core.PROpen && !pr.Draft && !pr.Conflict && pr.MissingScope == "" &&
		pr.Checks == core.ChecksPass && core.SameHead(pr.Head, head)
}

// press is the command a press of action on n is, and the line the owner reads
// when it went through.
type press struct {
	kind string
	args map[string]any
	word string
}

func pressOf(n notice, action, text string, atHead bool, now time.Time) press {
	switch action {
	case actMerge, actNotNow:
		args := map[string]any{"decisionId": n.Decision, "allow": action == actMerge}
		if action == actMerge || (atHead && n.Head != "") {
			args["decisionId"] = core.AtHead(n.Decision, n.Head) // the host checks the head with the answer
		}
		word := "Not now"
		if action == actMerge {
			word = "Merging"
			if n.PR > 0 {
				word = fmt.Sprintf("Merging #%d", n.PR)
			}
		} else {
			args["reason"] = core.DeclineNotYet
		}
		return press{"thread.answer", args, word}
	case actSettle:
		// now: a thread that began to run again, or was pinned, is refused.
		return press{"thread.settle", map[string]any{"now": true}, "Settled"}
	case actSnooze:
		until := now.Add(snoozeFor).Truncate(time.Second)
		return press{"thread.snooze", map[string]any{"until": until.Format(time.RFC3339)}, "Snoozed until " + until.Local().Format("15:04")}
	case actReply:
		if n.Question == "" {
			return press{"thread.send", map[string]any{"text": text}, "Sent"}
		}
		return answerPress(n, text)
	}
	return answerPress(n, n.Answers[action])
}

func answerPress(n notice, answer string) press {
	return press{"thread.answer", map[string]any{"decisionId": n.Decision, "answers": map[string]any{n.Question: answer}}, "Answered: " + shortLine(answer)}
}

// shortLine is s on one line, short enough for a notification.
func shortLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 60 {
		return string(r[:59]) + "…"
	}
	return s
}

// over tells whether n's offer no longer stands for d, the thread as it is now
// (nil: it is gone): the code and the line of a press that comes too late.
func (n notice) over(d *api.Thread, atHead bool) (code, word string, is bool) {
	if d == nil {
		return codeHandled, "The thread is gone", true
	}
	state := string(d.Attention.State)
	if n.Decision != "" {
		i := slices.IndexFunc(d.Decisions, func(x core.Decision) bool { return x.ID == n.Decision })
		if i < 0 {
			return codeHandled, "Already answered", true
		}
		if state != n.State {
			return codeHandled, movedOn(state), true
		}
		if n.Head == "" {
			return "", "", false
		}
		x := &d.Decisions[i]
		if head, _ := x.Effect.Args["head"].(string); !core.SameHead(head, n.Head) && !core.SameHead(n.Head, head) {
			return codeChanged, core.HeadNotSeen, true
		}
		if n.offers(actMerge) && !(atHead && lowRiskMerge(*d, x)) {
			return codeChanged, "This merge needs a look first", true
		}
		return "", "", false
	}
	if state != n.State {
		return codeHandled, movedOn(state), true
	}
	if n.offers(actSettle) && n.State == string(core.Blocked) && !settleOffered(*d) {
		return codeChanged, "The thread needs something else now", true
	}
	if end := runEnd(*d); n.Run != nil && end != nil && !end.Equal(*n.Run) {
		return codeChanged, "The thread worked again since", true
	}
	return "", "", false
}

// movedOn says what became of a thread the notification was about.
func movedOn(state string) string {
	switch core.State(state) {
	case core.Settled:
		return "Already settled"
	case core.Archived:
		return "Already archived"
	case core.Snoozed:
		return "Snoozed"
	case core.Seen:
		return "Already seen"
	case core.Working, core.Waiting:
		return "The thread works again"
	}
	return "The thread moved on"
}
