package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// Decision 0047, V0.project-groups: Project groups hold shared cross-host
// policies with explicit per-project overrides and host-local provider policies.

const (
	// KindProjectSharedGroup replicates a linked project's groupId and own
	// overrides stamped by GroupAt (decision 0034, decision 0047). Kept separate
	// from SharedAt so an older host during a rolling upgrade cannot strip
	// groupId/own and clobber them across upgraded hosts.
	KindProjectSharedGroup = "project.sharedGroup"

	// GroupTombstoneTTL is how long deleted group tombstones are retained for
	// offline-host catch-up before pruning (decision 0047 §1, §3).
	GroupTombstoneTTL = 90 * 24 * time.Hour

	// MaxProjectGroups bounds the number of replicated project groups.
	MaxProjectGroups = 200
)

// ProjectGroup is a replicated cross-host policy group (decision 0047 §1).
// Groups hold standing Quiet windows only; transient QuietNow/QuietLift remain
// strictly per-project. Host-local provider lists live in SQLite keyed by ID,
// while StrictProviders replicates cross-host so unconfigured hosts fail closed.
type ProjectGroup struct {
	ID              string     `json:"id"` // "g_<16 hex>"
	Name            string     `json:"name"`
	Quiet           QuietHours `json:"quiet,omitempty"`           // standing schedule only
	Priority        string     `json:"priority,omitempty"`        // "high" | "low" | "" (normal)
	AgentSettle     string     `json:"agentSettle,omitempty"`     // "auto" | "" (ask)
	ToolApproval    string     `json:"toolApproval,omitempty"`    // "auto" | "" (ask)
	StrictProviders bool       `json:"strictProviders,omitempty"` // cross-host fail-closed compliance policy
	UpdatedAt       time.Time  `json:"updatedAt"`
	DeletedAt       *time.Time `json:"deletedAt,omitempty"` // tombstone, pruned after 90 days
}

// ProjectOverrides marks which cross-host inheritable fields a grouped project
// explicitly overrides rather than inheriting from its group (decision 0047 §1).
type ProjectOverrides struct {
	Quiet        bool `json:"quiet,omitempty"`
	Priority     bool `json:"priority,omitempty"`
	AgentSettle  bool `json:"agentSettle,omitempty"`
	ToolApproval bool `json:"toolApproval,omitempty"`
}

// IsZero reports whether no cross-host field is overridden.
func (o ProjectOverrides) IsZero() bool {
	return !o.Quiet && !o.Priority && !o.AgentSettle && !o.ToolApproval
}

// ResolvedProject holds the effective policy values for a project after
// two-level resolution: explicit project override -> group value -> system default
// (decision 0047 §2).
type ResolvedProject struct {
	Quiet           QuietHours     `json:"quiet,omitempty"`
	QuietNow        *time.Time     `json:"quietNow,omitempty"`
	QuietLift       *time.Time     `json:"quietLift,omitempty"`
	Priority        string         `json:"priority,omitempty"`
	AgentSettle     string         `json:"agentSettle,omitempty"`
	ToolApproval    string         `json:"toolApproval,omitempty"`
	Providers       ProviderPolicy `json:"providers,omitzero"`
	StrictProviders bool           `json:"strictProviders,omitempty"`
}

// SettlesOnRequest reports whether the resolved project auto-settles on an
// agent's settle_request.
func (r ResolvedProject) SettlesOnRequest() bool { return r.AgentSettle == AgentSettleAuto }

// AutoJudgesApprovals reports whether the resolved project runs the tool
// approval judge before asking the owner.
func (r ResolvedProject) AutoJudgesApprovals() bool { return r.ToolApproval == ToolApprovalAuto }

// Rank returns the resolved priority as a number: 1 high, 0 normal, -1 low.
func (r ResolvedProject) Rank() int {
	switch r.Priority {
	case PriorityHigh:
		return 1
	case PriorityLow:
		return -1
	}
	return 0
}

// QuietAt returns the end of the quiet stretch holding at now (in now's time
// zone), composing per-project QuietNow and QuietLift over the effective
// standing Quiet schedule.
func (r ResolvedProject) QuietAt(now time.Time) (time.Time, bool) {
	if len(r.Quiet) == 0 && r.QuietNow == nil {
		return time.Time{}, false
	}
	return QuietUntilLifted(r.Quiet, r.QuietNow, r.QuietLift, now)
}

// EffectiveProviderPolicy returns the resolved host-local provider policy,
// including cross-host fail-closed StrictProviders.
func (r ResolvedProject) EffectiveProviderPolicy() ProviderPolicy { return r.Providers }

// ProjectEnv is what a project's reduce reads beside the host's projects
// (decision 0047): replicated groups and host-local group provider policies.
type ProjectEnv struct {
	Groups         map[string]*ProjectGroup
	GroupProviders map[string]*ProviderPolicy
}

// NewGroupID returns a new project group id: "g_" and 16 lowercase hex digits.
func NewGroupID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "g_" + hex.EncodeToString(b)
}

// ValidGroupID reports whether s is a valid project group id: "g_" followed by
// 1 to 48 lowercase letters, digits, hyphens or underscores.
func ValidGroupID(s string) bool {
	rest, ok := strings.CutPrefix(s, "g_")
	if !ok || len(rest) == 0 || len(rest) > 48 {
		return false
	}
	for i := range len(rest) {
		c := rest[i]
		if !((c >= 'a' && c <= 'z') || (c >= '0' && c <= '9') || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// IsDeleted reports whether g is a tombstone.
func (g *ProjectGroup) IsDeleted() bool { return g != nil && g.DeletedAt != nil }

// Validate checks and normalizes g in place.
func (g *ProjectGroup) Validate() error {
	if !ValidGroupID(g.ID) {
		return reject(RejectBadArgs, "group id must start with g_ and use lowercase letters, digits, - or _")
	}
	g.Name = strings.TrimSpace(g.Name)
	if g.DeletedAt == nil && g.Name == "" {
		return reject(RejectBadArgs, "a project group needs a name")
	}
	if len(g.Quiet) == 0 {
		g.Quiet = nil
	} else if err := g.Quiet.Validate(); err != nil {
		return reject(RejectBadArgs, "%s", err.Error())
	}
	if !ValidPriority(g.Priority) {
		return reject(RejectBadArgs, "priority must be high, normal or low")
	}
	if g.Priority == "normal" {
		g.Priority = ""
	}
	switch g.AgentSettle {
	case "", AgentSettleAsk:
		g.AgentSettle = ""
	case AgentSettleAuto:
	default:
		return reject(RejectBadArgs, "agentSettle must be ask or auto")
	}
	switch g.ToolApproval {
	case "", ToolApprovalAsk:
		g.ToolApproval = ""
	case ToolApprovalAuto:
	default:
		return reject(RejectBadArgs, "toolApproval must be ask or auto")
	}
	if g.UpdatedAt.IsZero() {
		return reject(RejectBadArgs, "updatedAt is required")
	}
	g.UpdatedAt = g.UpdatedAt.UTC()
	if g.DeletedAt != nil {
		d := g.DeletedAt.UTC()
		g.DeletedAt = &d
	}
	return nil
}

// CloneProjectGroup returns a deep copy of g.
func CloneProjectGroup(g *ProjectGroup) *ProjectGroup {
	if g == nil {
		return nil
	}
	cp := *g
	cp.Quiet = cloneQuiet(g.Quiet)
	if g.DeletedAt != nil {
		d := *g.DeletedAt
		cp.DeletedAt = &d
	}
	return &cp
}

// CloneProviderPolicy returns a deep copy of pol.
func CloneProviderPolicy(pol *ProviderPolicy) *ProviderPolicy {
	if pol == nil {
		return nil
	}
	cp := cloneProviderPolicyVal(*pol)
	return &cp
}

func cloneProviderPolicyVal(pol ProviderPolicy) ProviderPolicy {
	pol.Primary = slices.Clone(pol.Primary)
	pol.Fallback = slices.Clone(pol.Fallback)
	return pol
}

func cloneQuiet(qs QuietHours) QuietHours {
	if len(qs) == 0 {
		return nil
	}
	out := make(QuietHours, len(qs))
	for i, q := range qs {
		out[i] = Quiet{From: q.From, To: q.To, Days: slices.Clone(q.Days)}
	}
	return out
}

// ResolveProject resolves a project's effective policies in two levels:
// explicit project override -> active group value -> system default
// (decision 0047 §2). Cross-host g.StrictProviders applies whenever the project
// is actively grouped and !p.OwnProviders, failing closed even if gp == nil.
func ResolveProject(p *Project, g *ProjectGroup, gp *ProviderPolicy) ResolvedProject {
	if p == nil {
		return ResolvedProject{}
	}
	activeGroup := g
	if activeGroup != nil && (activeGroup.ID != p.GroupID || activeGroup.DeletedAt != nil) {
		activeGroup = nil
	}
	return resolveWithGroup(p, activeGroup, gp)
}

// resolveWithGroup resolves p against g (allowing a tombstone g during
// delete materialization when g.ID == p.GroupID).
func resolveWithGroup(p *Project, g *ProjectGroup, gp *ProviderPolicy) ResolvedProject {
	if p == nil {
		return ResolvedProject{}
	}
	grouped := p.GroupID != "" && g != nil && g.ID == p.GroupID
	r := ResolvedProject{
		QuietNow:  p.QuietNow,
		QuietLift: p.QuietLift,
	}
	if !grouped {
		r.Quiet = cloneQuiet(p.Quiet)
		r.Priority = p.Priority
		r.AgentSettle = p.AgentSettle
		r.ToolApproval = p.ToolApproval
		if p.GroupID != "" && !p.OwnProviders && gp != nil {
			r.Providers = cloneProviderPolicyVal(*gp)
		} else {
			r.Providers = cloneProviderPolicyVal(p.EffectiveProviders())
		}
		r.StrictProviders = r.Providers.Strict
		return r
	}
	if p.Own.Quiet {
		r.Quiet = cloneQuiet(p.Quiet)
	} else {
		r.Quiet = cloneQuiet(g.Quiet)
	}
	if p.Own.Priority {
		r.Priority = p.Priority
	} else {
		r.Priority = g.Priority
	}
	if p.Own.AgentSettle {
		r.AgentSettle = p.AgentSettle
	} else {
		r.AgentSettle = g.AgentSettle
	}
	if p.Own.ToolApproval {
		r.ToolApproval = p.ToolApproval
	} else {
		r.ToolApproval = g.ToolApproval
	}
	if p.OwnProviders {
		r.Providers = cloneProviderPolicyVal(p.EffectiveProviders())
	} else {
		if gp != nil {
			r.Providers = cloneProviderPolicyVal(*gp)
		}
		if g.StrictProviders {
			r.Providers.Strict = true
		}
	}
	r.StrictProviders = r.Providers.Strict
	return r
}

// MaterializeProject copies a grouped project's current effective cross-host
// fields (including StrictProviders) and host-local group provider policy onto
// p, then clears GroupID, Own, and OwnProviders so leaving or deleting a group
// never abruptly drops policies (decision 0047 §2).
func MaterializeProject(p *Project, g *ProjectGroup, gp *ProviderPolicy) {
	if p == nil || p.GroupID == "" {
		return
	}
	r := resolveWithGroup(p, g, gp)
	p.Quiet = cloneQuiet(r.Quiet)
	p.Priority = r.Priority
	p.AgentSettle = r.AgentSettle
	p.ToolApproval = r.ToolApproval
	if r.Providers.IsEmpty() {
		p.Providers = nil
		p.Profile, p.Model, p.Effort = "", "", ""
	} else {
		pol := cloneProviderPolicyVal(r.Providers)
		p.Providers = &pol
		if len(pol.Primary) > 0 {
			p.Profile, p.Model, p.Effort = pol.Primary[0].Profile, pol.Primary[0].Model, pol.Primary[0].Effort
		} else {
			p.Profile, p.Model, p.Effort = "", "", ""
		}
	}
	p.GroupID = ""
	p.Own = ProjectOverrides{}
	p.OwnProviders = false
}

// GroupWins reports whether incoming beats local under per-group LWW rules:
// strictly newer UpdatedAt wins, and on equal UpdatedAt a tombstone beats a
// live record (decision 0047 §3).
func GroupWins(local, incoming *ProjectGroup) bool {
	if incoming == nil {
		return false
	}
	if local == nil {
		return true
	}
	if incoming.UpdatedAt.After(local.UpdatedAt) {
		return true
	}
	if incoming.UpdatedAt.Equal(local.UpdatedAt) && incoming.DeletedAt != nil && local.DeletedAt == nil {
		return true
	}
	return false
}

// MergeProjectGroups performs a per-group LWW merge of incoming into local and
// prunes tombstones older than GroupTombstoneTTL relative to now (decision 0047 §3).
// Returns the merged map, the IDs whose stored record changed, the IDs that
// transitioned to deleted (with their pre-delete live group or incoming
// tombstone for materialization), and the IDs pruned from storage.
func MergeProjectGroups(local, incoming map[string]*ProjectGroup, now time.Time) (
	merged map[string]*ProjectGroup,
	changed []string,
	newlyDeleted map[string]*ProjectGroup,
	pruned []string,
) {
	merged = make(map[string]*ProjectGroup, len(local)+len(incoming))
	for id, g := range local {
		merged[id] = CloneProjectGroup(g)
	}
	newlyDeleted = map[string]*ProjectGroup{}
	changedSet := map[string]bool{}
	for id, inc := range incoming {
		cur := merged[id]
		if !GroupWins(cur, inc) {
			continue
		}
		if inc.DeletedAt != nil && (cur == nil || cur.DeletedAt == nil) {
			if cur != nil {
				newlyDeleted[id] = CloneProjectGroup(cur)
			} else {
				newlyDeleted[id] = CloneProjectGroup(inc)
			}
		}
		merged[id] = CloneProjectGroup(inc)
		changedSet[id] = true
	}
	for id, g := range merged {
		if g.DeletedAt != nil && now.Sub(*g.DeletedAt) > GroupTombstoneTTL {
			delete(merged, id)
			delete(changedSet, id)
			pruned = append(pruned, id)
		}
	}
	for id := range changedSet {
		changed = append(changed, id)
	}
	slices.Sort(changed)
	slices.Sort(pruned)
	return merged, changed, newlyDeleted, pruned
}

// SameQuiet reports whether two QuietHours schedules are identical.
func SameQuiet(a, b QuietHours) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].From != b[i].From || a[i].To != b[i].To || !slices.Equal(a[i].Days, b[i].Days) {
			return false
		}
	}
	return true
}

// SameProviderPolicy reports whether two ProviderPolicy values are identical.
func SameProviderPolicy(a, b ProviderPolicy) bool {
	return a.PickMode == b.PickMode &&
		a.QuotaFallback == b.QuotaFallback &&
		a.AllowPaidFallback == b.AllowPaidFallback &&
		a.Strict == b.Strict &&
		slices.Equal(a.Primary, b.Primary) &&
		slices.Equal(a.Fallback, b.Fallback)
}

func bumpStamp(prev, now time.Time) time.Time {
	if !now.After(prev) {
		return prev.Add(time.Millisecond)
	}
	return now
}

// assignGroupOverrides computes Own and OwnProviders when a project joins group g
// (with host-local gp): fields matching the system default or the group's value
// inherit immediately; genuinely differing fields stay overridden (decision 0047 §2).
func assignGroupOverrides(p *Project, g *ProjectGroup, gp *ProviderPolicy) {
	p.Own = ProjectOverrides{
		Quiet:        len(p.Quiet) > 0 && (g == nil || !SameQuiet(p.Quiet, g.Quiet)),
		Priority:     p.Priority != "" && (g == nil || p.Priority != g.Priority),
		AgentSettle:  p.AgentSettle != "" && (g == nil || p.AgentSettle != g.AgentSettle),
		ToolApproval: p.ToolApproval != "" && (g == nil || p.ToolApproval != g.ToolApproval),
	}
	assignOwnProviders(p, g, gp)
}

func assignOwnProviders(p *Project, g *ProjectGroup, gp *ProviderPolicy) {
	cur := p.EffectiveProviders()
	if cur.IsEmpty() {
		p.OwnProviders = false
		return
	}
	var groupPol ProviderPolicy
	if gp != nil {
		groupPol = *gp
	}
	if g != nil && g.StrictProviders {
		groupPol.Strict = true
	}
	p.OwnProviders = !SameProviderPolicy(cur, groupPol)
}

// reduceProjectSharedGroup applies another linked member's groupId and own
// overrides when its GroupAt stamp is newer than this record's (decision 0047 §3).
// Clearing groupId atomically materializes effective cross-host fields and
// host-local group_providers onto the project.
func reduceProjectSharedGroup(r Rec, in Input, _ time.Time) (Result, error) {
	a := mapArgs(in)
	p := r.P
	if l := a.Str("link"); l == "" || l != p.Link {
		return Result{}, reject(RejectBadArgs, "project %s is not in link %s", p.ID, l)
	}
	at, err := time.Parse(time.RFC3339Nano, a.Str("at"))
	if err != nil || at.IsZero() {
		return Result{}, reject(RejectBadArgs, "at must be a time")
	}
	if !at.After(p.GroupAt) {
		return Result{Reply: map[string]any{"id": p.ID, "kept": true}}, nil
	}
	gid := strings.TrimSpace(a.Str("groupId"))
	if gid != "" && !ValidGroupID(gid) {
		return Result{}, reject(RejectBadArgs, "groupId must start with g_ and use lowercase letters, digits, - or _")
	}
	var own ProjectOverrides
	if raw, ok := a["own"]; ok && raw != nil {
		b, err := json.Marshal(raw)
		if err != nil {
			return Result{}, reject(RejectBadArgs, "own must be an object")
		}
		if err := json.Unmarshal(b, &own); err != nil {
			return Result{}, reject(RejectBadArgs, "own must be {quiet?, priority?, agentSettle?, toolApproval?}")
		}
	}
	oldGroupID := p.GroupID
	switch {
	case oldGroupID != "" && gid == "":
		MaterializeProject(p, r.ProjectEnv.Groups[oldGroupID], r.ProjectEnv.GroupProviders[oldGroupID])
	case gid != "":
		if oldGroupID != "" && oldGroupID != gid {
			MaterializeProject(p, r.ProjectEnv.Groups[oldGroupID], r.ProjectEnv.GroupProviders[oldGroupID])
		}
		p.GroupID = gid
		p.Own = own
		if oldGroupID != gid {
			assignOwnProviders(p, r.ProjectEnv.Groups[gid], r.ProjectEnv.GroupProviders[gid])
		}
	default:
		p.GroupID = ""
		p.Own = ProjectOverrides{}
	}
	p.GroupAt = at.UTC()
	return Result{Events: []Event{{"command", map[string]any{"action": in.Kind, "commandId": in.CmdID}}}, Reply: map[string]any{"id": p.ID}}, nil
}
