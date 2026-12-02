package tokens

import (
	"encoding/json"
	"testing"
)

// V0.typed-events-tokens: the counts keep the JSON they had as
// cli.TokenCount, so what the ledger and the API wrote before the move reads
// the same after it, and the other way round.
func TestCountJSONIsUnchanged(t *testing.T) {
	c := Count{Input: 1, Output: 2, CacheRead: 3, CacheWrite5m: 4, CacheWrite1h: 5, Thinking: 6, WebSearch: 7, WebFetch: 8}
	got, _ := json.Marshal(c)
	want := `{"input":1,"output":2,"cacheRead":3,"cacheWrite5m":4,"cacheWrite1h":5,"thinking":6,"webSearch":7,"webFetch":8}`
	if string(got) != want {
		t.Fatalf("got %s", got)
	}
	var back Count
	if err := json.Unmarshal([]byte(want), &back); err != nil || back != c {
		t.Fatalf("read back %+v %v", back, err)
	}
	// A row embeds a Count: its fields stay at the row's top level.
	type row struct {
		ID string `json:"id"`
		Count
	}
	if got, _ := json.Marshal(row{ID: "r", Count: Count{Input: 1}}); string(got) != `{"id":"r","input":1,"output":0,"cacheRead":0,"cacheWrite5m":0,"cacheWrite1h":0,"thinking":0,"webSearch":0,"webFetch":0}` {
		t.Fatalf("embedded %s", got)
	}
}
