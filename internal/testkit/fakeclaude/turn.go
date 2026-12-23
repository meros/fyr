package fakeclaude

import (
	"fmt"
	"strings"
)

// turn runs one scripted turn, picked by the first word of the message; it
// returns the messages it took in on the way.
func (f *fake) turn(text string) []queued {
	// drain a stale interrupt from an earlier turn
	select {
	case <-f.interrupt:
	default:
	}
	f.write(msg{"type": "system", "subtype": "init", "session_id": f.session, "model": f.model, "capabilities": capabilities(), "cwd": mustWd()})
	f.record("user", text)
	word := strings.Fields(text + " x")[0]
	switch word {
	case "launch":
		f.launch()
	case "recall":
		f.recall()
	case "ask":
		f.ask()
	case "approve":
		f.approve()
	case "fail":
		f.fail()
	case "hang":
		f.hang()
	case "pr":
		f.pr()
	case "sub":
		f.sub()
	case "saymerge":
		f.sayMerge()
	case "merge":
		f.merge(text)
	case "gate":
		f.gate()
	case "heavy":
		f.heavy()
	case "mcpstatus":
		f.mcpStatus()
	case "agentbg":
		f.agentBG(text)
	case "agentwork":
		f.agentWork()
	case "bg":
		f.bg()
	case "bgwait":
		f.bgWait(text)
	case "bgstuck", "bgmonitor", "bgremote", "bgnix":
		f.bgStuck(word)
	case "deaf":
		f.deafVerb(text)
	case "silent":
		f.silent()
	case "replied-silent":
		f.repliedSilent()
	case "refused":
		f.refused()
	case "tool":
		f.tool(text)
	case "subtool":
		f.subtool()
	case "slow":
		return f.slow(text)
	case "long":
		return f.long(text)
	case "hold", "stall":
		return f.hold(word)
	case "view":
		f.view(text)
	case "crash":
		f.crash()
	default:
		f.echo(text)
	}
	return nil
}

// num is the message's second word as a number, def without one.
func num(text string, def int) int {
	n := def
	if w := strings.Fields(text); len(w) > 1 {
		fmt.Sscan(w[1], &n)
	}
	return n
}

// tookIn replies with the texts of the messages a tool boundary took in.
func (f *fake) tookIn(took []queued) {
	var texts []string
	for _, q := range took {
		texts = append(texts, q.text)
	}
	f.assistant(msg{"type": "text", "text": "took in: " + strings.Join(texts, ", ")})
	f.result(false, "success", "done")
}
