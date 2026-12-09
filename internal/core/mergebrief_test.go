package core

import (
	"strings"
	"testing"
)

func TestFileKind(t *testing.T) {
	for p, want := range map[string]string{
		"web/src/decision-ui.tsx":         FileUI,
		"web/src/phone.css":               FileUI,
		"web/test/decision.test.ts":       FileTests,
		"internal/core/ask_test.go":       FileTests,
		"docs/changes/merge-brief.md":     FileDocs,
		"README.md":                       FileDocs,
		"db/migrations/0003_add.sql":      FileMigrations,
		".github/workflows/pr.yml":        FileWorkflows,
		"go.mod":                          FileDeps,
		"web/package.json":                FileDeps,
		"internal/engine/change_tools.go": FileCode,
		"web/src/decision.ts":             FileCode,
	} {
		if got := FileKind(p); got != want {
			t.Errorf("FileKind(%q) = %s, want %s", p, got, want)
		}
	}
}

func TestReadFacts(t *testing.T) {
	f := ReadFacts("abc", []DiffFile{{Path: "internal/auth/session.go"}, {Path: "web/src/a.tsx"}, {Path: "docs/x.md"}}, 40, 300, 20)
	if strings.Join(f.Kinds, ",") != "ui,docs,code" || !f.More || f.Files != 40 {
		t.Fatalf("facts: %+v", f)
	}
	if len(f.Sensitive) != 1 || f.Sensitive[0] != "internal/auth/session.go" {
		t.Fatalf("sensitive: %v", f.Sensitive)
	}
	if !f.TouchesUI() {
		t.Fatal("a .tsx is UI")
	}
	var none *MergeFacts
	if none.TouchesUI() {
		t.Fatal("no read touches nothing")
	}
}

func TestBriefCheck(t *testing.T) {
	b := &MergeBrief{What: "  two\nlines ", Risk: "High", LookAt: []LookAt{{File: "a.go", Lines: "4-2"}}}
	if err := b.Check(); err == nil {
		t.Fatal("a backwards range passed")
	}
	b.LookAt[0].Lines = "2-4"
	if err := b.Check(); err != nil || b.What != "two lines" || b.Risk != RiskHigh {
		t.Fatalf("%v %+v", err, b)
	}
	if err := (&MergeBrief{Evidence: []BriefShot{{Label: "before"}}}).Check(); err == nil {
		t.Fatal("a shot without an attachment passed")
	}
	if err := (*MergeBrief)(nil).Check(); err != nil {
		t.Fatal(err)
	}
	if err := (&MergeBrief{LookAt: make([]LookAt, 4)}).Check(); err == nil {
		t.Fatal("four places passed")
	}
}

func TestHunkOf(t *testing.T) {
	diff := `diff --git a/x.go b/x.go
--- a/x.go
+++ b/x.go
@@ -1,2 +1,2 @@
-a
+b
 c
@@ -50,2 +50,3 @@ func f() {
 d
+-- not a header
 e
diff --git a/y.go b/y.go
@@ -1 +1 @@
-y
+z
`
	if h := HunkOf(diff, "x.go", 51, 51); !strings.HasPrefix(h, "@@ -50,2 +50,3") || strings.Contains(h, "+b") || !strings.Contains(h, "+-- not a header") {
		t.Fatalf("range: %q", h)
	}
	if h := HunkOf(diff, "x.go", 0, 0); !strings.Contains(h, "+b") || !strings.Contains(h, " e") || strings.Contains(h, "+z") {
		t.Fatalf("whole file: %q", h)
	}
	if h := HunkOf(diff, "y.go", 1, 1); !strings.Contains(h, "+z") {
		t.Fatalf("single-line hunk: %q", h)
	}
	if h := HunkOf(diff, "x.go", 20, 30); h != "" {
		t.Fatalf("outside every hunk: %q", h)
	}
}
