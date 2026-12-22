package server

import (
	"testing"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/git"
	"github.com/meros/fyr/internal/github"
	"github.com/meros/fyr/internal/hostfs"
	"github.com/meros/fyr/internal/hostload"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/setup"
	"github.com/meros/fyr/internal/store"
	"github.com/meros/fyr/internal/testkit/dtofixture"
	"github.com/meros/fyr/internal/usage"
)

// fixture writes the fixture of one endpoint whose handler writes a T.
func fixture[T any](t *testing.T, name string) {
	t.Helper()
	var zero T
	dtofixture.Write(t, name, dtofixture.Full[T](), zero)
}

// V0.dto-contract-fixtures: every host endpoint the web client reads writes a
// fixture of the Go type its handler sends, every field filled and zero; the
// web tests (test/contract-dto*.ts) check their types and functions against
// them. A Go change to one of these types fails here until its fixture is
// committed; the web typecheck then fails where the client reads a key the
// host no longer sends.
func TestDTOContractFixtures(t *testing.T) {
	t.Parallel()
	fixture[engine.AutoDeploySetting](t, "autoDeploy")
	fixture[[]engine.AutoMergeRepo](t, "autoMerge")
	fixture[engine.SystemAgentsView](t, "systemAgents")
	fixture[setup.Report](t, "setup")
	fixture[UpdatesView](t, "updates")
	fixture[[]provider.DTO](t, "providers")
	fixture[[]provider.Found](t, "providersFound")
	fixture[[]provider.Profile](t, "profiles")
	fixture[[]quota.Status](t, "quota")
	fixture[[]hostload.Load](t, "load")
	fixture[ThreadLoad](t, "threadLoad")
	fixture[github.Detail](t, "prDetail")
	fixture[agent.Plan](t, "handoverPlan")
	fixture[ThreadCommandsReply](t, "commands") // the folder's reply is the same without from
	fixture[hostfs.Listing](t, "fsList")
	fixture[DirsReply](t, "fsDirs")
	fixture[SearchReply](t, "search")
	fixture[FilesStatReply](t, "filesStat")
	fixture[git.Changes](t, "changes")
	fixture[git.Patch](t, "filePatch")
	fixture[usage.View](t, "usage")
	fixture[store.OverheadSum](t, "usageOverhead")
	fixture[usage.QuotaView](t, "usageQuota")
	// The state and the records it and the stream carry: GET /api/state, a
	// thread and a project (also the stream's thread and project frames), and
	// an event's envelope (its data is the event type's own JSON).
	fixture[api.State[api.Thread, api.Project, provider.Profile]](t, "state")
	fixture[api.Thread](t, "thread")
	fixture[api.Project](t, "project")
	fixture[store.Event](t, "event")
}
