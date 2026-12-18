package guard

// memoryGuard tells the holder whose job grew most, once per episode, when
// memory is short (decision 0029 S2); nothing is stopped. It reads the
// signals and the growth after the freezes above.
func (t *tick) memoryGuard() {
	if !t.in.Can.Memory {
		return
	}
	sig := t.ask(Decision{Kind: ReadSignals}).Signals
	why := ""
	if sig.Provider != "" && sig.Headroom != nil && *sig.Headroom < sig.Reserve(t.in.Policy) {
		why = sig.MemoryWhy()
	} else if crit, w := sig.Critical(); crit { // V0.guard-agents-stall: the agents' stall too
		why = w
	}
	if why == "" {
		t.st.MemTold = false
		return
	}
	if t.st.MemTold {
		return
	}
	var ths []string
	for _, h := range t.in.Held {
		ths = append(ths, h.Owner)
	}
	grew := t.ask(Decision{Kind: ReadGrowth, Threads: ths}).Growth
	owner, most := "", uint64(0)
	for _, h := range t.in.Held {
		if g := grew[h.Owner]; !h.Priority && g >= MemoryNoticeMinGrowth && g > most {
			owner, most = h.Owner, g
		}
	}
	if owner == "" {
		return
	}
	t.st.MemTold = true
	// V0.guard-tidy: a thread the guard froze heard why in the pause notice;
	// this one says "nothing is stopped", so it would contradict it.
	if IsFrozen(t.st.Frozen, owner) {
		return
	}
	t.emit(Decision{Kind: NotifyMemory, Thread: owner, Why: why, Grew: most})
}
