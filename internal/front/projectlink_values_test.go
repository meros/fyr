package front

import (
	"strings"
	"testing"
	"time"

	"github.com/meros/fyr/internal/core"
)

func TestSharedOfSendsClearedValuesAsNull(t *testing.T) {
	t.Parallel()
	p := map[string]any{"name": "acme", "color": "blue", "id": "p1", "link": "l_1", "folder": "/src/acme"}
	got := sharedOf(p)
	if got["name"] != "acme" || got["color"] != "blue" {
		t.Fatalf("name and color: %v", got)
	}
	if _, ok := got["icon"]; ok {
		t.Fatalf("an icon the record lacks is not sent: %v", got)
	}
	for _, k := range []string{"quiet", "quietNow", "quietLift", "priority", "agentSettle", "toolApproval", "approvalRules"} {
		if v, ok := got[k]; !ok || v != nil {
			t.Fatalf("%s: want a null, got %v (present %v)", k, v, ok)
		}
	}
	for _, k := range []string{"id", "link", "folder"} {
		if _, ok := got[k]; ok {
			t.Fatalf("%s is not a shared value", k)
		}
	}
	for k := range got {
		if !strings.Contains(strings.Join(sharedKeys, " "), k) {
			t.Fatalf("%s is not in sharedKeys", k)
		}
	}
}

func TestStampsOfARecord(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 4, 5, 6, 7, 8, time.UTC)
	p := map[string]any{"sharedAt": at.Format(time.RFC3339Nano), "imageAt": "nonsense"}
	if got := sharedAtOf(p); !got.Equal(at) {
		t.Fatalf("sharedAt: %v", got)
	}
	if got := imageAtOf(p); !got.IsZero() {
		t.Fatalf("a bad imageAt is zero, got %v", got)
	}
	if got := playbookAtOf(p); !got.IsZero() {
		t.Fatalf("a missing playbookAt is zero, got %v", got)
	}
}

func TestNewestMemberKeepsTheFirstOnATie(t *testing.T) {
	t.Parallel()
	t0 := time.Unix(100, 0)
	ms := []linkMember{{id: "a", at: t0}, {id: "b", at: t0.Add(time.Second)}, {id: "c", at: t0.Add(time.Second)}, {id: "d"}}
	if got := newestMember(ms); got.id != "b" {
		t.Fatalf("newest: %s", got.id)
	}
	if got := newestMember(ms[3:]); got.id != "d" {
		t.Fatalf("one member: %s", got.id)
	}
}

func TestNewLinkID(t *testing.T) {
	t.Parallel()
	a, b := newLinkID(), newLinkID()
	if !strings.HasPrefix(a, "l_") || len(a) != 18 || a == b {
		t.Fatalf("link ids %q %q", a, b)
	}
}

func TestCheckShared(t *testing.T) {
	t.Parallel()
	ok := []map[string]any{
		{},
		{"name": "acme", "color": "teal"},
		{"icon": map[string]any{"kind": "emoji", "value": "x"}},
		{"priority": nil, "agentSettle": nil, "toolApproval": nil, "quiet": nil},
		{"priority": "high", "agentSettle": "auto", "toolApproval": "ask"},
		{"quietNow": nil, "quietLift": nil},
		{"approvalRules": nil},
		{"approvalRules": "allow scripts/status.sh"},
	}
	for _, args := range ok {
		if err := checkShared(args); err != nil {
			t.Errorf("%v: %v", args, err)
		}
	}
	bad := []map[string]any{
		{"name": "  "},
		{"name": 3},
		{"color": "chartreuse"},
		{"icon": map[string]any{"kind": "photo"}},
		{"priority": "urgent"},
		{"agentSettle": "never"},
		{"toolApproval": "maybe"},
		{"approvalRules": 3},
		{"approvalRules": strings.Repeat("x", core.MaxApprovalRules+1)},
		{"quietNow": "not a time"},
		{"quietLift": "not a time"},
		{"quiet": "all day"},
	}
	for _, args := range bad {
		if err := checkShared(args); err == nil {
			t.Errorf("%v: want a refusal", args)
		}
	}
}
