package quota

import (
	"regexp"
	"strconv"
	"strings"
)

var winSpanRE = regexp.MustCompile(`(?i)^(\d+(?:\.\d+)?)\s*(h|d|w|mo)(?:\s+(.+))?$`)

// ParseWindow reads a canonical window name ("5 h", "7 d", "7 d Opus",
// "5 h Gemini", "7 d Claude & GPT") as its span in hours and its scope ("" for
// none). A name that is not a window is (0, "").
func ParseWindow(name string) (spanHours float64, scope string) {
	m := winSpanRE.FindStringSubmatch(strings.TrimSpace(name))
	if m == nil {
		return 0, ""
	}
	k, err := strconv.ParseFloat(m[1], 64)
	if err != nil || k <= 0 {
		return 0, ""
	}
	switch strings.ToLower(m[2]) {
	case "h":
		spanHours = k
	case "d":
		spanHours = k * 24
	case "w":
		spanHours = k * 24 * 7
	case "mo":
		spanHours = k * 24 * 30
	}
	return spanHours, strings.TrimSpace(m[3])
}

// Model families a window scope can name.
const (
	famGemini    = "gemini"
	famClaudeGPT = "claude-gpt" // a third-party bucket: Claude and OpenAI models
	famOpus      = "opus"
	famSonnet    = "sonnet"
	famHaiku     = "haiku"
)

var openAIRE = regexp.MustCompile(`(?:^|[-/])o[134](?:$|-)`)

// scopeFamily is the model family a window's scope names, or "" for an
// unscoped window or a scope that names no model family ("apps").
func scopeFamily(scope string) string {
	sc := strings.ToLower(strings.TrimSpace(scope))
	switch {
	case sc == "":
		return ""
	case strings.Contains(sc, "gemini"):
		return famGemini
	case strings.Contains(sc, "claude") || strings.Contains(sc, "gpt") || sc == "3p":
		return famClaudeGPT
	case hasWord(sc, "opus"):
		return famOpus
	case hasWord(sc, "sonnet"):
		return famSonnet
	case hasWord(sc, "haiku"):
		return famHaiku
	}
	return ""
}

// ModelInScope says whether a window with this scope binds a model: the
// one rule for which windows a model's use counts toward (usage) and which
// windows keep a provider from running it (the engine's provider pick).
// An unscoped window, or a scope that names no model family, binds every
// model. A family scope binds the models of that family; a model Fyr cannot
// place (an empty or unknown id) is bound by every window, so a full
// window is never ignored for it.
func ModelInScope(model, scope string) bool {
	fam := scopeFamily(scope)
	if fam == "" {
		return true
	}
	m := strings.ToLower(strings.TrimSpace(model))
	if m == "" {
		return true
	}
	switch fam {
	case famGemini, famClaudeGPT:
		switch {
		case strings.Contains(m, "gemini"):
			return fam == famGemini
		case strings.Contains(m, "claude") || strings.Contains(m, "opus") || strings.Contains(m, "sonnet") ||
			strings.Contains(m, "haiku") || strings.Contains(m, "gpt") || strings.Contains(m, "openai") ||
			openAIRE.MatchString(m):
			return fam == famClaudeGPT
		}
		return true
	default:
		switch {
		case strings.Contains(m, "opus"):
			return fam == famOpus
		case strings.Contains(m, "sonnet"):
			return fam == famSonnet
		case strings.Contains(m, "haiku"):
			return fam == famHaiku
		}
		return true
	}
}

// ScopedToModel says whether a window's scope names a model family (it
// binds only some models).
func ScopedToModel(windowName string) bool {
	_, sc := ParseWindow(windowName)
	return scopeFamily(sc) != ""
}

func hasWord(s, word string) bool {
	for _, f := range strings.FieldsFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9')
	}) {
		if f == word {
			return true
		}
	}
	return false
}
