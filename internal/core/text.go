package core

import (
	"strings"
	"unicode/utf8"
)

// ellipsis marks where TruncHead and TruncTail cut.
const ellipsis = "…"

// TruncHead keeps the start of s in at most limit bytes, the "…" it ends with
// included. It cuts between characters, never inside one.
func TruncHead(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return ClipBytes(s, max(limit-len(ellipsis), 0)) + ellipsis
}

// TruncTail keeps the end of s in at most limit bytes, the "…" it starts with
// included. It cuts between characters, never inside one.
func TruncTail(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	i := len(s) - limit + len(ellipsis)
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return ellipsis + s[min(i, len(s)):]
}

// ClipBytes keeps the start of s in at most limit bytes, with no mark where
// it cuts. It cuts between characters, never inside one.
func ClipBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	n := max(limit, 0)
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// ClipRunes keeps the first n characters (runes) of s, with no mark where it
// cuts: for a line meant for a person, where a byte budget does not matter.
func ClipRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// TruncHeadRunes keeps the first n characters (runes) of s and adds "…"
// after them when it cuts; the "…" is not counted in n.
func TruncHeadRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + ellipsis
}

// TruncTailRunes keeps the last n characters (runes) of s and puts "…"
// before them when it cuts; the "…" is not counted in n.
func TruncTailRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return ellipsis + string(r[len(r)-n:])
}

// keepLast keeps the newest n items of a list that grows at its end.
func keepLast[T any](s []T, n int) []T {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

// str is v when it is a string, else "".
func str(v any) string { s, _ := v.(string); return s }

// cmpOr is a, or b when a is empty.
func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// detail is the first line of an output, short, after a colon.
func detail(out string) string {
	line := strings.TrimSpace(strings.SplitN(strings.TrimSpace(out), "\n", 2)[0])
	if line == "" {
		return ""
	}
	return ": " + strings.TrimSuffix(TruncHead(line, 160), ".")
}

// article is "a test", "an e2e".
func article(kind string) string {
	if kind != "" && strings.ContainsAny(kind[:1], "aeiou") {
		return "an " + kind
	}
	return "a " + kind
}
