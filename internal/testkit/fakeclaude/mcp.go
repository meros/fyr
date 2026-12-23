package fakeclaude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/meros/fyr/internal/toolname"
)

// The fake's MCP client: the fyr server from --mcp-config, over HTTP.

// publishView calls view_publish as a tool use and returns the tool's text.
func (f *fake) publishView(headline, id string) string {
	args := msg{"html": "<h1 data-text=\"headline\"></h1>", "state": msg{"headline": headline}}
	f.assistant(msg{"type": "tool_use", "id": id, "name": toolname.Prefix + toolname.ViewPublish, "input": args})
	out := f.callMCP(toolname.ViewPublish, args)
	f.toolResult(id, out)
	return out
}

func (f *fake) callMCP(tool string, args msg) string {
	if f.mcpURL == "" {
		return "no mcp server"
	}
	b, _ := json.Marshal(msg{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": msg{"name": tool, "arguments": args}})
	req, _ := http.NewRequest("POST", f.mcpURL, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", f.mcpAuth)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "mcp error: " + err.Error()
	}
	defer resp.Body.Close()
	var out struct {
		Result struct {
			Content []struct{ Text string } `json:"content"`
		} `json:"result"`
	}
	json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != 200 || len(out.Result.Content) == 0 {
		return fmt.Sprintf("mcp status %d", resp.StatusCode)
	}
	return out.Result.Content[0].Text
}

// callMCPList returns "" when tools/list succeeds, else a reason.
func (f *fake) callMCPList() string {
	b, _ := json.Marshal(msg{"jsonrpc": "2.0", "id": 1, "method": "tools/list"})
	req, _ := http.NewRequest("POST", f.mcpURL, bytes.NewReader(b))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", f.mcpAuth)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return "error " + err.Error()
	}
	resp.Body.Close()
	if resp.StatusCode != 200 {
		return fmt.Sprintf("status %d", resp.StatusCode)
	}
	return ""
}
