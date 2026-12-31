package engine

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
)

// Decision 0046, EnrichQuota stamps opaque Account and active
// OutUntil (> now) onto quota.Status copies without holding e.mu across AccountOf.
func TestEnrichQuotaAccountAndOutUntil(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	h.e.AccountOf = func(profile string) string {
		switch profile {
		case "claude-a", "claude-b":
			return "a_shared111111"
		default:
			return "a_other2222222"
		}
	}
	guardDeps(t, h.e)

	// Start a thread on claude-a and mark its account out until now + 2h.
	r := h.cmd("thread.create", "", core.Args{"profile": "claude-a", "text": "hello"})
	if !r.OK {
		t.Fatalf("create: %+v", r)
	}
	tid := r.ThreadID
	h.wait(tid, "done", state(core.Done))
	now := h.e.Now()
	until := now.Add(2 * time.Hour).UTC()
	if _, err := h.e.Apply(core.Input{
		Source: core.Observer(core.ObsQuota),
		Kind:   core.KindQuotaOut,
		Thread: tid,
		Args:   core.QuotaOutArgs{Out: core.QuotaOut{Account: "a_shared111111", Profile: "claude-a", Until: until, From: tid}},
	}); err != nil {
		t.Fatalf("quota.out: %v", err)
	}

	past := now.Add(-10 * time.Minute).UTC()
	in := []quota.Status{
		{Profile: "claude-a", Kind: quota.KindAnthropic},
		{Profile: "claude-b", Kind: quota.KindAnthropic},
		{Profile: "claude-c", Kind: quota.KindAnthropic, OutUntil: &past},
	}
	got := h.e.EnrichQuota(in)
	if len(got) != 3 {
		t.Fatalf("len = %d, want 3", len(got))
	}
	for i := 0; i < 2; i++ {
		if got[i].Account != "a_shared111111" {
			t.Fatalf("got[%d].Account = %q, want a_shared111111", i, got[i].Account)
		}
		if got[i].OutUntil == nil || !got[i].OutUntil.Equal(until) {
			t.Fatalf("got[%d].OutUntil = %v, want %v", i, got[i].OutUntil, until)
		}
	}
	if got[2].Account != "a_other2222222" || got[2].OutUntil != nil {
		t.Fatalf("expired/other account got %+v, want Account=a_other2222222 OutUntil=nil", got[2])
	}
}

// Decision 0046, agent thread_new (childArgs) runs host
// PickProvider when switching projects, when parent's account is QuotaOut, or
// when the target project uses PickMode == "balance".
func TestThreadNewPickProviderBalancing(t *testing.T) {
	t.Parallel()
	h := newHarness(t, time.Minute)
	balDir := filepath.Join(t.TempDir(), "acme-bal")
	ordDir := filepath.Join(t.TempDir(), "acme-ord")
	otherDir := filepath.Join(t.TempDir(), "acme-other")
	for _, d := range []string{balDir, ordDir, otherDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mkProj := func(name, folder string) string {
		r := h.cmd(core.KindProjectCreate, "", core.Args{"name": name, "folder": folder})
		if !r.OK {
			t.Fatalf("create project %s: %+v", name, r)
		}
		return r.Result.(map[string]any)["id"].(string)
	}
	pBal := mkProj("acme-bal", balDir)
	pOrd := mkProj("acme-ord", ordDir)
	pOther := mkProj("acme-other", otherDir)

	profiles := []provider.Profile{
		{ID: "claude-main", Name: "Claude (main)", Models: []string{"claude-opus-5-5"}, DefaultModel: "claude-opus-5-5", AuthKind: "cli-login"},
		{ID: "claude-alt", Name: "Claude (alt)", Models: []string{"claude-opus-5-5"}, DefaultModel: "claude-opus-5-5", AuthKind: "cli-login"},
		{ID: "agy", Name: "Antigravity", Models: []string{"gemini-4-neon"}, DefaultModel: "gemini-4-neon", AuthKind: "cli-login"},
	}
	now := h.e.Now()
	reset := now.Add(3 * time.Hour).UTC()
	updated := now.Add(-1 * time.Minute).UTC()
	quotas := []quota.Status{
		{
			Profile: "claude-main", Kind: quota.KindAnthropic, Account: "a_main11111111", UpdatedAt: &updated,
			Windows: []quota.Window{{Name: "5 h", UsedPct: 78, ResetsAt: &reset}},
		},
		{
			Profile: "claude-alt", Kind: quota.KindAnthropic, Account: "a_alt222222222", UpdatedAt: &updated,
			Windows: []quota.Window{{Name: "5 h", UsedPct: 18, ResetsAt: &reset}},
		},
		{
			Profile: "agy", Kind: quota.KindAgy, Account: "a_agy333333333", UpdatedAt: &updated,
			Windows: []quota.Window{{Name: "5 h Gemini", UsedPct: 10, ResetsAt: &reset}},
		},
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
	h.e.AccountOf = func(id string) string {
		for _, q := range quotas {
			if q.Profile == id {
				return q.Account
			}
		}
		return id
	}
	h.e.QuotaSnapshot = func() []quota.Status { return quotas }
	guardDeps(t, h.e)

	// pBal uses balance across claude-main and claude-alt.
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{
		"id": pBal,
		"providers": map[string]any{
			"primary":  []map[string]any{{"profile": "claude-main"}, {"profile": "claude-alt"}},
			"pickMode": "balance",
		},
	}); !r.OK {
		t.Fatalf("update pBal: %+v", r)
	}
	// pOrd uses order across claude-main and claude-alt.
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{
		"id": pOrd,
		"providers": map[string]any{
			"primary": []map[string]any{{"profile": "claude-main"}, {"profile": "claude-alt"}},
		},
	}); !r.OK {
		t.Fatalf("update pOrd: %+v", r)
	}
	// pOther prefers agy.
	if r := h.cmd(core.KindProjectUpdate, "", core.Args{
		"id": pOther,
		"providers": map[string]any{
			"primary": []map[string]any{{"profile": "agy", "model": "gemini-4-neon"}},
		},
	}); !r.OK {
		t.Fatalf("update pOther: %+v", r)
	}

	findChild := func(parent, title string) *core.Thread {
		for _, dto := range h.e.Snapshot() {
			if dto.Parent == parent && dto.Title == title {
				th, _ := h.e.Thread(dto.ID)
				return &th
			}
		}
		return nil
	}

	// 1. Same project with PickMode == "balance": parent is on claude-main (78%),
	// thread_new balances the child onto claude-alt (18%).
	r1 := h.cmd("thread.create", "", core.Args{"projectId": pBal, "profile": "claude-main", "text": "parent bal"})
	if !r1.OK {
		t.Fatalf("create parent bal: %+v", r1)
	}
	parentBal := r1.ThreadID
	h.wait(parentBal, "done", state(core.Done))

	text, isErr := callAs(t, h.e, parentBal, "thread_new", map[string]any{
		"cwd":   balDir,
		"text":  "balanced child",
		"title": "Balanced child",
	})
	if isErr {
		t.Fatalf("thread_new in pBal failed: %q", text)
	}
	chBal := findChild(parentBal, "Balanced child")
	if chBal == nil || chBal.Profile != "claude-alt" {
		t.Fatalf("balanced child = %+v, want profile=claude-alt", chBal)
	}

	// The owner's quick entry names no provider: the host picks as the New
	// thread form does, and with nothing free starts on the first entry.
	pick := func(want, model string) {
		t.Helper()
		id := map[string]string{"agy": pOther}[want]
		if id == "" {
			id = pBal
		}
		r := h.cmd("thread.create", "", core.Args{"projectId": id, "pick": true, "text": "quick on " + want})
		th, _ := h.e.Thread(r.ThreadID)
		if !r.OK || th.Profile != want || (model != "" && th.Model != model) {
			t.Fatalf("quick entry: %+v on %q %q, want %q", r, th.Profile, th.Model, want)
		}
	}
	pick("claude-alt", "")
	pick("agy", "gemini-4-neon")
	quotas[0].Windows[0].UsedPct, quotas[1].Windows[0].UsedPct = 100, 100
	pick("claude-main", "")
	quotas[0].Windows[0].UsedPct, quotas[1].Windows[0].UsedPct = 78, 18

	// 2. Different target project: parent in pOrd (claude-main) spawns into otherDir ->
	// resolves pOther via MatchFolder and runs PickProvider for pOther (picks agy).
	r2 := h.cmd("thread.create", "", core.Args{"projectId": pOrd, "profile": "claude-main", "text": "parent ord"})
	if !r2.OK {
		t.Fatalf("create parent ord: %+v", r2)
	}
	parentOrd := r2.ThreadID
	h.wait(parentOrd, "done", state(core.Done))

	text, isErr = callAs(t, h.e, parentOrd, "thread_new", map[string]any{
		"cwd":   otherDir,
		"text":  "other project child",
		"title": "Other project child",
	})
	if isErr {
		t.Fatalf("thread_new into pOther failed: %q", text)
	}
	chOther := findChild(parentOrd, "Other project child")
	if chOther == nil || chOther.Profile != "agy" || chOther.Model != "gemini-4-neon" {
		t.Fatalf("other project child = %+v, want profile=agy model=gemini-4-neon", chOther)
	}

	// 3. Same project with PickMode == "order", parent healthy & allowed -> copies parent.Profile.
	text, isErr = callAs(t, h.e, parentOrd, "thread_new", map[string]any{
		"cwd":   ordDir,
		"text":  "same order child",
		"title": "Same order child",
	})
	if isErr {
		t.Fatalf("thread_new in pOrd failed: %q", text)
	}
	chSame := findChild(parentOrd, "Same order child")
	if chSame == nil || chSame.Profile != "claude-main" {
		t.Fatalf("same order child = %+v, want profile=claude-main", chSame)
	}

	// 4. Parent's account becomes QuotaOut -> even in order mode on the same project,
	// thread_new runs PickProvider and moves child onto claude-alt instead of copying QuotaOut parent.
	outUntil := h.e.Now().Add(2 * time.Hour).UTC()
	if _, err := h.e.Apply(core.Input{
		Source: core.Observer(core.ObsQuota),
		Kind:   core.KindQuotaOut,
		Thread: parentOrd,
		Args:   core.QuotaOutArgs{Out: core.QuotaOut{Account: "a_main11111111", Profile: "claude-main", Until: outUntil, From: parentOrd}},
	}); err != nil {
		t.Fatalf("quota.out: %v", err)
	}
	text, isErr = callAs(t, h.e, parentOrd, "thread_new", map[string]any{
		"cwd":   ordDir,
		"text":  "parent out child",
		"title": "Parent out child",
	})
	if isErr {
		t.Fatalf("thread_new while parent QuotaOut failed: %q", text)
	}
	chOut := findChild(parentOrd, "Parent out child")
	if chOut == nil || chOut.Profile != "claude-alt" {
		t.Fatalf("parent-out child = %+v, want profile=claude-alt", chOut)
	}
}
