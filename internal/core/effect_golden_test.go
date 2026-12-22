package core

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// Every reduce core's tests run holds its effects to EffectPayloads.
func init() { checkEffectPayloads = true }

var updateEffects = flag.Bool("update-effects", false, "rewrite testdata/effects.golden from the effects built here")

// goldenEffects builds one effect of every kind, with every field the
// reduces that return that kind set, as Fyr stores them (store.OpenEffects)
// and as an effect.result Input carries them.
func goldenEffects() []struct {
	name string
	v    any
} {
	until := time.Date(2026, 12, 22, 10, 30, 0, 0, time.UTC)
	effort := "high"
	merge := &EffectReq{ID: "fx-1", Action: FyrMerge, Args: map[string]any{"pr": "https://github.com/acme/app/pull/7", "method": "squash", "head": "abc123"},
		Reason: "ready", Ask: "d-1", Brief: &MergeBrief{What: "a fix", Risk: "low", RiskWhy: "small"}, Facts: &MergeFacts{Head: "abc123", Files: 2, Additions: 10, Deletions: 3}}
	press := &Press{On: "c_1", Title: "Merge", Action: ActionSpec{ID: "merge", Label: "Merge", Run: RunFyr, Effect: FyrMerge}}
	scriptPress := &Press{On: "t_1", Title: "Run tests", Action: ActionSpec{ID: "run-1", Label: "Run", Run: RunScript, Argv: []string{"make", "test"}, Request: true}}
	return []struct {
		name string
		v    any
	}{
		{"send", Effect{ID: "e1", Kind: EffectSend, SendFx: &SendFx{MessageID: "m1", Text: "hello", Images: []Image{{MediaType: "image/png", Data: "AAAA"}}, Attachments: []string{"att-1"}, From: "t_2"}}},
		{"send-resend", Effect{ID: "e2", Kind: EffectSend, SendFx: &SendFx{MessageID: "m2", Text: "again", Resend: true}}},
		{"send-press", Effect{ID: "e3", Kind: EffectSend, Press: &Press{On: "t_1", Title: "Next", Action: ActionSpec{ID: "next", Label: "Next", Run: RunAgent, Prompt: "go on"}}, SendFx: &SendFx{Text: "go on"}}},
		{"thread", Effect{ID: "e4", Kind: EffectThread, Press: &Press{On: "t_1", Title: "Fork", Action: ActionSpec{ID: "fork", Label: "Fork", Run: RunAgent, In: "new", Settle: true}}, SendFx: &SendFx{Text: "start"}, ThreadFx: &ThreadFx{Cwd: "/src/app", Project: "p_1"}}},
		{"answer", Effect{ID: "e5", Kind: EffectAnswer, AnswerFx: &AnswerFx{DecisionID: "d-1", Answers: map[string]string{"Which?": "A"}, Skipped: []string{"Why?"}}}},
		{"answer-allow", Effect{ID: "e6", Kind: EffectAnswer, Allow: true, AnswerFx: &AnswerFx{DecisionID: "d-2"}}},
		{"cancel", Effect{ID: "e7", Kind: EffectCancel, AnswerFx: &AnswerFx{DecisionID: "d-3"}}},
		{"cancelMessage", Effect{ID: "e8", Kind: EffectCancelMessage, SendFx: &SendFx{MessageID: "m3"}}},
		{"setModel", Effect{ID: "e9", Kind: EffectSetModel, ModelFx: &ModelFx{Model: "opus", Effort: &effort}}},
		{"handover", Effect{ID: "e10", Kind: EffectHandover, ModelFx: &ModelFx{Model: "gpt", Effort: &effort}, HandoverFx: &HandoverFx{Profile: "codex"}}},
		{"handover-auto", Effect{ID: "e11", Kind: EffectHandover, ModelFx: &ModelFx{Model: "gpt", Effort: &effort}, HandoverFx: &HandoverFx{Profile: "codex", AutoFallback: true, NoBrief: true, FallbackReason: "quota", FallbackUntil: &until}}},
		{"run", Effect{ID: "e12", Kind: EffectRun, Allow: true, RunFx: &RunFx{Request: merge}, MergeFx: &MergeFx{Settle: true, Then: "dev"}}},
		{"run-press", Effect{ID: "e13", Kind: EffectRun, Allow: true, Press: press, RunFx: &RunFx{Request: &EffectReq{Action: FyrMerge, Args: map[string]any{"pr": "https://github.com/acme/app/pull/7"}}}, MergeFx: &MergeFx{Settle: true, Then: "prod"}}},
		{"run-owner", Effect{ID: "e14", Kind: EffectRun, Allow: true, ByOwner: true, RunFx: &RunFx{Request: &EffectReq{Action: FyrMerge, Args: map[string]any{"pr": "https://github.com/acme/app/pull/7"}}}, MergeFx: &MergeFx{Settle: true, Then: "dev"}}},
		{"run-declined", Effect{ID: "e15", Kind: EffectRun, RunFx: &RunFx{Request: &EffectReq{Action: FyrDeploy, Args: map[string]any{}}}}},
		{"autoMerge.set", Effect{ID: "e16", Kind: EffectAutoMergeSet, RunFx: &RunFx{Request: &EffectReq{Action: KindAutoMergeSet, Args: map[string]any{"repo": "acme/app", "on": true}}}}},
		{"script.run", Effect{ID: "e17", Kind: EffectScript, Press: scriptPress, ScriptFx: &ScriptFx{Script: &Script{Argv: []string{"make", "test"}, Dir: "/src/app", TimeoutSec: 60, Root: true,
			Approval: &RootApproval{Token: "tok", Assertion: RootAssertion{ID: "id", ClientDataJSON: "cd", AuthenticatorData: "ad", Signature: "sig"}}}}}},
		{"script.stop", Effect{ID: "e18", Kind: EffectScriptStop, Press: &Press{On: "t_1", Action: ActionSpec{ID: "run-1", Label: "Run", Run: RunScript}}}},
		{"git.observe", Effect{ID: "e19", Kind: EffectGit, GitFx: &GitFx{Git: &GitFacts{Repo: "github.com/acme/app", Path: "/src/app", Branch: "fix", Base: "main", BaseHead: "b1", Ahead: 2, Unpushed: 1, Dirty: 3, Head: "h1", Default: "main"}}}},
		{"mergeText", Effect{ID: "e20", Kind: EffectMergeText, MergeTextFx: &MergeTextFx{Run: 4}}},
		{"title-owner", Effect{ID: "e21", Kind: EffectTitle, ByOwner: true}},
		{"title-auto", Effect{ID: "e22", Kind: EffectTitle, TitleFx: &TitleFx{TitleAuto: TitleAutoGoal}}},
		{"interrupt", Effect{ID: "e23", Kind: EffectInterrupt}},
		{"stop", Effect{ID: "e24", Kind: EffectStop}},
		{"refresh", Effect{ID: "e25", Kind: EffectRefresh}},
		{"restart", Effect{ID: "e26", Kind: EffectRestart}},
		{"agent.feed", Effect{ID: "e27", Kind: EffectFeed}},
		{"change.refresh", Effect{ID: "e28", Kind: EffectChangeRefresh}},
		{"result-run", EffectResult{Effect: Effect{ID: "e12", Kind: EffectRun, Allow: true, RunFx: &RunFx{Request: merge}, MergeFx: &MergeFx{Settle: true, Then: "dev"}}, OK: true, Text: "merged"}},
		{"result-press", EffectResult{Effect: Effect{ID: "e17", Kind: EffectScript, Press: scriptPress, ScriptFx: &ScriptFx{Script: &Script{Argv: []string{"make", "test"}}}}, Exit: 2, Text: "fail"}},
		{"result-lost", EffectResult{Effect: Effect{ID: "e4", Kind: EffectThread, SendFx: &SendFx{Text: "start"}, ThreadFx: &ThreadFx{Cwd: "/src/app"}}, Exit: -1, Text: LostText}},
	}
}

func readGoldenEffects(t *testing.T) map[string][]byte {
	t.Helper()
	b, err := os.ReadFile("testdata/effects.golden")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	sc := bufio.NewScanner(bytes.NewReader(b))
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		name, js, ok := strings.Cut(sc.Text(), " ")
		if !ok {
			t.Fatalf("bad golden line %q", sc.Text())
		}
		out[name] = []byte(js)
	}
	return out
}

// TestEffectJSONGolden: every effect kind encodes to the bytes in
// testdata/effects.golden, which the code before the per-kind payloads
// wrote; that is the JSON the store and the effect.result Inputs hold.
func TestEffectJSONGolden(t *testing.T) {
	fx := goldenEffects()
	if *updateEffects {
		var buf bytes.Buffer
		for _, f := range fx {
			js, err := json.Marshal(f.v)
			if err != nil {
				t.Fatal(err)
			}
			buf.WriteString(f.name + " " + string(js) + "\n")
		}
		if err := os.WriteFile("testdata/effects.golden", buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	golden := readGoldenEffects(t)
	if len(golden) != len(fx) {
		t.Fatalf("golden has %d effects, the test builds %d", len(golden), len(fx))
	}
	for _, f := range fx {
		js, err := json.Marshal(f.v)
		if err != nil {
			t.Fatal(err)
		}
		if want := golden[f.name]; !bytes.Equal(js, want) {
			t.Errorf("%s:\n got %s\nwant %s", f.name, js, want)
		}
	}
}

// TestEffectJSONRoundTrip: an effect stored by an earlier Fyr decodes and
// encodes again to the same bytes.
func TestEffectJSONRoundTrip(t *testing.T) {
	built := map[string]Effect{}
	for _, f := range goldenEffects() {
		if e, ok := f.v.(Effect); ok {
			built[f.name] = e
		}
	}
	for name, js := range readGoldenEffects(t) {
		var again []byte
		var err error
		if strings.HasPrefix(name, "result-") {
			var r EffectResult
			if err := json.Unmarshal(js, &r); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			again, err = json.Marshal(r)
		} else {
			var e Effect
			if err := json.Unmarshal(js, &e); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			again, err = json.Marshal(e)
		}
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(again, js) {
			t.Errorf("%s round trip:\n got %s\nwant %s", name, again, js)
		}
		if !strings.HasPrefix(name, "result-") {
			var e Effect
			_ = json.Unmarshal(js, &e)
			if err := e.CheckPayloads(); err != nil {
				t.Errorf("%s: %v", name, err)
			}
			if got, want := e.payloads(), built[name].payloads(); !slices.Equal(got, want) {
				t.Errorf("%s decodes with payloads %v, built with %v", name, got, want)
			}
		}
	}
}
