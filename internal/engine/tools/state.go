package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/mcp"
)

// The agent's reads of its own records and its rules: fyr_state (#47),
// watch (SPEC 7, #46) and settle_request (V0.settle-request).

// stateTool reads the current state of the thread's records (#47): the
// notices that start with [Fyr] are one sentence each and point here.
func stateTool(h Host) mcp.Tool {
	return mcp.Tool{Name: "fyr_state",
		Description: "Read the current state of this thread's records in Fyr in one compact form: the thread and its settle state, the changes with their PR, git and deploy conditions and actions, the live view, and the rules (your watches among them). Fyr's [Fyr] notices are one sentence each; read the details here instead of polling gh.",
		Schema:      Obj(map[string]any{"about": Str("Optional: thread, changes, view, rules, settle, or one change's id or key. Empty: everything.")}),
		Call: func(_ context.Context, th string, a map[string]any) (string, error) {
			t, _, ok := h.Shown(th)
			if !ok {
				return "", errors.New("no such thread")
			}
			return core.StateText(&t, SArg(a, "about"), h.Clock())
		}}
}

// watchTool is the agent's own Rules (SPEC 7, #46): arm a watch over Fyr's
// records that notifies the agent or settles the thread, or remove one.
func watchTool(h Host) mcp.Tool {
	cond := map[string]any{"type": "object", "description": `A condition over Fyr's records (never the network). One of: {"kind":"runEnded"} (your current run ends); {"kind":"changeReached","change":<id, key or PR URL>,"phase":<phase>} (landed is a merge; live is also landed); {"kind":"condition","change":<id or key>,"type":"checks"|"review"|"conflict"|"deploy"|...,"status":"ok"|"fail"|"pending"} (review: fail on a requested change or on any unresolved review thread, whoever left it and also when the review only commented; ok when approved with no thread open; pending while a required review waits; otherwise no review condition, so an ok watch never fires on a PR nobody must approve); {"kind":"headMoved","change":<id, key or PR URL>} (the change's PR head differs from the head when you armed it: a push by anyone, a bot, a person or you; fires once, and never on checks or reviews alone); {"kind":"at","at":<RFC 3339 time>}; {"kind":"quota","provider":<profile id, optional (default this thread's)>,"window":<"5 h"|"7 d"|"7 d Opus"|..., a window the provider reports, optional>} (when that provider's quota window resets; refused when no fresh reset time is known); {"kind":"idleFor","ms":<n>} (nothing happened on the thread for n ms); {"kind":"workDone"} (only alone, with then settle: no run or task is live, nothing waits for the owner, and no PR or branch of yours is still open); or {"any":[...]}, {"all":[...]}, {"not":{...}}.`}
	return mcp.Tool{Name: "watch",
		Description: "Watch something in Fyr and act once when it becomes true: then \"notify\" tells you (for example when CI on a change passes or a provider's quota window resets), then \"settle\" settles the thread (never while a run is live), for example when the owner says the thread is finished once a PR merges. It fires once, when the condition goes from false to true, and is then removed. A watch with then \"notify\" waits while the thread is settled, except one on a time or a quota reset (a wake-up): that stays armed, and when it fires the thread comes back. The same watch armed again returns the one already armed. The owner sees your watches on the thread. Remove one with {remove: <id>}.",
		Schema: Obj(map[string]any{
			"when":   cond,
			"then":   map[string]any{"type": "string", "enum": []string{"notify", "settle"}},
			"note":   Str("For notify: one sentence for yourself, what to do when it fires."),
			"remove": Str("The id of a watch of yours to remove; nothing else is needed."),
		}),
		Call: func(ctx context.Context, th string, a map[string]any) (string, error) {
			if id := SArg(a, "remove"); id != "" {
				if _, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindRuleRemove, Thread: th, Args: id}); err != nil {
					return "", err
				}
				return "Removed the watch " + id + ".", nil
			}
			var w core.When
			b, _ := json.Marshal(a["when"])
			if err := json.Unmarshal(b, &w); err != nil || a["when"] == nil {
				return "", errors.New("when must be a condition object")
			}
			if err := h.ResolveQuotaWhen(ctx, th, &w); err != nil {
				return "", err
			}
			id := newID("w_")
			out, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindRuleArm, Thread: th,
				Args: core.RuleArmArgs{ID: id, When: w, Then: SArg(a, "then"), Note: SArg(a, "note")}})
			if err != nil {
				return "", err
			}
			r, _ := out.(core.Rule)
			note := ""
			if SArg(a, "then") == "settle" {
				note = h.PinNote(th)
			}
			verb := "Armed"
			if r.ID != id && strings.HasPrefix(r.ID, "w_") { // V0.one-tool-vocabulary: a retry
				verb = "Already armed:"
			}
			return verb + " the watch " + r.ID + " (then " + SArg(a, "then") + "). Remove it with watch {remove: \"" + r.ID + "\"}." + note, nil
		}}
}

// SettleRequestDesc is settle_request's description (V0.settle-request, V0.merge-post-intent, V0.delivered).
const SettleRequestDesc = "Tell Fyr this thread's purpose is delivered, so it can leave the owner's inbox. Say what you delivered and where with kind and ref: merged (a change of this thread landed), pushed (ref: the commit; it is on a remote branch), ran (a Run card exited 0; ref: its id, default the newest), wrote (ref: the file's path), handoff (ref: the thread id or the person who has the rest), sent (a message, post, issue or mail left the host; ref: where), answered (your reply is the deliverable: an answer, a report, findings), cancelled (the owner called it off). Fyr checks what it can (a landed change, a Run card's exit, a commit on a remote, a file) and refuses a claim the facts contradict. Call it at the end of a turn when the work is delivered and nothing is left behind: every ask answered, no run_request or merge waiting, no PR open that still needs you, nothing the owner said they want next. Do not call it when the work is open-ended (you explored, proposed options or are in a discussion the owner will likely continue) or paused, while you wait on CI, a review, the owner or a job of your own, or when you just asked the owner something: the thread then waits for the owner with no Settle offer. Work left to another thread or person is a handoff. A wake-up of yours 4 h or more ahead (watch {kind: \"at\"} or {kind: \"quota\"}, then notify) does not keep the thread open: keep it armed and call this; it stays armed while the thread is settled and brings the thread back when it fires. When your last act is a merge, a Run card or a handoff chip, give settle: true on that call instead. The project decides what happens: on a project set to settle, Fyr settles the thread once the run ends and nothing waits (an answer once the owner has read it); on a project that asks, the owner sees a Settle chip with your why. A new message or run clears it, so call it again when a later turn delivers."

// settleRequestTool is settle_request (V0.settle-request, V0.delivered): the
// agent says what it delivered; the host checks what only it can; the
// project's AgentSettle decides whether Fyr settles or the owner does.
func settleRequestTool(h Host) mcp.Tool {
	return mcp.Tool{Name: "settle_request",
		Description: SettleRequestDesc,
		Schema: Obj(map[string]any{
			"why":  Str("A few words on why the work is done, not what the thread was about (the owner already sees its title): \"PR #12 merged\", \"question answered\", \"pushed to main\". The chip reads \"Settle: <why>\"."),
			"kind": map[string]any{"type": "string", "enum": core.Names(core.DeliveryKinds()), "description": "What you delivered: where the work landed."},
			"ref":  Str("What names it: the commit (pushed), the Run card's id (ran), the file's path (wrote), the thread id or person (handoff), where it went (sent), the change (merged, optional)."),
		}, "why", "kind"),
		Call: func(ctx context.Context, th string, a map[string]any) (string, error) {
			kind, ref := core.DeliveryKind(SArg(a, "kind")), SArg(a, "ref")
			args := core.Args{"why": SArg(a, "why"), "auto": h.SettlesOnRequest(th)}
			if kind != "" && kind.Valid() {
				r, proof, err := h.CheckDelivery(ctx, th, kind, ref)
				if err != nil {
					return "", err
				}
				args["kind"], args["ref"], args["proof"] = string(kind), r, proof
			} else if kind != "" {
				args["kind"] = string(kind) // core says which kinds there are
			}
			out, err := h.Apply(core.Input{Source: core.FromAgent, Kind: core.KindSettleRequest, Thread: th, Args: args})
			if err != nil {
				return "", err
			}
			if out == core.SettleAskAuto {
				when := "once this run ends and nothing waits for the owner"
				if kind.ReadFirst() {
					when += ", after the owner has read your reply"
				}
				return "The thread settles " + when + "." + h.PinNote(th), nil
			}
			return "The owner sees a Settle chip with your why; they settle the thread. Do not call it again in this turn.", nil
		}}
}
