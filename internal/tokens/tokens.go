// Package tokens is what a turn used, in Fyr's own shape (decision 0041), in
// a leaf package so the store and the meter need not import the CLI seam
// (decision 0045, V0.typed-events-tokens).
package tokens

// V0.usage-ledger (decision 0041): what a CLI says a turn used, in one
// shape, so the meter never reads a CLI's own JSON.

// Count is the tokens of one model, by kind.
type Count struct {
	Input        int64 `json:"input"`
	Output       int64 `json:"output"`
	CacheRead    int64 `json:"cacheRead"`
	CacheWrite5m int64 `json:"cacheWrite5m"`
	CacheWrite1h int64 `json:"cacheWrite1h"`
	Thinking     int64 `json:"thinking"`
	WebSearch    int64 `json:"webSearch"`
	WebFetch     int64 `json:"webFetch"`
}

// Add returns c + o.
func (c Count) Add(o Count) Count {
	return Count{c.Input + o.Input, c.Output + o.Output, c.CacheRead + o.CacheRead, c.CacheWrite5m + o.CacheWrite5m,
		c.CacheWrite1h + o.CacheWrite1h, c.Thinking + o.Thinking, c.WebSearch + o.WebSearch, c.WebFetch + o.WebFetch}
}

// Sub returns c − o.
func (c Count) Sub(o Count) Count {
	return Count{c.Input - o.Input, c.Output - o.Output, c.CacheRead - o.CacheRead, c.CacheWrite5m - o.CacheWrite5m,
		c.CacheWrite1h - o.CacheWrite1h, c.Thinking - o.Thinking, c.WebSearch - o.WebSearch, c.WebFetch - o.WebFetch}
}

// Min returns the smaller of c and o in each kind.
func (c Count) Min(o Count) Count {
	m := func(a, b int64) int64 {
		if a < b {
			return a
		}
		return b
	}
	return Count{m(c.Input, o.Input), m(c.Output, o.Output), m(c.CacheRead, o.CacheRead), m(c.CacheWrite5m, o.CacheWrite5m),
		m(c.CacheWrite1h, o.CacheWrite1h), m(c.Thinking, o.Thinking), m(c.WebSearch, o.WebSearch), m(c.WebFetch, o.WebFetch)}
}

// Less: some kind of c is below o's (a counter went down).
func (c Count) Less(o Count) bool {
	return c.Input < o.Input || c.Output < o.Output || c.CacheRead < o.CacheRead || c.CacheWrite5m < o.CacheWrite5m ||
		c.CacheWrite1h < o.CacheWrite1h || c.Thinking < o.Thinking || c.WebSearch < o.WebSearch || c.WebFetch < o.WebFetch
}

// Zero: no tokens and no requests.
func (c Count) Zero() bool { return c == Count{} }

// Scope says what a report's Models count.
type Scope string

const (
	// Cumulative: everything the session used so far, across processes
	// that resumed it (claude's result.modelUsage).
	Cumulative Scope = "cumulative"
	// PerTurn: what this turn used.
	PerTurn Scope = "turn"
)

// Report is one result's usage.
type Report struct {
	ID      string // the result's own id (claude: uuid), "" when it has none
	Session string
	Scope   Scope
	Models  map[string]Count // model id → counts
	// Main: the main agent's share of this turn, when the CLI says it
	// (claude: result.usage); nil when it does not.
	Main *Count
}

// Num reads a JSON number of a map as int64; 0 when absent.
func Num(m map[string]any, k string) int64 {
	switch v := m[k].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	}
	return 0
}
