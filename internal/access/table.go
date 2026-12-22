package access

// The table. Keep it whole: TestEveryOwnerKindHasAClass (core/hostkinds),
// TestEveryHostRouteHasAClass (server) and TestEveryFrontRouteHasAClass
// (front) fail on a command or a route that is missing here, and on an entry
// that names nothing any more.

// kinds are the commands an owner can send: core.Kinds that take ByOwner, and
// the front's own front.* commands.
var kinds = map[string]Class{
	// The owner's view of a thread (decision 0042 rule 2): read marks, a
	// snooze (its Rule is stored with the View, V0.185), a pin.
	"thread.markSeen":        View,
	"thread.markUnseen":      View,
	"thread.changesSeen":     View,
	"thread.fileViewed":      View,
	"thread.snooze":          View,
	"thread.snoozeWhenDone":  View,
	"thread.snoozeUntilWait": View,
	"thread.unsnooze":        View,
	"thread.pin":             View,
	"thread.unpin":           View,

	// What the agent, the thread or another device notices.
	"thread.create":           Write,
	"thread.send":             Write,
	"thread.answer":           Write,
	"thread.interrupt":        Write,
	"thread.cancelAsk":        Write,
	"thread.cancelMessage":    Write,
	"thread.cancelWait":       Write,
	"thread.cancelWake":       Write,
	"thread.wakeOnQuota":      Write,
	"thread.retry":            Write,
	"thread.restart":          Write,
	"thread.rename":           Write,
	"thread.regenerateTitle":  Write, // runs a model
	"thread.setModel":         Write,
	"thread.setProject":       Write,
	"thread.setView":          Write, // the agent's tools change with it (V0.37)
	"thread.settle":           Write,
	"thread.settleWhenDone":   Write, // arms a Rule that settles the thread later
	"thread.settleWhenMerged": Write,
	"thread.unsettle":         Write,
	"thread.hold":             Write,
	"thread.resume":           Write,
	"thread.archive":          Write,
	"thread.unarchive":        Write,
	"thread.shelve":           Write,
	"thread.unshelve":         Write,
	"thread.dismiss":          Write,
	"thread.dismissPR":        Write,
	"thread.noGoalOffer":      Write,
	"thread.handover":         Write,
	"thread.handedOver":       Write,
	"threads.handover":        Write,
	"record":                  Write,

	"action.run":     Write,
	"action.stop":    Write,
	"action.dismiss": Write,
	"pr.merge":       Write,
	"pr.rerunFailed": Write,

	"change.done":    Write,
	"change.end":     Write,
	"change.park":    Write,
	"change.unpark":  Write,
	"change.refresh": Write, // reads GitHub now, on the owner's API budget

	"goal.create":  Write,
	"goal.delete":  Write,
	"goal.finish":  Write,
	"goal.link":    Write,
	"goal.notYet":  Write,
	"goal.points":  Write,
	"goal.reopen":  Write,
	"goal.rule":    Write,
	"goal.threads": Write,
	"goal.tick":    Write,
	"goal.update":  Write,

	"project.archive":           Write,
	"project.create":            Write,
	"project.delete":            Write,
	"project.learn":             Write,
	"project.link":              Write,
	"project.playbookRun":       Write,
	"project.ruleSuggest":       Write,
	"project.setupRun":          Write,
	"project.shared":            Write,
	"project.sharedGroup":       Write,
	"project.sharedImage":       Write,
	"project.sharedPlaybook":    Write,
	"project.unarchive":         Write,
	"project.update":            Write,
	"projectGroup.setProviders": Write,

	"provider.create":         Write,
	"provider.delete":         Write,
	"provider.import":         Write,
	"provider.login":          Write,
	"provider.loginCancel":    Write,
	"provider.loginCode":      Write,
	"provider.mcpAdd":         Write,
	"provider.mcpList":        Read, // lists what the provider has; changes nothing
	"provider.mcpLogin":       Write,
	"provider.mcpLoginCancel": Write,
	"provider.mcpLoginCode":   Write,
	"provider.mcpLogout":      Write,
	"provider.mcpRemove":      Write,
	"provider.refreshModels":  Write,
	"provider.setKey":         Write,
	"provider.update":         Write,

	// The order and the marks of hosts are how the owner sees them, on every
	// front: view. The heavy-job queue's order decides which thread runs:
	// write.
	"host.hostMarks":          View,
	"host.hostOrder":          View,
	"host.slotOrder":          Write,
	"host.autoDeploy":         Write,
	"host.autoMerge":          Write,
	"host.deployNow":          Write,
	"host.updateNow":          Write,
	"host.freezeAll":          Write,
	"host.heavyQueue":         Write,
	"host.heavyRemove":        Write,
	"host.invariantDismiss":   Write,
	"host.invariantFix":       Write,
	"host.jobReset":           Write,
	"host.leftoverEnd":        Write,
	"host.leftoverKeep":       Write,
	"host.projectGroupsSet":   Write,
	"host.rerunClasses":       Write,
	"host.servicePatterns":    Write,
	"host.setupFix":           Write,
	"host.setupRun":           Write,
	"host.systemAgents":       Write,
	"host.tempRemove":         Write,
	"host.undeclaredSettings": Write,

	// The front's own commands (POST /api/front/command).
	"front.projectOrder":       View,
	"front.hostOrder":          View,
	"front.hostMark":           View,
	"front.hostId":             Trust, // trusts another install under a host's name
	"front.projectGroupSave":   Write,
	"front.projectGroupDelete": Write,
	"front.projectLink":        Write,
	"front.projectUnlink":      Write,
	"front.projectShared":      Write,
	"front.projectAdd":         Write,
	"front.threadHandover":     Write,
}

// hostRoutes are the host's routes (Server.routes), as the front reaches
// them over the pipe or the link.
var hostRoutes = map[string]Class{
	"GET /api/state":                         Read,
	"GET /api/stream":                        Read,
	"GET /api/threads/{id}":                  Read,
	"GET /api/threads/{id}/events":           Read,
	"GET /api/threads/{id}/events/{seq}":     Read,
	"GET /api/threads/{id}/changes":          Read,
	"POST /api/threads/{id}/files/stat":      Read, // a stat of paths a message names
	"GET /api/threads/{id}/files":            Read,
	"GET /api/threads/{id}/ports":            Read,
	"POST /api/threads/{id}/forward/{port}":  Write, // a dev server can change anything (0042 Amendment 1 (4))
	"GET /api/threads/{id}/pr":               Read,
	"GET /api/threads/{id}/handover":         Read,
	"POST /api/threads/{id}/handover/export": Write,
	"POST /api/threads/handover/import":      Write,
	"GET /api/threads/{id}/commands":         Read,
	"POST /api/threads/{id}/focus":           View,
	"GET /api/commands":                      Read,
	"POST /api/command":                      ByKind,
	// V0.root-run: asks the root helper for a challenge over a Run as root
	// card's script. It runs nothing and changes no record; the press that
	// carries the passkey's answer is the write (access.RootProof).
	"POST /api/threads/{id}/root/begin": View,
	// V0.root-any-host: an offered key approves nothing until root's password
	// adds it here, so a locked phone may send its own; the prompt for that
	// password shows on this host's screen, so asking for it is a write.
	"GET /api/root":                    Read,
	"POST /api/root/offer":             View,
	"POST /api/root/ask":               Write,
	"POST /api/root/forget":            Write, // V0.root-run: the front, at a client's sign-out
	"GET /api/quota":                   Read,
	"GET /api/usage":                   Read,
	"GET /api/usage/overhead":          Read,
	"GET /api/usage/quota":             Read,
	"GET /api/load":                    Read,
	"GET /api/threads/{id}/load":       Read,
	"POST /api/board/visit":            View,
	"POST /api/search":                 Write, // runs a model
	"GET /api/autoMerge":               Read,
	"GET /api/systemAgents":            Read,
	"GET /api/autoDeploy":              Read,
	"GET /api/setup":                   Read,
	"GET /api/updates":                 Read,
	"GET /api/updates/{build}/{name}":  Read,
	"GET /api/profiles":                Read,
	"GET /api/providers":               Read,
	"GET /api/providers/found":         Read,
	"GET /api/projects/{id}/icon":      Read,
	"POST /api/projects/{id}/icon":     Write,
	"POST /api/attachments":            Write,
	"GET /api/attachments/{id}":        Read,
	"GET /api/previews/{id}":           Read,
	"GET /api/previews/{id}/{path...}": Read,
	"GET /api/fs/list":                 Read,
	"GET /api/fs/recent":               Read,
	"GET /api/fs/repos":                Read,
	"POST /api/fs/mkdir":               Write,
	"/mcp":                             Write, // the agents' endpoint; never a client's
}

// frontRoutes are the front's browser routes (Front.RoutePatterns).
var frontRoutes = map[string]Class{
	"GET /api/front/stream":    Read,
	"GET /api/front/state":     Read,
	"POST /api/front/command":  ByKind,
	"POST /api/front/presence": View,
	"POST /api/front/forward":  Write, // 0042 Amendment 1 (4)
	"GET /forward/open":        Write,
	"/api/h/{id}/{rest...}":    ByHost,

	// This device's push subscription and what it is told (rule 2).
	"GET /api/front/push/key":          Read,
	"POST /api/front/push/subscribe":   View,
	"POST /api/front/push/unsubscribe": View,
	"POST /api/front/push/status":      Read,
	"POST /api/front/push/hidden":      View,
	"POST /api/front/push/prefs":       View,
	"POST /api/front/push/test":        View, // goes to the device that asked

	// Settings → Sign-in and Hosts: who is trusted (rule 5). All trust but
	// their state reads; a read-only client may still sign itself out (the
	// front lets that one revoke through).
	"GET /api/front/auth/state":          Read,
	"POST /api/front/auth/approve":       Trust,
	"POST /api/front/auth/deny":          Trust,
	"POST /api/front/auth/revoke":        Trust,
	"POST /api/front/auth/allow":         Trust,
	"POST /api/front/auth/add":           Trust,
	"POST /api/front/auth/mode":          Trust,
	"POST /api/front/auth/readonly":      Trust, // its own switch too (rule 5)
	"POST /api/front/auth/unlock-setup":  Trust, // lets a read-only client set up its unlock
	"POST /api/front/auth/unlock-remove": Trust,
	"GET /api/front/peer/state":          Read,
	"POST /api/front/peer/invite":        Trust,
	"POST /api/front/peer/remove":        Trust,
	"POST /api/front/peer/ignore":        Trust,
	"POST /api/front/peer/join":          Trust,

	// V0.passkey-unlock: this client's own passkey ceremonies. They change only
	// its own record, and each checks what it needs itself: setting up the
	// unlock needs a full client's allow, the unlock a passkey.
	"POST /api/front/auth/passkey/challenge": View,
	"POST /api/front/auth/passkey/enrol":     View,
	"POST /api/front/auth/unlock":            View,
	"POST /api/front/auth/confirm":           View, // V0.passkey-step-up: a full client confirms with its passkey
	"POST /api/front/auth/lock":              View,

	// V0.root-key: this client makes or forgets its own Run as root key. The
	// key approves nothing until the owner adds it at the machine with root's
	// password, and forgetting one only takes trust away.
	"POST /api/front/root/key/challenge": View,
	"POST /api/front/root/key":           View,
	"POST /api/front/root/key/forget":    View,
	// V0.root-any-host: sends this client's own key to a host, where it waits;
	// ask also shows the password prompt on that host's screen.
	"POST /api/front/root/key/offer": View,
	"POST /api/front/root/key/ask":   Write,

	"/api/":                Read, // answers that it is not a host's route
	"/mcp":                 Read, // not found: agents talk to their host
	"GET /.well-known/fyr": Read,
	"/":                    Read, // the web client's files
}
