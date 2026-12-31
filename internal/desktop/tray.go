package desktop

import (
	"fmt"
	"strconv"
	"strings"
)

// TrayLine is one thing that waits, as a line of the tray's menu.
type TrayLine struct {
	Label string
	Path  string // the page of Fyr a press opens
}

// TrayLines is how many lines of the list the menu has room for.
const TrayLines = 10

// The parts of a line, in runes: a desktop draws a menu as wide as its widest.
const (
	trayTitle   = 40
	traySubject = 29
)

// TrayList is the tray menu's list of what waits: the count, and a line each
// with the inbox's own word for the move first. Both are empty when nothing
// waits.
func TrayList(w Waiting) (head string, lines []TrayLine) {
	if w.Count == 0 {
		return "", nil
	}
	rows := w.Rows
	if w.Count > len(rows) || len(rows) > TrayLines {
		rows = rows[:min(len(rows), TrayLines-1)] // the last line says how many more
	}
	for _, r := range rows {
		label := cut(r.Title, trayTitle)
		if r.Move != "" {
			label = r.Move + ": " + label
		}
		if s := cut(r.Subject, traySubject); s != "" {
			label += " · " + s
		}
		// A menu over D-Bus takes one "_" as the mark of a shortcut letter.
		lines = append(lines, TrayLine{strings.ReplaceAll(label, "_", "__"), r.Path()})
	}
	if more := w.Count - len(rows); more > 0 {
		lines = append(lines, TrayLine{fmt.Sprintf("%d more…", more), OpenPath("")})
	}
	return WaitingWords(w.Count), lines
}

// Badge is the count on the tray's icon: "" for none, and no number wider than
// the icon has room for.
func Badge(n int) string {
	switch {
	case n <= 0:
		return ""
	case n > 9:
		return "9+"
	}
	return strconv.Itoa(n)
}

// cut is s on one line of at most n runes.
func cut(s string, n int) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) <= n {
		return string(r)
	}
	return strings.TrimSpace(string(r[:n-1])) + "…"
}
