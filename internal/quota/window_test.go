package quota

import "testing"

func TestParseWindowAndScope(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		hours float64
		scope string
	}{
		{"5 h", 5, ""},
		{"7 d", 168, ""},
		{"7 d Opus", 168, "Opus"},
		{"5 h Gemini", 5, "Gemini"},
		{"7 d Claude & GPT", 168, "Claude & GPT"},
		{"1 d", 24, ""},
		{"1 mo", 720, ""},
		{"bogus", 0, ""},
	}
	for _, tc := range cases {
		h, sc := ParseWindow(tc.name)
		if h != tc.hours || sc != tc.scope {
			t.Errorf("ParseWindow(%q) = (%v, %q), want (%v, %q)", tc.name, h, sc, tc.hours, tc.scope)
		}
	}
}

// One rule for usage and the provider pick: a family scope binds its
// family; an unscoped or non-model window, and a model Fyr cannot place,
// bind every model.
func TestModelInScope(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		model, scope string
		want         bool
	}{
		{"claude-opus-5-5", "Opus", true},
		{"claude-haiku-5-5", "Opus", false},
		{"gemini-3-pro", "Gemini", true},
		{"claude-sonnet-5-5", "Gemini", false},
		{"claude-sonnet-5-5", "Claude & GPT", true},
		{"gpt-5", "Claude & GPT", true},
		{"gemini-3-flash", "Claude & GPT", false},
		{"openai/o3-mini", "Claude & GPT", true},
		{"o4", "3p", true},
		{"o4", "Gemini", false},
		{"gemini-pro3", "Claude & GPT", false},
		{"deepseek-chat", "Gemini", true},
		{"", "Opus", true},
		{"claude-haiku-5-5", "", true},
		{"claude-haiku-5-5", "apps", true},
	} {
		if got := ModelInScope(c.model, c.scope); got != c.want {
			t.Errorf("ModelInScope(%q, %q) = %v, want %v", c.model, c.scope, got, c.want)
		}
	}
	if !ScopedToModel("7 d Opus") || ScopedToModel("7 d") || ScopedToModel("7 d apps") {
		t.Error("ScopedToModel")
	}
}
