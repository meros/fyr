package engine

import (
	"bytes"
	"encoding/json"
	"flag"
	"maps"
	"net/http/httptest"
	"os"
	"slices"
	"testing"

	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/toolname"
)

// TestToolNamesNamed: every listed tool has its constant in toolname, and
// every constant names a listed tool.
func TestToolNamesNamed(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	srv := mcp.New(func(string) (string, bool) { return "t", true })
	e.Tools(srv)
	got := slices.Sorted(maps.Keys(srv.Descriptions()))
	if !slices.Equal(got, toolname.All) {
		t.Fatalf("listed tools %v, toolname.All %v", got, toolname.All)
	}
}

var updateToolList = flag.Bool("update-tools", false, "rewrite testdata/tools.golden.json")

// TestToolListGolden pins the tool list an agent reads (tools/list): every
// name, description and input schema, byte for byte. A change to a tool's
// words or schema shows here; regenerate with go test -run TestToolListGolden
// -update-tools ./internal/engine and read the diff. The CLI drops every tool
// of a server when one schema is invalid, so a schema change needs that read.
func TestToolListGolden(t *testing.T) {
	t.Parallel()
	e, _, _ := bare(t)
	srv := mcp.New(func(string) (string, bool) { return "t", true })
	e.Tools(srv)
	req := httptest.NewRequest("POST", "/mcp", bytes.NewReader([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`)))
	req.Header.Set("Authorization", "Bearer x")
	w := httptest.NewRecorder()
	srv.ServeHTTP(w, req)
	var out struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	if err := json.Indent(&got, out.Result, "", "  "); err != nil {
		t.Fatal(err)
	}
	got.WriteByte('\n')
	const path = "testdata/tools.golden.json"
	if *updateToolList {
		if err := os.WriteFile(path, got.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Bytes(), want) {
		os.WriteFile(path+".got", got.Bytes(), 0o644)
		t.Fatalf("the tool list differs from %s; see %s.got (diff them)", path, path)
	}
}
