package core

import (
	"strings"
	"testing"
)

// SPEC 0.5 V0.approval-rule-suggest (1): a shape is the program and its plain
// subcommand words of one simple command, never wider than what was allowed.
func TestApprovalShape(t *testing.T) {
	for _, c := range []struct {
		in   map[string]any
		want string // "" is no shape
	}{
		{map[string]any{"command": "gh-local-mark review --pr 12 --result pass"}, "gh-local-mark review"},
		{map[string]any{"command": "gh pr comment 12 --body-file /tmp/x.md"}, "gh pr comment"},
		{map[string]any{"command": "make test"}, "make test"},
		{map[string]any{"command": "scripts/review-status.sh mark 4"}, "scripts/review-status.sh mark"},
		{map[string]any{"CommandLine": "gh-local-mark review"}, "gh-local-mark review"},
		{map[string]any{"command": "gh-local-mark review --pr 12", "BypassSandbox": true}, "gh-local-mark review +outside"},
		{map[string]any{"command": "gh-local-mark review --pr 12", "dangerouslyDisableSandbox": true}, "gh-local-mark review +outside"},
		{map[string]any{"command": "a b c d e"}, "a b c d"},
		// Not one simple command.
		{map[string]any{"command": "gh-local-mark review && git push"}, ""},
		{map[string]any{"command": "gh-local-mark review; rm -rf x"}, ""},
		{map[string]any{"command": "gh-local-mark review | tee x"}, ""},
		{map[string]any{"command": "gh-local-mark review > out"}, ""},
		{map[string]any{"command": "gh-local-mark review $(cat x)"}, ""},
		{map[string]any{"command": "gh-local-mark review\nrm x"}, ""},
		{map[string]any{"command": "FOO=1 gh-local-mark review"}, ""},
		// Another host or a secret.
		{map[string]any{"command": "git clone https://example.com/x"}, ""},
		{map[string]any{"command": "git remote add origin git@example.com:x"}, ""},
		{map[string]any{"command": "gh-local-mark review --token abc"}, ""},
		{map[string]any{"command": "cat .env"}, ""},
		// Wrappers, interpreters, network tools and wide subcommands.
		{map[string]any{"command": "bash run tests"}, ""},
		{map[string]any{"command": "sudo systemctl restart x"}, ""},
		{map[string]any{"command": "ssh host-a uptime"}, ""},
		{map[string]any{"command": "/usr/bin/curl get"}, ""},
		{map[string]any{"command": "git push origin feature"}, ""},
		{map[string]any{"command": "gh api repos/acme/x"}, ""},
		{map[string]any{"command": "gh pr merge 4"}, ""},
		// No subcommand.
		{map[string]any{"command": "ls -la"}, ""},
		{map[string]any{"command": "make"}, ""},
		{map[string]any{"file_path": "/x"}, ""},
	} {
		got := ApprovalShape(c.in)
		key := ""
		if got != nil {
			key = got.Key
			if rule, ok := ShapeRule(key); !ok || rule != got.Rule {
				t.Errorf("%v: ShapeRule(%q) = %q, %v; the shape has %q", c.in, key, rule, ok, got.Rule)
			}
		}
		if key != c.want {
			t.Errorf("%v: shape %q, want %q", c.in, key, c.want)
		}
	}
	in, _ := ShapeRule("gh-local-mark review")
	out, _ := ShapeRule("gh-local-mark review +outside")
	if !strings.Contains(in, "`gh-local-mark review`") || !strings.Contains(in, "only inside the sandbox") || !strings.Contains(out, "outside the sandbox") || strings.Contains(out, "only inside") {
		t.Fatalf("rule lines: %q / %q", in, out)
	}
	if _, ok := ShapeRule("bash run"); ok {
		t.Fatal("a key no command has must not make a rule")
	}
}

// SPEC 0.5 V0.approval-rule-suggest (1): one leading cd into the thread's
// folder or its worktrees is taken off before shaping; any other cd is not.
func TestApprovalShapeCd(t *testing.T) {
	const root, wt = "/src/acme", "/src/acme/.claude/worktrees/feat-x"
	roots := []string{root, wt}
	cmd := `cd /src/acme/.claude/worktrees/feat-x && gh-local-mark review '{"pr":12,"result":"pass","notes":"ran the suite"}'`
	for _, c := range []struct {
		in   map[string]any
		want string
	}{
		{map[string]any{"command": cmd}, "gh-local-mark review"},
		{map[string]any{"command": cmd, "BypassSandbox": true}, "gh-local-mark review +outside"},
		{map[string]any{"command": "cd /src/acme; make test"}, "make test"},
		{map[string]any{"command": "cd .claude/worktrees/feat-x && make test"}, "make test"},
		{map[string]any{"command": "cd /src/acme/sub/ && make test"}, "make test"},
		// Out of the folders, not plain, or more than one command after it.
		{map[string]any{"command": "cd /etc && make test"}, ""},
		{map[string]any{"command": "cd /src/acme-other && make test"}, ""},
		{map[string]any{"command": "cd /src/acme/../other && make test"}, ""},
		{map[string]any{"command": "cd $HOME && make test"}, ""},
		{map[string]any{"command": "cd ~/x && make test"}, ""},
		{map[string]any{"command": "cd /src/acme/* && make test"}, ""},
		{map[string]any{"command": `cd "/src/acme" && make test`}, ""},
		{map[string]any{"command": "cd /src/acme && make test && git push"}, ""},
		{map[string]any{"command": "cd /src/acme && cd /src/acme && make test"}, ""},
		{map[string]any{"command": "cd /src/acme || make test"}, ""},
		{map[string]any{"command": "cd /src/acme"}, ""},
	} {
		key := ""
		if s := ApprovalShape(c.in, roots...); s != nil {
			key = s.Key
		}
		if key != c.want {
			t.Errorf("%v: shape %q, want %q", c.in, key, c.want)
		}
	}
	if ApprovalShape(map[string]any{"command": cmd}) != nil {
		t.Fatal("with no folders, a cd has no shape")
	}
	if rule, _ := ShapeRule("gh-local-mark review"); !strings.Contains(rule, "optionally after one `cd` into the thread's folder or one of its worktrees") {
		t.Fatalf("the line must say so: %q", rule)
	}
}

// SPEC 0.5 V0.approval-rule-suggest (2, 3): five owner allows in a row offer
// the line; a deny resets; Not this stops it; Add rule appends the line.
func TestRuleTally(t *testing.T) {
	const key = "gh-local-mark review"
	p := &Project{ID: "p1", Name: "acme", ToolApproval: ToolApprovalAuto}
	answer := func(allow bool) {
		t.Helper()
		var err error
		p, _, err = reduceP(t, p, Observer(ObsHost), KindApprovalAnswered, Args{"shape": key, "allow": allow})
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := reduceP(t, p, FromOwner, KindApprovalAnswered, Args{"shape": key, "allow": true}); err == nil {
		t.Fatal("only Fyr counts answers")
	}
	for range 4 {
		answer(true)
	}
	answer(false)
	if p.RuleTally[key].Allows != 0 {
		t.Fatalf("a deny resets: %+v", p.RuleTally)
	}
	for i := range RuleSuggestAfter {
		if p.SuggestsRule(key) {
			t.Fatalf("offered after %d allows", i)
		}
		answer(true)
	}
	if !p.SuggestsRule(key) {
		t.Fatalf("not offered after %d allows: %+v", RuleSuggestAfter, p.RuleTally)
	}
	if _, _, err := reduceP(t, p, FromAgent, KindRuleSuggest, Args{"shape": key, "accept": true}); err == nil {
		t.Fatal("an agent must not add a rule")
	}
	if _, _, err := reduceP(t, p, FromOwner, KindRuleSuggest, Args{"shape": "other thing", "accept": true}); err == nil {
		t.Fatal("a shape with no offer adds nothing")
	}

	// Not this: the offer stops for that shape, also after more allows.
	q, _, err := reduceP(t, p, FromOwner, KindRuleSuggest, Args{"shape": key, "accept": false})
	if err != nil {
		t.Fatal(err)
	}
	if q.SuggestsRule(key) || q.ApprovalRules != "" {
		t.Fatalf("dismissed: %+v", q)
	}

	// Add rule: the line goes after the owner's rules.
	p.ApprovalRules = "scripts/x.sh is read-only; allow it."
	r, _, err := reduceP(t, p, FromOwner, KindRuleSuggest, Args{"shape": key, "accept": true})
	if err != nil {
		t.Fatal(err)
	}
	line, _ := ShapeRule(key)
	if r.ApprovalRules != "scripts/x.sh is read-only; allow it.\n"+line || r.SuggestsRule(key) {
		t.Fatalf("added: %q", r.ApprovalRules)
	}
	if r.SharedAt.IsZero() {
		t.Fatal("the rules are a shared value: stamp them")
	}
	p.ApprovalRules = strings.Repeat("x", MaxApprovalRules-10)
	if _, _, err := reduceP(t, p, FromOwner, KindRuleSuggest, Args{"shape": key, "accept": true}); err == nil {
		t.Fatal("over the limit must be refused")
	}
	// A line already in the rules is not offered.
	p.ApprovalRules = line
	if p.SuggestsRule(key) {
		t.Fatal("offered a line already there")
	}
}

// SPEC 0.5 V0.approval-rule-suggest (2): the tally is bounded.
func TestRuleTallyBounded(t *testing.T) {
	p := &Project{ID: "p1", Name: "acme"}
	for i := range maxRuleTally + 10 {
		var err error
		p, _, err = reduceP(t, p, Observer(ObsHost), KindApprovalAnswered, Args{"shape": "tool sub" + string(rune('a'+i%26)) + strings.Repeat("x", i/26), "allow": true})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(p.RuleTally) > maxRuleTally {
		t.Fatalf("%d shapes kept", len(p.RuleTally))
	}
}
