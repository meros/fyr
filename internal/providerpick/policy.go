package providerpick

import (
	"fmt"
	"slices"

	"github.com/meros/fyr/internal/core"
	"github.com/meros/fyr/internal/provider"
)

// Allowed reports whether profile p may run for project under policy
// (decision 0046, V0.provider-policy; decision 0047, V0.project-groups):
//   - Provider-side: (len(p.Projects) == 0 && len(p.Groups) == 0), or
//     project != nil and (p.Projects contains project.ID || (project.GroupID != ""
//     && p.Groups contains project.GroupID)). Scratch threads (project == nil)
//     allow only unlimited providers.
//   - Policy-side (fail-closed): when policy.Strict is true, p.ID must appear
//     in policy.Primary or policy.Fallback. When policy.Strict is true and both
//     lists are empty, zero providers are allowed.
func Allowed(p provider.Profile, project *core.Project, policy core.ProviderPolicy) bool {
	if len(p.Projects) > 0 || len(p.Groups) > 0 {
		if project == nil {
			return false
		}
		inProject := slices.Contains(p.Projects, project.ID)
		inGroup := project.GroupID != "" && slices.Contains(p.Groups, project.GroupID)
		if !inProject && !inGroup {
			return false
		}
	}
	if policy.Strict && !policy.ContainsProfile(p.ID) {
		return false
	}
	return true
}

// DeniedReason returns "" if profileID (with optional resolved prof) is
// allowed for project under policy, or a clear error message explaining why not.
func DeniedReason(profileID string, prof *provider.Profile, project *core.Project, group *core.ProjectGroup, policy core.ProviderPolicy) string {
	provName := profileID
	if prof != nil && prof.Name != "" {
		provName = prof.Name
	}
	projName := "this project"
	if project != nil && project.Name != "" {
		projName = project.Name
	}
	strictName := projName
	if project != nil && !project.OwnProviders && group != nil && group.ID == project.GroupID && group.DeletedAt == nil && group.Name != "" {
		strictName = group.Name
	}
	if policy.Strict {
		if len(policy.Primary) == 0 && len(policy.Fallback) == 0 {
			return fmt.Sprintf("No providers configured for %s on this host", strictName)
		}
		if !policy.ContainsProfile(profileID) {
			return fmt.Sprintf("provider %s is not allowed for %s", provName, projName)
		}
	}
	if prof != nil && (len(prof.Projects) > 0 || len(prof.Groups) > 0) {
		if project == nil {
			return fmt.Sprintf("provider %s is limited to specific projects and cannot run without a project", provName)
		}
		inProject := slices.Contains(prof.Projects, project.ID)
		inGroup := project.GroupID != "" && slices.Contains(prof.Groups, project.GroupID)
		if !inProject && !inGroup {
			return fmt.Sprintf("provider %s is not allowed for %s", provName, projName)
		}
	}
	return ""
}
