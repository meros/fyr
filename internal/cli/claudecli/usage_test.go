package claudecli

import (
	"context"
	"encoding/json"
	"github.com/meros/fyr/internal/tokens"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/meros/fyr/internal/cli"
)

// V0.usage-ledger: a result in the shape claude 2.1.3xx writes (the numbers
// are made up).
const resultFixture = `{"type":"result","subtype":"success","uuid":"u-1","session_id":"s-1","num_turns":2,
 "usage":{"input_tokens":6,"cache_creation_input_tokens":1659,"cache_read_input_tokens":157490,"output_tokens":220,
  "output_tokens_details":{"thinking_tokens":12},"server_tool_use":{"web_search_requests":1,"web_fetch_requests":2},
  "cache_creation":{"ephemeral_1h_input_tokens":1659,"ephemeral_5m_input_tokens":0}},
 "modelUsage":{
  "claude-small":{"inputTokens":2851,"outputTokens":25,"cacheReadInputTokens":0,"cacheCreationInputTokens":0,"webSearchRequests":0,"thinkingTokens":0},
  "claude-big":{"inputTokens":50,"outputTokens":7954,"cacheReadInputTokens":1615374,"cacheCreationInputTokens":50995,"webSearchRequests":1,
   "thinkingTokens":1601,"cacheCreationEphemeral5mInputTokens":0,"cacheCreationEphemeral1hInputTokens":50995}}}`

func TestUsageReadsResult(t *testing.T) {
	var m cli.Msg
	if err := json.Unmarshal([]byte(resultFixture), &m); err != nil {
		t.Fatal(err)
	}
	r, ok := usage(m)
	if !ok {
		t.Fatal("no report")
	}
	if r.ID != "u-1" || r.Session != "s-1" || r.Scope != tokens.Cumulative {
		t.Errorf("report %+v", r)
	}
	big := tokens.Count{Input: 50, Output: 7954, CacheRead: 1615374, CacheWrite1h: 50995, Thinking: 1601, WebSearch: 1}
	if r.Models["claude-big"] != big {
		t.Errorf("big %+v", r.Models["claude-big"])
	}
	if r.Models["claude-small"] != (tokens.Count{Input: 2851, Output: 25}) {
		t.Errorf("small %+v", r.Models["claude-small"])
	}
	main := tokens.Count{Input: 6, Output: 220, CacheRead: 157490, CacheWrite1h: 1659, Thinking: 12, WebSearch: 1, WebFetch: 2}
	if r.Main == nil || *r.Main != main {
		t.Errorf("main %+v", r.Main)
	}
}

// An older CLI writes cacheCreationInputTokens with no split: it counts as
// the 5-minute kind, the API's default.
func TestUsageWithoutSplit(t *testing.T) {
	m := cli.Msg{"modelUsage": map[string]any{"x": map[string]any{"cacheCreationInputTokens": float64(70)}}}
	r, ok := usage(m)
	if !ok || r.Models["x"].CacheWrite5m != 70 || r.Main != nil {
		t.Fatalf("%v %+v", ok, r)
	}
	if _, ok := usage(cli.Msg{"type": "result"}); ok {
		t.Fatal("a result without modelUsage gave a report")
	}
}

// V0.usage-jobs: Print reads `claude -p --output-format json`, gives the
// result to Launch.Result and returns its text; an errored result is an
// error; output that is not a result is the answer as it is.
func TestPrintReadsTheJSONResult(t *testing.T) {
	run := func(out string) (string, *cli.TurnEnded, error) {
		p := filepath.Join(t.TempDir(), "claude")
		if err := os.WriteFile(p, []byte("#!/bin/sh\ncat >/dev/null\ncat <<'EOF'\n"+out+"\nEOF\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		var got *cli.TurnEnded
		text, err := Adapter{}.Print(context.Background(), cli.Launch{Binary: p, Dir: t.TempDir(), Auth: cli.Auth{Kind: cli.CLILogin},
			Result: func(e cli.TurnEnded) { got = &e }}, "SYS", "hi")
		return text, got, err
	}
	text, res, err := run(`{"type":"result","is_error":false,"result":" ok \n","uuid":"u","modelUsage":{"m":{"inputTokens":1}}}`)
	if err != nil || text != "ok" || res == nil || res.Usage == nil || res.Usage.ID != "u" {
		t.Fatalf("%q %v %v", text, res, err)
	}
	if _, res, err := run(`{"type":"result","is_error":true,"result":"overloaded","uuid":"u"}`); err == nil || res == nil || !res.IsError {
		t.Fatalf("an errored result: %v %v", res, err)
	}
	if text, res, err := run("plain words"); err != nil || text != "plain words" || res != nil {
		t.Fatalf("plain: %q %v %v", text, res, err)
	}
}

// V0.usage-overhead: a calibration run adds only what Fyr adds to a thread.
func TestProbeArgs(t *testing.T) {
	got := strings.Join(ProbeArgs(cli.Launch{Model: "m", MCPConfigFile: "/f", AllowedTools: []string{"mcp__fyr"}, DisallowedTools: []string{"CronCreate"}, SystemPrompt: "P"}), "|")
	want := "-p|--output-format|json|--no-session-persistence|--setting-sources||--strict-mcp-config|--model|m|--mcp-config|/f|--allowedTools|mcp__fyr|--disallowedTools|CronCreate|--append-system-prompt|P"
	if got != want {
		t.Fatalf("%s", got)
	}
	if got := strings.Join(ProbeArgs(cli.Launch{}), "|"); got != "-p|--output-format|json|--no-session-persistence|--setting-sources||--strict-mcp-config" {
		t.Fatalf("bare %s", got)
	}
}
