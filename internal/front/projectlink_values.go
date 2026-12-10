package front

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/meros/fyr/internal/core"
)

// The pure parts of a project link (decision 0034): which values a link's
// members share, how they are read from a record, which member is newest, and
// which values a host would refuse. projectlink.go holds the commands and the
// syncs that write them, under f.mu.

// sharedKeys are the values a link's members share.
var sharedKeys = []string{"name", "color", "icon", "quiet", "quietNow", "quietLift", "priority", "agentSettle", "toolApproval", "approvalRules"} // V0.linked-agent-settle, V0.tool-approval-judge, V0.quiet-now, V0.approval-rules

func newLinkID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "l_" + hex.EncodeToString(b)
}

// linkMember is one record of a link, as the front last saw it.
type linkMember struct {
	l  *link
	id string
	at time.Time
	p  map[string]any
}

func sharedAtOf(p map[string]any) time.Time {
	s, _ := p["sharedAt"].(string)
	at, _ := time.Parse(time.RFC3339Nano, s)
	return at
}

// sharedOf is a record's shared values; a cleared quiet list, a normal
// priority (V0.project-priority), no quiet stretch started by hand
// (V0.quiet-now), ask for agentSettle / toolApproval and no approvalRules
// (V0.approval-rules) are sent as null.
func sharedOf(p map[string]any) map[string]any {
	out := map[string]any{"quiet": p["quiet"], "quietNow": p["quietNow"], "quietLift": p["quietLift"], "priority": p["priority"], "agentSettle": p["agentSettle"], "toolApproval": p["toolApproval"], "approvalRules": p["approvalRules"]}
	for _, k := range sharedKeys[:3] {
		if v, ok := p[k]; ok {
			out[k] = v
		}
	}
	return out
}

func newestMember(ms []linkMember) linkMember {
	best := ms[0]
	for _, m := range ms[1:] {
		if m.at.After(best.at) {
			best = m
		}
	}
	return best
}

func playbookAtOf(p map[string]any) time.Time {
	s, _ := p["playbookAt"].(string)
	at, _ := time.Parse(time.RFC3339Nano, s)
	return at
}

func imageAtOf(p map[string]any) time.Time {
	s, _ := p["imageAt"].(string)
	at, _ := time.Parse(time.RFC3339Nano, s)
	return at
}

func groupAtOf(p map[string]any) time.Time {
	s, _ := p["groupAt"].(string)
	at, _ := time.Parse(time.RFC3339Nano, s)
	return at
}

// groupInheritableKeys are the cross-host inheritable fields controlled by Project.Own.
var groupInheritableKeys = []string{"quiet", "priority", "agentSettle", "toolApproval"}

func ownOf(p map[string]any) map[string]any {
	out := map[string]any{}
	if m, ok := p["own"].(map[string]any); ok {
		for _, k := range groupInheritableKeys {
			if b, ok := m[k].(bool); ok && b {
				out[k] = true
			}
		}
	}
	return out
}

// checkShared refuses a value no host would take, before any host is written.
func checkShared(args map[string]any) error {
	if v, ok := args["name"]; ok {
		if s, _ := v.(string); strings.TrimSpace(s) == "" {
			return fmt.Errorf("a project needs a name")
		}
	}
	if v, ok := args["color"]; ok {
		if s, _ := v.(string); !core.ValidColor(s) {
			return fmt.Errorf("color must be one of %v", core.Palette)
		}
	}
	if v, ok := args["icon"]; ok {
		var ic core.Icon
		b, _ := json.Marshal(v)
		json.Unmarshal(b, &ic)
		if ic.Kind != "monogram" && ic.Kind != "emoji" && ic.Kind != "line" {
			return fmt.Errorf("icon kind must be monogram, emoji or line")
		}
	}
	if v, ok := args["priority"]; ok && v != nil {
		if s, _ := v.(string); !core.ValidPriority(s) {
			return fmt.Errorf("priority must be high, normal or low")
		}
	}
	if v, ok := args["agentSettle"]; ok && v != nil {
		if s, _ := v.(string); s != core.AgentSettleAsk && s != core.AgentSettleAuto {
			return fmt.Errorf("agentSettle must be ask or auto")
		}
	}
	if v, ok := args["toolApproval"]; ok && v != nil {
		if s, _ := v.(string); s != core.ToolApprovalAsk && s != core.ToolApprovalAuto {
			return fmt.Errorf("toolApproval must be ask or auto")
		}
	}
	if v, ok := args["approvalRules"]; ok && v != nil { // V0.approval-rules
		s, isStr := v.(string)
		if !isStr {
			return fmt.Errorf("approvalRules must be text")
		}
		if utf8.RuneCountInString(strings.TrimSpace(s)) > core.MaxApprovalRules {
			return fmt.Errorf("approvalRules must be at most %d characters", core.MaxApprovalRules)
		}
	}
	if v, ok := args["quietNow"]; ok {
		if _, err := core.ParseQuietNow(v, time.Now()); err != nil {
			return err
		}
	}
	if v, ok := args["quietLift"]; ok { // V0.quiet-lift
		if _, err := core.ParseQuietLift(v, time.Now()); err != nil {
			return err
		}
	}
	if v, ok := args["quiet"]; ok && v != nil {
		var q core.QuietHours
		b, _ := json.Marshal(v)
		if err := json.Unmarshal(b, &q); err != nil {
			return fmt.Errorf("quiet must be a list of {from, to, days?}")
		}
		return q.Validate()
	}
	return nil
}
