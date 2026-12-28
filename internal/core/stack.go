package core

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Stacks and HostLiveSlot (decision 0054, SPEC 3.19):
// A Stack is an optional, Settings-only, strictly owner-only reusable
// multi-repo composition: ordered Projects[] (canonical stack & default ship
// order), owner-approved TryCmd and RollbackCmd, and an optional static note.
// No agent MCP tool may create, update or delete a Stack, and ownerAsked
// auto-approval is forbidden on Stack commands.

// StackProject pairs a host project ID with a stable, unique, shell-safe
// environment variable slug (^[A-Z][A-Z0-9_]*$).
type StackProject struct {
	ProjectID string `json:"projectId"`
	EnvSlug   string `json:"envSlug"`
}

// Stack is a reusable multi-repo composition on one host (decision 0054).
type Stack struct {
	ID              string         `json:"id"` // "stk_<16 hex>"
	Name            string         `json:"name"`
	Projects        []StackProject `json:"projects"`                  // ordered: canonical stack & default ship order
	TryCmd          string         `json:"tryCmd,omitempty"`          // shell cmd receiving FYR_WS_DIR_<SLUG>, FYR_WS_CACHE_DIR, FYR_WS_MANIFEST
	TryAllowed      bool           `json:"tryAllowed,omitempty"`      // reset to false on ANY edit to TryCmd
	RollbackCmd     string         `json:"rollbackCmd,omitempty"`     // shell cmd undoing a Try build
	RollbackAllowed bool           `json:"rollbackAllowed,omitempty"` // reset to false on ANY edit to RollbackCmd
	Notes           string         `json:"notes,omitempty"`           // optional static owner note (<=500 chars)
	UpdatedAt       time.Time      `json:"updatedAt"`
}

// HostLiveSlot tracks which workspace's assembled build is currently live on
// this host for StackID (decision 0054). Keyed automatically by Stack.ID.
type HostLiveSlot struct {
	StackID     string            `json:"stackId"`
	WorkspaceID string            `json:"workspaceId"`
	Heads       map[string]string `json:"heads"`                 // projectID -> assembled commit SHA
	BranchHeads map[string]string `json:"branchHeads,omitempty"` // "<thread>/<change>" -> branch HEAD SHA at Try time
	At          time.Time         `json:"at"`
}

// WorkspaceLiveView reports that a workspace currently holds its stack's live
// slot on this host, and how many member branches have moved since Heads.
type WorkspaceLiveView struct {
	StackID       string            `json:"stackId"`
	Heads         map[string]string `json:"heads,omitempty"`
	At            time.Time         `json:"at"`
	MovedBranches int               `json:"movedBranches,omitempty"`
}

// WorkspaceTryRun is the live or last Try / Rollback execution for a workspace.
type WorkspaceTryRun struct {
	Kind    string            `json:"kind"` // "try" | "rollback"
	Running bool              `json:"running,omitempty"`
	OK      bool              `json:"ok,omitempty"`
	Exit    int               `json:"exit,omitempty"`
	Output  string            `json:"output,omitempty"`
	Error   string            `json:"error,omitempty"`
	At      time.Time         `json:"at"`
	EndedAt *time.Time        `json:"endedAt,omitempty"`
	Heads   map[string]string `json:"heads,omitempty"`
}

// StackEnv is what ReduceStack reads beside the stacks.
type StackEnv struct {
	Projects map[string]*Project
}

const (
	KindStackCreate = "stack.create"
	KindStackUpdate = "stack.update"
	KindStackDelete = "stack.delete"

	KindWorkspaceTry      = "workspace.try"
	KindWorkspaceRollback = "workspace.rollback"
	KindWorkspaceShip     = "workspace.ship"

	MaxStackName    = 80
	MaxStackNotes   = 500
	MaxStackCmd     = 4000
	MaxStackEnvSlug = 64
)

var envSlugRe = regexp.MustCompile(`^[A-Z][A-Z0-9_]*$`)

// ValidEnvSlug reports whether s matches ^[A-Z][A-Z0-9_]*$ and fits within MaxStackEnvSlug.
func ValidEnvSlug(s string) bool {
	return len(s) > 0 && len(s) <= MaxStackEnvSlug && envSlugRe.MatchString(s)
}

// SuggestEnvSlug derives a valid, unique shell-safe EnvSlug (^[A-Z][A-Z0-9_]*$)
// from a project name (or fallback ID), avoiding any slug already in used.
func SuggestEnvSlug(name string, used map[string]bool) string {
	var b strings.Builder
	prevUnderscore := false
	for _, r := range strings.ToUpper(strings.TrimSpace(name)) {
		if (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevUnderscore = false
		} else if !prevUnderscore && b.Len() > 0 {
			b.WriteByte('_')
			prevUnderscore = true
		}
	}
	base := strings.Trim(b.String(), "_")
	if base == "" {
		base = "PROJ"
	}
	if base[0] < 'A' || base[0] > 'Z' {
		base = "P_" + base
	}
	if len(base) > MaxStackEnvSlug-4 {
		base = strings.TrimRight(base[:MaxStackEnvSlug-4], "_")
	}
	cand := base
	for i := 2; used[cand]; i++ {
		cand = base + "_" + strconv.Itoa(i)
	}
	return cand
}

// NewStackID returns a new stack id ("stk_<16 hex>").
func NewStackID() string {
	b := make([]byte, 8)
	rand.Read(b)
	return "stk_" + hex.EncodeToString(b)
}

// CloneStack returns a deep copy of s.
func CloneStack(s *Stack) *Stack {
	if s == nil {
		return nil
	}
	c := *s
	c.Projects = slices.Clone(s.Projects)
	return &c
}

// CloneLiveSlot returns a deep copy of slot.
func CloneLiveSlot(slot *HostLiveSlot) *HostLiveSlot {
	if slot == nil {
		return nil
	}
	c := *slot
	c.Heads = maps.Clone(slot.Heads)
	c.BranchHeads = maps.Clone(slot.BranchHeads)
	return &c
}

// CloneTryRun returns a deep copy of tr.
func CloneTryRun(tr *WorkspaceTryRun) *WorkspaceTryRun {
	if tr == nil {
		return nil
	}
	c := *tr
	c.EndedAt = cloneTimePtr(tr.EndedAt)
	c.Heads = maps.Clone(tr.Heads)
	return &c
}

// ProjectIDs returns the ordered project IDs of s.
func (s *Stack) ProjectIDs() []string {
	if s == nil || len(s.Projects) == 0 {
		return nil
	}
	out := make([]string, len(s.Projects))
	for i, sp := range s.Projects {
		out[i] = sp.ProjectID
	}
	return out
}

// StackNotesPrompt returns the static prompt snippet for a workspace's attached
// stack notes (SPEC 3.18 prompt-cache friendly), or "" when none.
func StackNotesPrompt(s *Stack) string {
	if s == nil {
		return ""
	}
	notes := strings.TrimSpace(s.Notes)
	if notes == "" {
		return ""
	}
	return fmt.Sprintf("Stack %q notes: %s", s.Name, notes)
}

// PruneStackProject returns clones of every stack whose Projects list contained
// projectID, with projectID removed and UpdatedAt set to now.
func PruneStackProject(ss map[string]*Stack, projectID string, now time.Time) map[string]*Stack {
	if projectID == "" {
		return nil
	}
	var wrote map[string]*Stack
	for id, s := range ss {
		if !slices.ContainsFunc(s.Projects, func(sp StackProject) bool { return sp.ProjectID == projectID }) {
			continue
		}
		c := CloneStack(s)
		c.Projects = slices.DeleteFunc(c.Projects, func(sp StackProject) bool { return sp.ProjectID == projectID })
		if c.Projects == nil {
			c.Projects = []StackProject{}
		}
		c.UpdatedAt = now
		if wrote == nil {
			wrote = map[string]*Stack{}
		}
		wrote[id] = c
	}
	return wrote
}

// ReduceStack applies one owner-only stack Input to a copy of the stack record.
// after is nil when the stack was deleted. Pure.
func ReduceStack(ss map[string]*Stack, env StackEnv, fresh *Stack, in Input, now time.Time) (before, after *Stack, res Result, err error) {
	k, err := kindOf(in, RecStack)
	if err != nil {
		return nil, nil, Result{}, err
	}
	cur := fresh
	if !k.Makes {
		id := mapArgs(in).trimmed("id")
		if cur = ss[id]; cur == nil {
			return nil, nil, Result{}, reject(RejectNotFound, "no stack %s", id)
		}
		before = cur
	}
	s := CloneStack(cur)
	res, err = k.Reduce(Rec{S: s, StackEnv: env}, in, now)
	if err != nil {
		return nil, nil, Result{}, asRejection(err)
	}
	if s.ID == "" {
		return before, nil, res, nil
	}
	s.UpdatedAt = now
	return before, s, res, nil
}

func init() {
	for _, k := range []*InputKind{
		{Name: KindStackCreate, On: RecStack, Makes: true, From: ownerOnly, Reduce: reduceStackCreate},
		{Name: KindStackUpdate, On: RecStack, From: ownerOnly, Reduce: reduceStackUpdate},
		{Name: KindStackDelete, On: RecStack, From: ownerOnly, Reduce: func(r Rec, in Input, _ time.Time) (Result, error) {
			id, name := r.S.ID, r.S.Name
			*r.S = Stack{}
			return Result{
				Events: []Event{{in.Kind, map[string]any{"by": in.Source.Principal(), "name": name}}},
				Reply:  map[string]any{"id": id},
			}, nil
		}},
	} {
		RegisterKind(k)
	}
}

func parseStackProjects(raw any, env StackEnv) ([]StackProject, error) {
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, reject(RejectBadArgs, "projects must be a list of {projectId, envSlug?}")
	}
	var items []StackProject
	if err := json.Unmarshal(b, &items); err != nil {
		return nil, reject(RejectBadArgs, "projects must be a list of {projectId, envSlug?}")
	}
	if len(items) == 0 {
		return nil, reject(RejectBadArgs, "a stack needs at least one project")
	}
	seenProj := map[string]bool{}
	usedSlugs := map[string]bool{}
	// First pass: validate explicit slugs and reserve them so auto-suggested
	// slugs never collide with explicit ones later in the list.
	for i := range items {
		items[i].ProjectID = strings.TrimSpace(items[i].ProjectID)
		items[i].EnvSlug = strings.TrimSpace(items[i].EnvSlug)
		if items[i].ProjectID == "" {
			return nil, reject(RejectBadArgs, "each stack project needs a projectId")
		}
		if seenProj[items[i].ProjectID] {
			return nil, reject(RejectBadArgs, "duplicate projectId %q in stack", items[i].ProjectID)
		}
		seenProj[items[i].ProjectID] = true
		if env.Projects != nil && env.Projects[items[i].ProjectID] == nil {
			return nil, reject(RejectNotFound, "no project %q", items[i].ProjectID)
		}
		if items[i].EnvSlug != "" {
			if !ValidEnvSlug(items[i].EnvSlug) {
				return nil, reject(RejectBadArgs, "envSlug %q must match ^[A-Z][A-Z0-9_]*$", items[i].EnvSlug)
			}
			if usedSlugs[items[i].EnvSlug] {
				return nil, reject(RejectBadArgs, "duplicate envSlug %q in stack", items[i].EnvSlug)
			}
			usedSlugs[items[i].EnvSlug] = true
		}
	}
	// Second pass: auto-suggest omitted EnvSlugs uniquely.
	for i := range items {
		if items[i].EnvSlug != "" {
			continue
		}
		hint := items[i].ProjectID
		if env.Projects != nil && env.Projects[items[i].ProjectID] != nil && env.Projects[items[i].ProjectID].Name != "" {
			hint = env.Projects[items[i].ProjectID].Name
		}
		slug := SuggestEnvSlug(hint, usedSlugs)
		items[i].EnvSlug = slug
		usedSlugs[slug] = true
	}
	return items, nil
}

func validateStackCmd(raw any, field string) (string, error) {
	if raw == nil {
		return "", nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", reject(RejectBadArgs, "%s must be a string", field)
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if utf8.RuneCountInString(s) > MaxStackCmd {
		return "", reject(RejectBadArgs, "%s is at most %d characters", field, MaxStackCmd)
	}
	return s, nil
}

func validateStackNotes(raw any) (string, error) {
	if raw == nil {
		return "", nil
	}
	s, ok := raw.(string)
	if !ok {
		return "", reject(RejectBadArgs, "notes must be text")
	}
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if utf8.RuneCountInString(s) > MaxStackNotes {
		return "", reject(RejectBadArgs, "notes is at most %d characters", MaxStackNotes)
	}
	return s, nil
}

func reduceStackCreate(r Rec, in Input, now time.Time) (Result, error) {
	a, s := mapArgs(in), r.S
	name := strings.Join(strings.Fields(a.trimmed("name")), " ")
	if name == "" {
		return Result{}, reject(RejectBadArgs, "a stack needs a name")
	}
	if utf8.RuneCountInString(name) > MaxStackName {
		return Result{}, reject(RejectBadArgs, "stack name is at most %d characters", MaxStackName)
	}
	rawProjs, hasProjs := a["projects"]
	if !hasProjs || rawProjs == nil {
		return Result{}, reject(RejectBadArgs, "a stack needs at least one project")
	}
	projs, err := parseStackProjects(rawProjs, r.StackEnv)
	if err != nil {
		return Result{}, err
	}
	tryCmd, err := validateStackCmd(a["tryCmd"], "tryCmd")
	if err != nil {
		return Result{}, err
	}
	rbCmd, err := validateStackCmd(a["rollbackCmd"], "rollbackCmd")
	if err != nil {
		return Result{}, err
	}
	notes, err := validateStackNotes(a["notes"])
	if err != nil {
		return Result{}, err
	}
	s.Name = name
	s.Projects = projs
	s.TryCmd = tryCmd
	// Security invariant: commands start unapproved on creation; explicit owner
	// approval via stack.update {id, tryAllowed: true} / {rollbackAllowed: true}
	// binds approval to the exact stored command text.
	s.TryAllowed = false
	s.RollbackCmd = rbCmd
	s.RollbackAllowed = false
	s.Notes = notes
	s.UpdatedAt = now
	return Result{
		Events: []Event{{in.Kind, map[string]any{"by": in.Source.Principal(), "name": s.Name}}},
		Reply:  map[string]any{"id": s.ID},
	}, nil
}

func reduceStackUpdate(r Rec, in Input, _ time.Time) (Result, error) {
	a, s := mapArgs(in), r.S
	if raw, ok := a["name"]; ok {
		str, isStr := raw.(string)
		if !isStr {
			return Result{}, reject(RejectBadArgs, "name must be a string")
		}
		name := strings.Join(strings.Fields(strings.TrimSpace(str)), " ")
		if name == "" {
			return Result{}, reject(RejectBadArgs, "a stack needs a name")
		}
		if utf8.RuneCountInString(name) > MaxStackName {
			return Result{}, reject(RejectBadArgs, "stack name is at most %d characters", MaxStackName)
		}
		s.Name = name
	}
	if raw, ok := a["projects"]; ok {
		projs, err := parseStackProjects(raw, r.StackEnv)
		if err != nil {
			return Result{}, err
		}
		s.Projects = projs
	}
	tryEdited := false
	if raw, ok := a["tryCmd"]; ok {
		cmd, err := validateStackCmd(raw, "tryCmd")
		if err != nil {
			return Result{}, err
		}
		if cmd != s.TryCmd {
			s.TryCmd = cmd
			s.TryAllowed = false // ALWAYS reset approval on ANY edit to TryCmd
			tryEdited = true
		}
	}
	if raw, ok := a["tryAllowed"]; ok {
		allow, isBool := raw.(bool)
		if !isBool {
			return Result{}, reject(RejectBadArgs, "tryAllowed must be a boolean")
		}
		// Security invariant: editing TryCmd ALWAYS resets TryAllowed = false.
		// Explicit approval only applies to the exact unchanged command text.
		if !tryEdited {
			if allow && s.TryCmd == "" {
				return Result{}, reject(RejectBadArgs, "cannot allow an empty tryCmd")
			}
			s.TryAllowed = allow
		}
	}
	rbEdited := false
	if raw, ok := a["rollbackCmd"]; ok {
		cmd, err := validateStackCmd(raw, "rollbackCmd")
		if err != nil {
			return Result{}, err
		}
		if cmd != s.RollbackCmd {
			s.RollbackCmd = cmd
			s.RollbackAllowed = false // ALWAYS reset approval on ANY edit to RollbackCmd
			rbEdited = true
		}
	}
	if raw, ok := a["rollbackAllowed"]; ok {
		allow, isBool := raw.(bool)
		if !isBool {
			return Result{}, reject(RejectBadArgs, "rollbackAllowed must be a boolean")
		}
		if !rbEdited {
			if allow && s.RollbackCmd == "" {
				return Result{}, reject(RejectBadArgs, "cannot allow an empty rollbackCmd")
			}
			s.RollbackAllowed = allow
		}
	}
	if raw, ok := a["notes"]; ok {
		notes, err := validateStackNotes(raw)
		if err != nil {
			return Result{}, err
		}
		s.Notes = notes
	}
	return Result{
		Events: []Event{{in.Kind, map[string]any{"by": in.Source.Principal(), "name": s.Name}}},
		Reply:  map[string]any{"id": s.ID},
	}, nil
}
