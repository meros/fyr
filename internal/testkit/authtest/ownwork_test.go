package authtest_test

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/testkit/authtest"
	"github.com/meros/fyr/internal/testkit/fakebin"
)

// V0.update-waits-for-work with real processes: the command of a Run card goes
// on while its fyrd ends and another starts on the same data folder, and its
// output and exit code reach the thread.
func TestARunCardsCommandOutlivesItsFyrd(t *testing.T) {
	dir := t.TempDir()
	mcpFile := filepath.Join(dir, "mcp")
	// An agent that only waits; it leaves how to reach Fyr's tools.
	fakebin.Write(t, filepath.Join(dir, "claude"), `#!/bin/sh
while [ $# -gt 0 ]; do
  if [ "$1" = --mcp-config ]; then
    if [ -f "$2" ]; then cat "$2"; else printf %s "$2"; fi >"`+mcpFile+`.new" && mv "`+mcpFile+`.new" "`+mcpFile+`"
  fi
  shift
done
cat >/dev/null
`)
	l, err := authtest.NewLiveWith(map[string]any{"agentPath": []string{dir}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.Close)
	command := func(body map[string]any) []byte {
		t.Helper()
		b, _ := json.Marshal(body)
		r, err := authtest.Do(l.Laptop.URL(), authtest.Request{Method: "POST", Path: "/api/h/" + l.ID + "/command", Cookie: l.Local,
			Header: map[string]string{"Content-Type": "application/json", "Origin": l.Laptop.URL()}, Body: strings.NewReader(string(b))})
		if err != nil || r.Status != 200 {
			t.Fatalf("%v: %v %d %s", body["action"], err, r.Status, r.Body)
		}
		return r.Body
	}
	var made struct {
		ThreadID string `json:"threadId"`
	}
	json.Unmarshal(command(map[string]any{"commandId": "c1", "action": "thread.create", "args": map[string]any{"cwd": t.TempDir(), "text": "hello"}}), &made)

	var mcp struct {
		Servers map[string]struct {
			URL     string            `json:"url"`
			Headers map[string]string `json:"headers"`
		} `json:"mcpServers"`
	}
	until(t, "the agent to start", func() bool {
		b, err := os.ReadFile(mcpFile)
		return err == nil && json.Unmarshal(b, &mcp) == nil
	})
	gate := filepath.Join(dir, "gate")
	ask, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "run_request",
		"arguments": map[string]any{"command": "echo started; until [ -e " + gate + " ]; do sleep 0.05; done; echo the end; exit 3", "why": "Update the system"}}})
	req, _ := http.NewRequest("POST", mcp.Servers["fyr"].URL, strings.NewReader(string(ask)))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range mcp.Servers["fyr"].Headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()

	actions := func() core.Actions {
		var st struct {
			Threads []struct {
				ID string `json:"id"`
				core.Actions
			} `json:"threads"`
		}
		if r, err := l.Laptop.Get("/api/h/"+l.ID+"/state", l.Local); err == nil {
			json.Unmarshal(r.Body, &st)
		}
		for _, th := range st.Threads {
			if th.ID == made.ThreadID {
				return th.Actions
			}
		}
		return core.Actions{}
	}
	runs := func(what string, ok func(core.ActionRun) bool) {
		t.Helper()
		until(t, what, func() bool { a := actions(); return len(a.Runs) == 1 && ok(a.Runs[0]) })
	}
	offers := actions().Offers
	if len(offers) != 1 {
		t.Fatalf("Run cards: %+v", offers)
	}
	command(map[string]any{"commandId": "c2", "action": "action.run", "threadId": made.ThreadID, "args": map[string]any{"on": "thread", "action": offers[0].ID, "digest": offers[0].Digest}})
	runs("the command to run", func(r core.ActionRun) bool { return r.Running && strings.Contains(r.Output, "started") })

	from := time.Now()
	if err := l.Laptop.Restart(); err != nil {
		t.Fatal(err)
	}
	t.Logf("away for %v", time.Since(from))
	runs("the next fyrd to follow it", func(r core.ActionRun) bool { return r.Running })
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	runs("its result", func(r core.ActionRun) bool {
		return !r.Running && r.Exit == 3 && strings.Contains(r.Output, "started\nthe end")
	})
}
