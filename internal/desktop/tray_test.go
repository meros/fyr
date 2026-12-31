package desktop

import (
	"strings"
	"testing"
)

func TestTheTrayListsWhatWaits(t *testing.T) {
	w := Waiting{Count: 5, Rows: []WaitingRow{
		{Ref: "h/t_1", Title: "Fix the_export", Move: "Answer", Subject: "Which colour?"},
		{Ref: "h/t_2", Title: "Speed up\nthe list", Move: "Merge", Subject: "#12"},
		{Ref: "h/w_1", Title: "Release", Move: "Close", URL: "/?ws=h/w_1"},
	}}
	head, lines := TrayList(w)
	if head != "5 wait for you" {
		t.Fatalf("head %q", head)
	}
	want := []TrayLine{
		{"Answer: Fix the__export · Which colour?", "/?thread=h%2Ft_1"},
		{"Merge: Speed up the list · #12", ""},
		{"Close: Release", "/?ws=h/w_1"},
		{"2 more…", ""},
	}
	want[0].Path, want[1].Path, want[3].Path = OpenPath("h/t_1"), OpenPath("h/t_2"), OpenPath("")
	if len(lines) != len(want) {
		t.Fatalf("%+v", lines)
	}
	for i := range want {
		if lines[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, lines[i], want[i])
		}
	}
}

// Nothing waits: the menu says nothing about it.
func TestTheTrayIsQuietWhenNothingWaits(t *testing.T) {
	if head, lines := TrayList(Waiting{Working: 3}); head != "" || len(lines) != 0 {
		t.Fatal(head, lines)
	}
}

func TestTheTrayCutsLongAndMany(t *testing.T) {
	w := Waiting{Count: 14}
	for range 14 {
		w.Rows = append(w.Rows, WaitingRow{Ref: "h/t", Move: "Answer", Title: strings.Repeat("å", 200), Subject: strings.Repeat("ö", 200)})
	}
	_, lines := TrayList(w)
	if len(lines) != TrayLines || lines[TrayLines-1].Label != "5 more…" {
		t.Fatalf("%d lines, last %q", len(lines), lines[len(lines)-1].Label)
	}
	l := []rune(lines[0].Label)
	if len(l) > 80 || l[len(l)-1] != '…' || !strings.Contains(lines[0].Label, "· ö") {
		t.Fatalf("%d runes: %s", len(l), lines[0].Label)
	}
}

func TestTheBadge(t *testing.T) {
	for n, want := range map[int]string{0: "", 1: "1", 9: "9", 10: "9+", 200: "9+"} {
		if got := Badge(n); got != want {
			t.Errorf("%d: %q, want %q", n, got, want)
		}
	}
}
