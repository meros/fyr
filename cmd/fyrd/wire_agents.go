package main

import (
	"context"
	"github.com/meros/fyr/internal/cli/adapters"
	"github.com/meros/fyr/internal/cli/claudecli"
	"github.com/meros/fyr/internal/tokens"
	"log"
	"net/http"
	"path/filepath"
	"time"

	"github.com/meros/fyr/internal/agent"
	"github.com/meros/fyr/internal/api"
	"github.com/meros/fyr/internal/engine"
	"github.com/meros/fyr/internal/mcp"
	"github.com/meros/fyr/internal/proc"
	"github.com/meros/fyr/internal/projicon"
	"github.com/meros/fyr/internal/provider"
	"github.com/meros/fyr/internal/quota"
	"github.com/meros/fyr/internal/usage"
)

// wireQuota reads the quota profiles of the registry and makes the quota
// service. quotaList is the profiles it reads quota for.
func wireQuota(b hostBase) (quotas *quota.Service, quotaList func() []quota.Profile) {
	// provider quota, read with the logins on this host.
	quotaList = b.reg.QuotaProfiles
	quotas = quota.New(nil, home())
	quotas.Client = &http.Client{Timeout: quotaHTTPTimeout}
	quotas.Logf = log.Printf
	quotas.Credentials = claudecli.Credentials // the file, or macOS's Keychain
	quotas.Readers = adapters.QuotaReaders()   // the kinds a CLI reads itself (agy's /usage)
	// the read runs at background weight in the agents' slice.
	if wrap := b.tree.BackgroundWrap("quota"); wrap != nil {
		quotas.Place = func(ctx context.Context) context.Context { return proc.WithWrap(ctx, wrap) }
	}
	// the data and the rate-limit wait survive a restart, so frequent deploys never mean frequent reads.
	quotas.StatePath = filepath.Join(b.data, "quota-state.json")
	quotas.OnUpdate = b.eng.SyncQuotaResets
	quotas.SetProfiles(quotaList())
	b.reg.OnChange = func() { quotas.SetProfiles(quotaList()) }
	return quotas, quotaList
}

// wireUsage makes the token meter on the host's store (decision 0041) and records each quota update into it.
func wireUsage(b hostBase, quotas *quota.Service, accountOf accountFunc) *usage.Meter {
	m := usage.New(b.h.st, BuildID(), nil)
	if err := m.Load(); err != nil {
		log.Printf("usage: load: %v", err)
	}
	// The engine keeps each thread's total for its DTO; the meter tells it
	// after each report, before the agent reports the run's end.
	put := func(thread string) {
		if c, ok := m.ThreadTotal(thread); ok {
			b.eng.SetThreadUsage(thread, apiUsage(c))
		}
	}
	for _, t := range m.Threads() {
		put(t)
	}
	m.OnRecord = put
	if quotas != nil {
		prev := quotas.OnUpdate
		quotas.OnUpdate = func(sts []quota.Status) {
			if prev != nil {
				prev(sts)
			}
			m.RecordQuotaSamples(sts, accountOf)
		}
		m.RecordQuotaSamples(quotas.Snapshot(), accountOf)
	}
	return m
}

// accountFunc names a provider profile's account and how it is billed.
type accountFunc func(profile string) (account, billing string)

// accountsOf names a provider's account for the usage ledger: its quota
// identity, hashed (quota.AccountID), and how it is billed (provider.BillingOf).
func accountsOf(h *host, quotaList func() []quota.Profile) accountFunc {
	return func(profile string) (account, billing string) {
		for _, q := range quotaList() {
			if q.ID != profile {
				continue
			}
			id := q.Identity
			if id == "" {
				id = quota.Identity(quota.Resolve(q, home()))
			}
			account = quota.AccountID(id)
			break
		}
		if p, ok := h.profile(profile); ok {
			billing = provider.BillingOf(p.Auth, p.Endpoint)
		}
		return account, billing
	}
}

// wireAgents makes the agent manager and the MCP server.
func wireAgents(b hostBase, quotas *quota.Service, meter *usage.Meter, accountOf accountFunc) (mgr *agent.Manager, mcpSrv *mcp.Server) {
	place := engine.WorkPlace(b.tree.WorkPlace()) // a project's code runs in the agents' slice
	mcpSrv = mcp.New(func(tok string) (string, bool) { return mgr.ThreadForToken(tok) })
	b.eng.Tools(mcpSrv)
	mgr = agent.New(b.eng, agent.Config{
		Profile:  b.h.profileOrDefault,
		IdleStop: time.Duration(b.cfg.IdleStopMinutes) * time.Minute, MCPURL: "http://" + b.ln.Addr().String() + "/mcp",
		LogDir: filepath.Join(b.data, "logs"), RunDir: filepath.Join(b.data, "run"), Attachments: b.att.Get, OnRateLimit: quotas.Observe, OnCommands: b.eng.SetCommands, HandoverDir: filepath.Join(b.data, "handover"),
		Cgroups: b.tree, Runner: b.rn.client(),
		// the system agents run on this host, on the owner's setting.
		HostName: b.hostName, ProfileExists: func(id string) bool { _, ok := b.h.profile(id); return ok }, SystemAgents: b.eng.SystemAgents,
		// project/thread/owner context for auto-judging tool approvals.
		ApprovalContext: b.eng.ApprovalContext,
		ThreadSource:    b.eng.ThreadSource,
		ProjectPrompt:   b.eng.ProjectPrompt,
		// load the folder's allowed direnv
		FolderEnv: func(dir string) (set, unset []string) {
			return engine.FolderVars(place.In(context.Background()), dir)
		},
		// a process from an older build that has not read
		// this build's tools ends at its next idle point.
		Tools: mcpSrv.Hash, ToolsCurrent: mcpSrv.Current, Build: BuildID(),
		Meter: meter, Account: accountOf,
	})
	b.eng.AgentDeps = engine.AgentDeps{
		Agents: mgr,
		Place:  place,
		AgentInspect: func() map[string]engine.AgentState {
			raw := mgr.Inspect()
			out := make(map[string]engine.AgentState, len(raw))
			for id, s := range raw {
				out[id] = engine.AgentState{Live: s.Live, Starting: s.Starting, TurnLive: s.TurnLive, Asks: s.Asks, Outbox: s.Outbox, BG: s.BG, LastOut: s.LastOut, OpenTools: s.OpenTools, Judging: s.Judging, Answered: s.Answered}
			}
			return out
		},
		Titler:           mgr.Title,
		Searcher:         mgr.SearchThreads,
		Providers:        b.h.reg, // #48: provider commands go down the engine's path
		AttachmentExists: func(id string) bool { _, err := b.att.Get(id); return err == nil },
		ProfileExists:    func(id string) bool { _, ok := b.h.profile(id); return ok },
		ProfileList:      b.h.profiles,
		HandoverIn:       mgr.HandoverIn,
		AccountOf:        func(id string) string { a, _ := accountOf(id); return a },
		SystemAgentResolve: func(job string) (string, string, error) { // Settings shows what each job runs
			a, err := mgr.SystemAgent(job)
			return a.Profile.ID, a.Model, err
		},
		SystemAgentProviders: func() []engine.SystemProvider {
			var out []engine.SystemProvider
			for _, p := range b.h.profiles() {
				out = append(out, engine.SystemProvider{ID: p.ID, Name: p.Name, Models: p.Models, Haiku: mgr.HaikuModel(p), Unavailable: p.Unavailable})
			}
			return out
		},
		QuotaReset:    quotas.ResetOf,
		QuotaSnapshot: quotas.Snapshot,
	}
	return mgr, mcpSrv
}

// wireProjects sets up project icons and setup runs, and adopts the runner's
// processes. The delayed setup runs start in wireBackground, which has ctx.
func wireProjects(b hostBase, mgr *agent.Manager) {
	// project setup. The icons live with the host's data; a new
	// project with a folder gets a setup run, and each project from before
	// gets one once, a minute after start and 30 s apart. The run's provider
	// and model are the owner's System agents setting (SystemAgentResolve).
	b.eng.Icons = &projicon.Store{Dir: filepath.Join(b.data, "project-icons")}
	b.eng.AutoSetup = b.cfg.SetupRuns != "off"
	if b.rn != nil {
		mgr.Adopt(b.rn.procs) // before anything sends to a thread
	}
}

// apiUsage is a thread's total as its DTO carries it.
func apiUsage(c tokens.Count) api.Usage {
	return api.Usage{Input: c.Input, Output: c.Output, CacheRead: c.CacheRead, CacheWrite5m: c.CacheWrite5m,
		CacheWrite1h: c.CacheWrite1h, Thinking: c.Thinking, Total: usage.Total(c)}
}
