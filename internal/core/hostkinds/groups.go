package hostkinds

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/meros/fyr/internal/core"
)

// Decision 0047, V0.project-groups: cross-host replicated project groups
// (host.projectGroupsSet) and host-local group provider policies
// (projectGroup.setProviders). Both are owner-only host commands with receipts.
const (
	KindProjectGroupsSet                           = "host.projectGroupsSet"
	EffectProjectGroupsSet         core.EffectKind = "projectGroups.set"
	KindProjectGroupSetProviders                   = "projectGroup.setProviders"
	EffectProjectGroupSetProviders core.EffectKind = "projectGroup.setProviders"
)

func init() {
	core.RegisterKind(&core.InputKind{
		Name:  KindProjectGroupsSet,
		On:    core.RecHost,
		From:  ownerOnly,
		Await: true,
		Reduce: func(_ core.Rec, in core.Input, _ time.Time) (core.Result, error) {
			a := core.MapArgs(in)
			raw, ok := a["groups"]
			if !ok {
				return core.Result{}, reject(core.RejectBadArgs, "groups is required")
			}
			b, err := json.Marshal(raw)
			if err != nil {
				return core.Result{}, reject(core.RejectBadArgs, "groups must be a list of project groups")
			}
			var gs []core.ProjectGroup
			if err := json.Unmarshal(b, &gs); err != nil {
				return core.Result{}, reject(core.RejectBadArgs, "groups must be a list of project groups")
			}
			if len(gs) > core.MaxProjectGroups {
				return core.Result{}, reject(core.RejectBadArgs, "at most %d project groups are allowed", core.MaxProjectGroups)
			}
			seen := map[string]bool{}
			for i := range gs {
				if err := gs[i].Validate(); err != nil {
					return core.Result{}, err
				}
				if seen[gs[i].ID] {
					return core.Result{}, reject(core.RejectBadArgs, "duplicate project group %q", gs[i].ID)
				}
				seen[gs[i].ID] = true
			}
			return core.Result{Effects: []core.Effect{{
				Kind:    EffectProjectGroupsSet,
				Request: &core.EffectReq{Action: KindProjectGroupsSet, Args: map[string]any{"groups": gs}},
			}}}, nil
		},
	})

	core.RegisterKind(&core.InputKind{
		Name:  KindProjectGroupSetProviders,
		On:    core.RecHost,
		From:  ownerOnly,
		Await: true,
		Reduce: func(_ core.Rec, in core.Input, _ time.Time) (core.Result, error) {
			a := core.MapArgs(in)
			gid := strings.TrimSpace(a.Str("groupId"))
			if !core.ValidGroupID(gid) {
				return core.Result{}, reject(core.RejectBadArgs, "groupId must start with g_ and use lowercase letters, digits, - or _")
			}
			var pol *core.ProviderPolicy
			if raw, exists := a["policy"]; exists && raw != nil {
				b, err := json.Marshal(raw)
				if err != nil {
					return core.Result{}, reject(core.RejectBadArgs, "policy must be an object")
				}
				var p core.ProviderPolicy
				if err := json.Unmarshal(b, &p); err != nil {
					return core.Result{}, reject(core.RejectBadArgs, "policy must be {primary?, fallback?, pickMode?, quotaFallback?, allowPaidFallback?, strict?}")
				}
				if err := p.Validate(); err != nil {
					return core.Result{}, err
				}
				if !p.IsEmpty() {
					pol = &p
				}
			}
			return core.Result{Effects: []core.Effect{{
				Kind:    EffectProjectGroupSetProviders,
				Request: &core.EffectReq{Action: KindProjectGroupSetProviders, Args: map[string]any{"groupId": gid, "policy": pol}},
			}}}, nil
		},
	})
}
