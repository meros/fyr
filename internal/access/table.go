package access

// The table of commands. Keep it whole: TestEveryOwnerKindHasAClass
// (engine) and TestEveryFrontCommandHasAClass (front) fail on a
// command that is missing here, and on an entry that names nothing any more.
// A route's class is not here: it is written where the route is registered
// (Mux), and routes.golden lists them all.

// kinds are the commands an owner can send: core.Kinds that take ByOwner, and
// the front's own front.* commands.
var kinds = map[string]Class{
	// The owner's view of a thread (decision 0042 rule 2): read marks, a
	// snooze (its Rule is stored with the View), a pin.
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
	"thread.opened":          View, // V0.round-measure: the host writes it from the focus beat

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
	"thread.setView":          Write, // the agent's tools change with it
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
	"goal.dep":     Write,
	"goal.finish":  Write,
	"goal.link":    Write,
	"goal.notYet":  Write,
	"goal.points":  Write,
	"goal.reopen":  Write,
	"goal.rule":    Write,
	"goal.threads": Write,
	"goal.tick":    Write,
	"goal.update":  Write,

	"stack.create": Write,
	"stack.delete": Write,
	"stack.update": Write,

	"workspace.rollback": Write,
	"workspace.ship":     Write,
	"workspace.try":      Write,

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
	"provider.link":           Write,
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
	"host.wakeGoOn":           Write,
	"host.heavyQueue":         Write,
	"host.calmLine":           Write,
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
	"front.providerLink":       Write,
	"front.providerUnlink":     Write,
	"front.projectShared":      Write,
	"front.projectAdd":         Write,
	"front.threadHandover":     Write,
}
