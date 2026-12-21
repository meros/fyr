package engine

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/core/hostkinds"
)

// The owner's values that every front writes to every host it follows: the
// host order (V0.132) and the host marks (V0.171), newest wins; and the
// project groups (decision 0047), replicated per group, with each host's own
// provider policy for a group.
const (
	maxHostOrder = 100
	maxHostMarks = 100
)

func init() {
	hostCommand(hostkinds.KindHostOrderSet, parseHostOrder, func(e *Engine, _ core.Input, o HostOrder) api.Reply {
		kept, err := e.setHostOrder(o)
		if err != nil {
			return failed(500, err.Error())
		}
		return done(kept)
	})
	hostCommand(hostkinds.KindHostMarksSet, parseHostMarks, func(e *Engine, _ core.Input, m HostMarks) api.Reply {
		kept, err := e.setHostMarks(m)
		if err != nil {
			return failed(500, err.Error())
		}
		return done(kept)
	})
	hostCommand(hostkinds.KindProjectGroupsSet, parseProjectGroups, func(e *Engine, _ core.Input, gs []core.ProjectGroup) api.Reply {
		kept, err := e.setProjectGroups(gs)
		if err != nil {
			return failed(500, err.Error())
		}
		return done(map[string]any{"groups": kept})
	})
	hostCommand(hostkinds.KindProjectGroupSetProviders, parseGroupProviders, func(e *Engine, _ core.Input, a groupProvidersArgs) api.Reply {
		res, status, err := e.setGroupProviders(a.GroupID, a.Policy)
		if err != nil {
			return failed(status, err.Error())
		}
		return done(res)
	})
}

// parseHostOrder reads {names, ids?, at}: the hosts by name and, from fronts
// since V0.host-ids, by install id too (decision 0031 F17: the name is
// config and can change, the id cannot).
func parseHostOrder(a core.Args) (HostOrder, error) {
	raw, ok := a["names"].([]any)
	if !ok || len(raw) > maxHostOrder {
		return HostOrder{}, badArgs("names must be a list of at most %d host names", maxHostOrder)
	}
	at, err := time.Parse(time.RFC3339Nano, a.Str("at"))
	if err != nil || at.IsZero() {
		return HostOrder{}, badArgs("at must be the time the owner set the order (RFC 3339)")
	}
	o := HostOrder{Names: cleanList(raw), At: at.UTC()}
	if ids, ok := a["ids"].([]any); ok {
		if len(ids) > maxHostOrder {
			return HostOrder{}, badArgs("ids must be a list of at most %d host ids", maxHostOrder)
		}
		o.IDs = cleanList(ids)
	}
	return o, nil
}

// cleanList is the strings of raw, trimmed, without empties, long ones or
// repeats; nil when none is left.
func cleanList(raw []any) []string {
	var out []string
	seen := map[string]bool{}
	for _, x := range raw {
		s, _ := x.(string)
		s = strings.TrimSpace(s)
		if s == "" || len(s) > 200 || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

// parseHostMarks reads {marks: {id: {icon?, color?, by?}}, at}. An entry with
// neither an icon, a colour nor the owner's choice of the automatic one is
// left out; by keeps only the owner's.
func parseHostMarks(a core.Args) (HostMarks, error) {
	raw, ok := a["marks"].(map[string]any)
	if !ok || len(raw) > maxHostMarks {
		return HostMarks{}, badArgs("marks must be an object of at most %d marks by host id", maxHostMarks)
	}
	at, err := time.Parse(time.RFC3339Nano, a.Str("at"))
	if err != nil || at.IsZero() {
		return HostMarks{}, badArgs("at must be the time the owner set the marks (RFC 3339)")
	}
	out := HostMarks{Marks: map[string]HostMark{}, At: at.UTC()}
	for id, v := range raw {
		m, ok := v.(map[string]any)
		if !ok {
			return HostMarks{}, badArgs("the mark of %s must be {icon, color}", id)
		}
		icon, _ := m["icon"].(string)
		color, _ := m["color"].(string)
		if !hostkinds.HostMarkOK(id, icon, color) {
			return HostMarks{}, badArgs("the mark of %q: an icon is a glyph name or an emoji, a colour a palette name", id)
		}
		by := hostkinds.HostMarkByOf(m["by"])
		if by.Icon != core.ByOwner {
			by.Icon = ""
		}
		if by.Color != core.ByOwner {
			by.Color = ""
		}
		if icon == "" && color == "" && by == (hostkinds.HostMarkBy{}) {
			continue
		}
		out.Marks[id] = HostMark{Icon: icon, Color: color, By: by}
	}
	return out, nil
}

// parseProjectGroups reads {groups}: the whole list, each group valid and
// named once.
func parseProjectGroups(a core.Args) ([]core.ProjectGroup, error) {
	raw, ok := a["groups"]
	if !ok {
		return nil, badArgs("groups is required")
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, badArgs("groups must be a list of project groups")
	}
	var gs []core.ProjectGroup
	if err := json.Unmarshal(b, &gs); err != nil {
		return nil, badArgs("groups must be a list of project groups")
	}
	if len(gs) > core.MaxProjectGroups {
		return nil, badArgs("at most %d project groups are allowed", core.MaxProjectGroups)
	}
	seen := map[string]bool{}
	for i := range gs {
		if err := gs[i].Validate(); err != nil {
			return nil, err
		}
		if seen[gs[i].ID] {
			return nil, badArgs("duplicate project group %q", gs[i].ID)
		}
		seen[gs[i].ID] = true
	}
	return gs, nil
}

// groupProvidersArgs are projectGroup.setProviders': the group and this
// host's policy for it (nil clears it).
type groupProvidersArgs struct {
	GroupID string
	Policy  *core.ProviderPolicy
}

func parseGroupProviders(a core.Args) (groupProvidersArgs, error) {
	gid := strings.TrimSpace(a.Str("groupId"))
	if !core.ValidGroupID(gid) {
		return groupProvidersArgs{}, badArgs("groupId must start with g_ and use lowercase letters, digits, - or _")
	}
	out := groupProvidersArgs{GroupID: gid}
	if raw, exists := a["policy"]; exists && raw != nil {
		b, err := json.Marshal(raw)
		if err != nil {
			return groupProvidersArgs{}, badArgs("policy must be an object")
		}
		var p core.ProviderPolicy
		if err := json.Unmarshal(b, &p); err != nil {
			return groupProvidersArgs{}, badArgs("policy must be {primary?, fallback?, pickMode?, quotaFallback?, allowPaidFallback?, strict?}")
		}
		if err := p.Validate(); err != nil {
			return groupProvidersArgs{}, err
		}
		if !p.IsEmpty() {
			out.Policy = &p
		}
	}
	return out, nil
}
