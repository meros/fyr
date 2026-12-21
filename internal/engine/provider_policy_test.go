package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
	"github.com/meros/fyr/internal/provider"
)

// Decision 0046, V0.provider-policy: AllowedProvider enforces both provider-side
// Projects limits and policy-side fail-closed Strict isolation.
func TestAllowedProvider(t *testing.T) {
	t.Parallel()
	workProj := &core.Project{ID: "p_work", Name: "acme-work"}
	otherProj := &core.Project{ID: "p_other", Name: "acme-other"}

	unlimited := provider.Profile{ID: "claude"}
	workOnly := provider.Profile{ID: "work-claude", Projects: []string{"p_work"}}

	// Unlimited provider on non-strict project or scratch thread is allowed.
	if !AllowedProvider(unlimited, workProj, core.ProviderPolicy{}) {
		t.Fatal("unlimited provider should be allowed on non-strict project")
	}
	if !AllowedProvider(unlimited, nil, core.ProviderPolicy{}) {
		t.Fatal("unlimited provider should be allowed on scratch thread")
	}

	// Project-restricted provider is allowed only on its projects, never scratch.
	if !AllowedProvider(workOnly, workProj, core.ProviderPolicy{}) {
		t.Fatal("workOnly should be allowed on p_work")
	}
	if AllowedProvider(workOnly, otherProj, core.ProviderPolicy{}) {
		t.Fatal("workOnly must be denied on p_other")
	}
	if AllowedProvider(workOnly, nil, core.ProviderPolicy{}) {
		t.Fatal("workOnly must be denied on scratch thread")
	}

	// Strict policy with empty lists allows ZERO providers (fail-closed).
	strictEmpty := core.ProviderPolicy{Strict: true}
	if AllowedProvider(unlimited, workProj, strictEmpty) {
		t.Fatal("strict empty policy must deny unlimited provider")
	}
	if AllowedProvider(workOnly, workProj, strictEmpty) {
		t.Fatal("strict empty policy must deny even a project-scoped provider not listed")
	}

	// Strict policy allows only profiles in Primary or Fallback (and still respects p.Projects).
	strictListed := core.ProviderPolicy{
		Primary:  []core.ProviderEntry{{Profile: "work-claude"}},
		Fallback: []core.ProviderEntry{{Profile: "claude"}},
		Strict:   true,
	}
	if !AllowedProvider(workOnly, workProj, strictListed) {
		t.Fatal("listed Primary provider should be allowed")
	}
	if !AllowedProvider(unlimited, workProj, strictListed) {
		t.Fatal("listed Fallback provider should be allowed")
	}
	if AllowedProvider(provider.Profile{ID: "personal"}, workProj, strictListed) {
		t.Fatal("unlisted provider must be denied under strict policy")
	}
	// Provider-side Projects restriction still wins even if listed in another project's policy.
	if AllowedProvider(workOnly, otherProj, strictListed) {
		t.Fatal("provider-side Projects limit must still deny p_other even if listed in policy")
	}
}

// Decision 0046, V0.provider-policy: server-side isolation in submit.go for
// thread.create, thread.handover, threads.handover, and agent thread_new.
func TestProviderIsolationServerSide(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	workDir := filepath.Join(t.TempDir(), "acme-work")
	workSubDir := filepath.Join(workDir, "sub")
	strictEmptyDir := filepath.Join(t.TempDir(), "acme-empty")
	personalDir := filepath.Join(t.TempDir(), "acme-personal")
	fallbackOnlyDir := filepath.Join(t.TempDir(), "acme-fallback")
	allDownDir := filepath.Join(t.TempDir(), "acme-down")
	for _, d := range []string{workDir, workSubDir, strictEmptyDir, personalDir, fallbackOnlyDir, allDownDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}

	// Create projects.
	mkProj := func(name, folder string) string {
		r := h.cmd(core.KindProjectCreate, "", core.Args{"name": name, "folder": folder})
		if !r.OK {
			t.Fatalf("create project %s: %+v", name, r)
		}
		return r.Result.(map[string]any)["id"].(string)
	}
	pWork := mkProj("acme-work", workDir)
	pStrictEmpty := mkProj("acme-empty", strictEmptyDir)
	pPersonal := mkProj("acme-personal", personalDir)
	pFallbackOnly := mkProj("acme-fallback", fallbackOnlyDir)
	pAllDown := mkProj("acme-down", allDownDir)

	// Wire host profiles (called off e.mu, checked by guardDeps).
	profiles := []provider.Profile{
		{ID: "personal", Name: "Personal", AuthKind: "cli-login", Projects: []string{pPersonal}},
		{ID: "work-down", Name: "Work Down", AuthKind: "cli-login", Unavailable: "needs login"},
		{ID: "work-claude", Name: "Work Claude", AuthKind: "cli-login", Projects: []string{pWork}},
		{ID: "work-fallback", Name: "Work Fallback", AuthKind: "api-key"},
		{ID: "claude", Name: "Claude", AuthKind: "cli-login"},
	}
	h.e.ProfileList = func() []provider.Profile { return profiles }
	h.e.ProfileExists = func(id string) bool {
		for _, p := range profiles {
			if p.ID == id {
				return true
			}
		}
		return false
	}
	guardDeps(t, h.e)

	// Configure pWork as Strict with Primary=[work-down, work-claude] and Fallback=[work-fallback].
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{
		"id": pWork,
		"providers": map[string]any{
			"primary": []map[string]any{
				{"profile": "work-down"},
				{"profile": "work-claude", "model": "sonnet", "effort": "low"},
			},
			"fallback": []map[string]any{
				{"profile": "work-fallback", "model": "deepseek-chat"},
			},
			"strict": true,
		},
	}); !r.OK {
		t.Fatalf("update pWork: %+v", r)
	}

	// Configure pStrictEmpty as Strict with empty lists (fail-closed).
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{
		"id":        pStrictEmpty,
		"providers": map[string]any{"strict": true},
	}); !r.OK {
		t.Fatalf("update pStrictEmpty: %+v", r)
	}

	// Configure pFallbackOnly where Primary is unavailable and Fallback is ready.
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{
		"id": pFallbackOnly,
		"providers": map[string]any{
			"primary":  []map[string]any{{"profile": "work-down"}},
			"fallback": []map[string]any{{"profile": "work-fallback", "model": "deepseek-chat"}},
			"strict":   true,
		},
	}); !r.OK {
		t.Fatalf("update pFallbackOnly: %+v", r)
	}

	// Configure pAllDown where every listed provider is unavailable.
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{
		"id": pAllDown,
		"providers": map[string]any{
			"primary": []map[string]any{{"profile": "work-down"}},
			"strict":  true,
		},
	}); !r.OK {
		t.Fatalf("update pAllDown: %+v", r)
	}

	// 1. thread.create on strict-empty project fails closed with the exact message.
	r := h.cmd("thread.create", "", core.Args{"projectId": pStrictEmpty, "profile": "claude", "text": "hi"})
	if r.OK || !strings.Contains(r.Error, "No providers configured for acme-empty on this host") {
		t.Fatalf("strict-empty thread.create: want fail-closed error, got %+v", r)
	}

	// 2. thread.create via cwd (without projectId) still resolves via MatchFolder and fails closed.
	r = h.cmd("thread.create", "", core.Args{"cwd": strictEmptyDir, "profile": "claude", "text": "hi"})
	if r.OK || !strings.Contains(r.Error, "No providers configured for acme-empty on this host") {
		t.Fatalf("strict-empty by cwd: want fail-closed error, got %+v", r)
	}

	// 3. thread.create with unlisted provider on strict project is rejected.
	r = h.cmd("thread.create", "", core.Args{"projectId": pWork, "profile": "claude", "text": "hi"})
	if r.OK {
		t.Fatalf("unlisted provider on strict project should fail, got %+v", r)
	}

	// 4. thread.create with project-restricted provider on scratch thread (no project) is rejected.
	r = h.cmd("thread.create", "", core.Args{"profile": "personal", "text": "hi"})
	if r.OK {
		t.Fatalf("project-restricted provider on scratch should fail, got %+v", r)
	}

	// 5. thread.create with allowed provider on pWork succeeds.
	r = h.cmd("thread.create", "", core.Args{"projectId": pWork, "profile": "work-claude", "text": "hello work"})
	if !r.OK {
		t.Fatalf("allowed provider on pWork failed: %+v", r)
	}
	workThread := r.ThreadID
	h.wait(workThread, "done", state(core.Done))

	// 6. thread.handover to disallowed provider on strict project is rejected.
	r = h.cmd("thread.handover", workThread, core.Args{"profile": "claude"})
	if r.OK {
		t.Fatalf("handover to unlisted provider on strict project should fail, got %+v", r)
	}
	// Handover to personal (project-restricted) on pWork is rejected.
	r = h.cmd("thread.handover", workThread, core.Args{"profile": "personal"})
	if r.OK {
		t.Fatalf("handover to personal on pWork should fail, got %+v", r)
	}

	// 7. Agent thread_new from personal thread into workDir resolves pWork via MatchFolder,
	// sees parent's "personal" profile is disallowed, and falls back to first allowed ready
	// provider ("work-claude", skipping unavailable "work-down") with its model & effort.
	rp := h.cmd("thread.create", "", core.Args{"projectId": pPersonal, "profile": "personal", "model": "personal-model", "text": "start personal"})
	if !rp.OK {
		t.Fatalf("create personal thread: %+v", rp)
	}
	personalThread := rp.ThreadID
	h.wait(personalThread, "done", state(core.Done))

	text, isErr := callAs(t, h.e, personalThread, "thread_new", map[string]any{
		"cwd":   filepath.Join(workDir, "sub"), // subfolder still matches pWork via MatchFolder!
		"text":  "cross-project task",
		"title": "Cross project",
	})
	if isErr {
		t.Fatalf("thread_new into pWork should fall back to work-claude, got error: %q", text)
	}
	// Find the newly started child thread and verify it did NOT leak "personal" or "personal-model".
	var child *core.Thread
	for _, dto := range h.e.Snapshot() {
		if dto.Parent == personalThread && dto.Title == "Cross project" {
			th, _ := h.e.Thread(dto.ID)
			child = &th
			break
		}
	}
	if child == nil {
		t.Fatalf("child thread not found after thread_new: %q", text)
	}
	if child.Profile != "work-claude" {
		t.Fatalf("child leaked or picked wrong profile: got %q, want work-claude", child.Profile)
	}
	if child.Model != "sonnet" || child.Effort != "low" {
		t.Fatalf("child model/effort = (%q, %q), want (sonnet, low)", child.Model, child.Effort)
	}

	// 8. Agent thread_new into strictEmptyDir fails closed with clear error (never leaks parent profile).
	text, isErr = callAs(t, h.e, personalThread, "thread_new", map[string]any{
		"cwd":  strictEmptyDir,
		"text": "should fail closed",
	})
	if !isErr || !strings.Contains(text, "No providers configured for acme-empty on this host") {
		t.Fatalf("thread_new into strict-empty: want fail-closed error, got isErr=%v text=%q", isErr, text)
	}

	// 9. Agent thread_new into pFallbackOnly skips unavailable Primary and falls back to Fallback tier.
	text, isErr = callAs(t, h.e, personalThread, "thread_new", map[string]any{
		"cwd":   fallbackOnlyDir,
		"text":  "fallback tier task",
		"title": "Fallback tier",
	})
	if isErr {
		t.Fatalf("thread_new into pFallbackOnly should pick work-fallback, got error: %q", text)
	}
	var fbChild *core.Thread
	for _, dto := range h.e.Snapshot() {
		if dto.Parent == personalThread && dto.Title == "Fallback tier" {
			th, _ := h.e.Thread(dto.ID)
			fbChild = &th
			break
		}
	}
	if fbChild == nil || fbChild.Profile != "work-fallback" || fbChild.Model != "deepseek-chat" {
		t.Fatalf("fallback child = %+v, want profile=work-fallback model=deepseek-chat", fbChild)
	}

	// 10. Agent thread_new into pAllDown returns a clear error when no listed provider is ready.
	text, isErr = callAs(t, h.e, personalThread, "thread_new", map[string]any{
		"cwd":  allDownDir,
		"text": "all down task",
	})
	if !isErr || !strings.Contains(text, "no allowed ready provider") {
		t.Fatalf("thread_new into pAllDown: want no allowed ready provider error, got isErr=%v text=%q", isErr, text)
	}

	// 11. Bulk threads.handover skips threads whose project disallows the target profile.
	rb := h.cmd(hostkinds.KindThreadsHandover, "", core.Args{
		"profile": "claude",
		"threads": []any{map[string]any{"id": workThread}},
	})
	if !rb.OK {
		t.Fatalf("threads.handover reply: %+v", rb)
	}
	mr, ok := rb.Result.(MoveResult)
	if !ok || len(mr.Moved) != 0 || mr.Skipped[workThread] == "" {
		t.Fatalf("threads.handover should skip disallowed workThread, got %+v", rb.Result)
	}
}
