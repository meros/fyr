package agycli

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/meros/fyr/internal/cli"
)

// defaultSubagentPoll is how often an agy session with at least one running
// subagent tails the parent and child transcript.jsonl files (V0.agy-subagents).
// Sessions without active subagents do not run this ticker.
const defaultSubagentPoll = 400 * time.Millisecond

type subLaunchMeta struct {
	role     string
	typeName string
	prompt   string
}

type acpSubagent struct {
	callID         string // invoke_subagent toolCallId; also Task.ID and Task.ToolUseID
	role           string // Role (or TypeName fallback) -> Task.Description
	typeName       string // TypeName
	prompt         string // Prompt
	convID         string // child conversationId once discovered
	transcriptPath string // child transcript.jsonl path
	running        bool
	activity       string // last emitted progress description
	lastTool       string // last tool name
	toolUses       int    // cumulative tool calls seen in child transcript
	tokens         int    // latest total tokens seen in child transcript
	childOffset    int64  // byte offset read so far in child transcript
	childStep      int    // monotonic counter for synthetic child toolCallIDs
	pendingCalls   []string
	spawnedChild   bool // child invoked its own subagent
	sentToParent   bool // child sent a message back to the parent
	reattached     bool // restored on ReattachSession; fast-forward existing steps without re-emitting msgs
}

type parentPendingCall struct {
	name string
	meta subLaunchMeta
}

type subBirth struct {
	convID    string
	logPath   string
	role      string
	typeName  string
	prompt    string
	completed bool
	summary   string
}

type listedSubagent struct {
	Role           string `json:"role"`
	Type           string `json:"type"`
	ConversationID string `json:"conversationId"`
	Transcript     string `json:"transcript"`
	State          string `json:"state"`
	StateDetail    string `json:"stateDetail"`
}

type transcriptStep struct {
	StepIndex       int                  `json:"step_index"`
	Source          string               `json:"source"`
	Type            string               `json:"type"`
	Status          string               `json:"status"`
	Error           string               `json:"error"`
	Content         string               `json:"content"`
	Thinking        string               `json:"thinking"`
	InputTokens     int                  `json:"input_tokens"`
	CacheReadTokens int                  `json:"cache_read_tokens"`
	OutputTokens    int                  `json:"output_tokens"`
	ToolCalls       []transcriptToolCall `json:"tool_calls"`
}

type transcriptToolCall struct {
	Name string         `json:"name"`
	Args map[string]any `json:"args"`
}

func extractSubLaunchMeta(args map[string]any) subLaunchMeta {
	str := func(keys ...string) string {
		for _, k := range keys {
			if v, ok := args[k].(string); ok && strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v)
			}
		}
		return ""
	}
	return subLaunchMeta{
		role:     str("Role", "description"),
		typeName: str("TypeName", "subagent_type"),
		prompt:   str("Prompt", "prompt"),
	}
}

func (c *acpSession) allBackgroundTasksLocked() []cli.Task {
	tasks := make([]cli.Task, 0, len(c.bgTools)+len(c.subagents))
	for _, bt := range c.bgTools {
		tasks = append(tasks, cli.Task{
			ID:          bt.id,
			ToolUseID:   bt.id,
			Type:        bt.taskType,
			Description: bt.desc,
			Background:  true,
			ToolUses:    -1,
			Tokens:      -1,
		})
	}
	for _, id := range c.subOrder {
		sub := c.subagents[id]
		if sub == nil || !sub.running {
			continue
		}
		tasks = append(tasks, cli.Task{
			ID:          sub.callID,
			ToolUseID:   sub.callID,
			Type:        "local_agent",
			Description: sub.role,
			Background:  true,
			ToolUses:    -1,
			Tokens:      -1,
		})
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return tasks
}

func (c *acpSession) hasRunningSubagentLocked() bool {
	for _, sub := range c.subagents {
		if sub.running {
			return true
		}
	}
	return false
}

func (c *acpSession) hasRunningSubagent() bool {
	c.mu.Lock()
	ok := c.hasRunningSubagentLocked()
	c.mu.Unlock()
	return ok
}

func (c *acpSession) restoreReattachedSubagents(tasks []cli.Task) {
	c.mu.Lock()
	started := false
	for _, k := range tasks {
		if k.ID == "" {
			continue
		}
		if k.Type != "local_agent" {
			// V0.agy-reattach-settle: keep pre-restart promoted background tools
			// in bgTools/emittedTools so their completion emits TaskEnded and
			// clears BackgroundTasks without duplicating tool_use.
			if _, exists := c.bgTools[k.ID]; !exists {
				taskType := k.Type
				if taskType == "" {
					taskType = "local_bash"
				}
				desc := k.Description
				if desc == "" {
					desc = "Bash"
				}
				bt := bgTool{id: k.ID, taskType: taskType, desc: desc}
				c.bgTools[k.ID] = bt
				c.emittedTools[k.ID] = true
				c.toolDescs[k.ID] = bt
			}
			continue
		}
		callID := k.ID
		if _, exists := c.subagents[callID]; exists {
			continue
		}
		desc := k.Description
		if desc == "" {
			desc = "Subagent"
		}
		sub := &acpSubagent{
			callID:     callID,
			role:       desc,
			running:    true,
			reattached: true,
		}
		c.subagents[callID] = sub
		c.subOrder = append(c.subOrder, callID)
		started = true
	}
	if started {
		c.ensureSubagentWatcherLocked()
	} else if c.appDataDir != "" && c.sessionID != "" && c.parentOffset == 0 {
		// No running subagents to recover from before the restart: start
		// tailing the parent transcript at EOF so pre-restart completed
		// subagents are never mistaken for newly launched ones.
		c.parentOffset = fileSizeOf(transcriptPathFor(c.appDataDir, c.sessionID))
		c.parentScanned = true
	}
	c.mu.Unlock()
	if started {
		c.wakeSubagentWatcher()
	}
}

func (c *acpSession) ensureSubagentWatcherLocked() {
	if c.subWatchDone != nil {
		return
	}
	c.subWatchDone = make(chan struct{})
	go c.subagentWatcher()
}

func (c *acpSession) wakeSubagentWatcher() {
	select {
	case c.subCh <- struct{}{}:
	default:
	}
}

func (c *acpSession) emitSubagent(evs ...cli.Event) bool {
	if len(evs) == 0 {
		return true
	}
	select {
	case c.out <- cli.Batch{Events: evs}:
		return true
	case <-c.readDone:
		return false
	}
}

func (c *acpSession) subagentWatcher() {
	defer close(c.subWatchDone)
	for {
		if !c.hasRunningSubagent() {
			select {
			case <-c.subCh:
				continue
			case <-c.readDone:
				return
			}
		}
		c.pollSubagents()
		if isClosed(c.readDone) {
			return
		}
		timer := time.NewTimer(c.subPollInterval)
		select {
		case <-timer.C:
		case <-c.subCh:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
		case <-c.readDone:
			if !timer.Stop() {
				select {
				case <-timer.C:
				default:
				}
			}
			return
		}
	}
}

// startSubagent records a newly launched agy background subagent as a running
// Fyr task and starts/wakes the transcript tailer. c.emitMu is held.
func (c *acpSession) startSubagent(callID, resultText string) {
	c.mu.Lock()
	meta := c.subMeta[callID]
	delete(c.subMeta, callID)
	desc := meta.role
	if desc == "" {
		desc = meta.typeName
	}
	if desc == "" {
		desc = c.toolDescs[callID].desc
	}
	if desc == "" {
		desc = "Subagent"
	}
	convID, logPath := parseInvokeSubagentResult(resultText)
	if convID != "" && logPath == "" && c.appDataDir != "" {
		logPath = transcriptPathFor(c.appDataDir, convID)
	}
	sub := &acpSubagent{
		callID:         callID,
		role:           desc,
		typeName:       meta.typeName,
		prompt:         meta.prompt,
		convID:         convID,
		transcriptPath: logPath,
		running:        true,
	}
	c.subagents[callID] = sub
	c.subOrder = append(c.subOrder, callID)
	if convID != "" {
		c.subByConv[convID] = sub
		c.seenConvIDs[convID] = true
	}
	allBG := c.allBackgroundTasksLocked()
	c.ensureSubagentWatcherLocked()
	c.mu.Unlock()

	c.emit(0, cli.TaskChanged{
		Phase: cli.TaskStarted,
		Task: cli.Task{
			ID:          callID,
			ToolUseID:   callID,
			Type:        "local_agent",
			Description: desc,
			Background:  true,
			ToolUses:    -1,
			Tokens:      -1,
		},
	})
	c.emitBackgroundChanged(allBG)
	c.wakeSubagentWatcher()
}

// handleManageSubagents updates tracked subagents from a completed
// manage_subagents call (kill, kill_all, or list). c.emitMu is held.
func (c *acpSession) handleManageSubagents(args map[string]any, resultText string) {
	action, _ := args["Action"].(string)
	switch strings.ToLower(strings.TrimSpace(action)) {
	case "kill":
		ids := stringSliceArg(args["ConversationIds"])
		if len(ids) == 0 {
			return
		}
		// Sync parent transcript first so recently launched subagents have their
		// conversationId bound before matching ConversationIds.
		c.pollSubagentsLocked(false)

		var stopped []*acpSubagent
		var allBG []cli.Task
		c.mu.Lock()
		for _, cid := range ids {
			if sub := c.subByConv[cid]; sub != nil && sub.running {
				sub.running = false
				stopped = append(stopped, sub)
			}
		}
		if len(stopped) > 0 {
			allBG = c.allBackgroundTasksLocked()
		}
		c.mu.Unlock()
		for _, sub := range stopped {
			c.emit(0, cli.TaskChanged{
				Phase: cli.TaskEnded,
				Task: cli.Task{
					ID:       sub.callID,
					Status:   "stopped",
					Summary:  "Killed",
					ToolUses: -1,
					Tokens:   -1,
				},
			})
		}
		if len(stopped) > 0 {
			c.emitBackgroundChanged(allBG)
		}
	case "kill_all":
		var stopped []*acpSubagent
		var allBG []cli.Task
		c.mu.Lock()
		for _, id := range c.subOrder {
			if sub := c.subagents[id]; sub != nil && sub.running {
				sub.running = false
				stopped = append(stopped, sub)
			}
		}
		if len(stopped) > 0 {
			allBG = c.allBackgroundTasksLocked()
		}
		c.mu.Unlock()
		for _, sub := range stopped {
			c.emit(0, cli.TaskChanged{
				Phase: cli.TaskEnded,
				Task: cli.Task{
					ID:       sub.callID,
					Status:   "stopped",
					Summary:  "Killed",
					ToolUses: -1,
					Tokens:   -1,
				},
			})
		}
		if len(stopped) > 0 {
			c.emitBackgroundChanged(allBG)
		}
	case "list":
		if items, ok := parseManageSubagentsList(resultText); ok {
			c.bindListedSubagents(items, false)
			c.pollSubagentsLocked(false)
			c.reconcileListedSubagents(items, false)
		} else {
			// agy 1.5.26 omits rawOutput on ACP manage_subagents; poll the parent
			// transcript right away to pick up its GENERIC result step.
			c.wakeSubagentWatcher()
		}
	}
}

// handleSendMessage re-opens a previously completed subagent when the parent
// messages it again via send_message. c.emitMu is held.
func (c *acpSession) handleSendMessage(args map[string]any) {
	recipient, _ := args["Recipient"].(string)
	recipient = strings.TrimSpace(recipient)
	if recipient == "" {
		return
	}
	c.mu.Lock()
	sub := c.subByConv[recipient]
	if sub == nil || sub.running {
		c.mu.Unlock()
		return
	}
	sub.running = true
	sub.sentToParent = false
	callID, desc := sub.callID, sub.role
	allBG := c.allBackgroundTasksLocked()
	c.ensureSubagentWatcherLocked()
	c.mu.Unlock()

	c.emit(0, cli.TaskChanged{
		Phase: cli.TaskStarted,
		Task: cli.Task{
			ID:          callID,
			ToolUseID:   callID,
			Type:        "local_agent",
			Description: desc,
			Background:  true,
			ToolUses:    -1,
			Tokens:      -1,
		},
	})
	c.emitBackgroundChanged(allBG)
	c.wakeSubagentWatcher()
}

func (c *acpSession) pollSubagents() {
	c.emitMu.Lock()
	defer c.emitMu.Unlock()
	if isClosed(c.readDone) {
		return
	}
	c.pollSubagentsLocked(true)
}

// pollSubagentsLocked scans parent and child transcripts and emits progress,
// subagent timeline messages, and completions. c.emitMu is held.
// When async is true (background watcher), emissions abort cleanly if readDone closes.
func (c *acpSession) pollSubagentsLocked(async bool) {
	emit := func(evs ...cli.Event) bool {
		if async {
			return c.emitSubagent(evs...)
		}
		if len(evs) > 0 {
			c.emit(0, evs...)
		}
		return true
	}

	c.mu.Lock()
	appDir := c.appDataDir
	sid := c.sessionID
	parentOff := c.parentOffset
	firstScan := !c.parentScanned
	reattach := c.reattachMode
	mcpNames := append([]string(nil), c.mcpNames...)
	c.mu.Unlock()

	completedByParent := map[string]string{}
	var listedBatches [][]listedSubagent

	// 1. Tail parent transcript to bind conversationIds, pick up manage_subagents
	// list snapshots, and detect [Message] sender=<childConvID> completions.
	if appDir != "" && sid != "" {
		parentPath := transcriptPathFor(appDir, sid)
		steps, nextOff := readTranscriptLines(parentPath, parentOff)
		if len(steps) > 0 || nextOff != parentOff {
			c.mu.Lock()
			c.parentOffset = nextOff
			c.parentScanned = true
			var births []subBirth
			birthByConv := map[string]int{}
			for _, st := range steps {
				switch {
				case st.Type == "PLANNER_RESPONSE" && st.Source == "MODEL":
					c.parentPending = c.parentPending[:0]
					for _, tc := range st.ToolCalls {
						var meta subLaunchMeta
						if tc.Name == "invoke_subagent" {
							meta = extractSubLaunchMeta(decodeTranscriptArgs(tc.Args))
						}
						c.parentPending = append(c.parentPending, parentPendingCall{name: tc.Name, meta: meta})
					}
				case st.Type == "GENERIC" && st.Source == "MODEL":
					var pcall parentPendingCall
					if len(c.parentPending) > 0 {
						pcall = c.parentPending[0]
						c.parentPending = c.parentPending[1:]
					}
					if convID, logPath := parseInvokeSubagentResult(st.Content); convID != "" {
						if logPath == "" {
							logPath = transcriptPathFor(appDir, convID)
						}
						b := subBirth{
							convID:   convID,
							logPath:  logPath,
							role:     pcall.meta.role,
							typeName: pcall.meta.typeName,
							prompt:   pcall.meta.prompt,
						}
						birthByConv[convID] = len(births)
						births = append(births, b)
					} else if items, ok := parseManageSubagentsList(st.Content); ok {
						listedBatches = append(listedBatches, items)
					}
				case st.Type == "SYSTEM_MESSAGE":
					if sender, body, ok := parseSubagentMessage(st.Content); ok && sender != "" {
						if idx, exists := birthByConv[sender]; exists {
							births[idx].completed = true
							births[idx].summary = body
						}
						completedByParent[sender] = body
					}
				}
			}
			c.bindBirthsLocked(births, firstScan && reattach)
			c.mu.Unlock()
		}
	}

	// Bind any conversationIds / initial stateDetail from manage_subagents list
	// snapshots before draining child transcripts; defer missing-agent
	// reconciliation until after child transcripts and parent completions run.
	for _, items := range listedBatches {
		c.bindListedSubagents(items, async)
	}

	// 2. Snapshot bound running subagents and tail their child transcripts.
	type childSnap struct {
		callID         string
		convID         string
		transcriptPath string
		offset         int64
		reattached     bool
	}
	c.mu.Lock()
	var snaps []childSnap
	for _, id := range c.subOrder {
		sub := c.subagents[id]
		if sub == nil || !sub.running || sub.transcriptPath == "" {
			continue
		}
		snaps = append(snaps, childSnap{
			callID:         sub.callID,
			convID:         sub.convID,
			transcriptPath: sub.transcriptPath,
			offset:         sub.childOffset,
			reattached:     sub.reattached,
		})
	}
	c.mu.Unlock()

	bgChanged := false

	for _, snap := range snaps {
		steps, nextOff := readTranscriptLines(snap.transcriptPath, snap.offset)
		var outMsgs []cli.Event
		var progressEv *cli.TaskChanged
		var endedEv *cli.TaskChanged

		c.mu.Lock()
		sub := c.subagents[snap.callID]
		if sub == nil || !sub.running {
			c.mu.Unlock()
			continue
		}
		sub.childOffset = nextOff
		fastForward := sub.reattached
		sub.reattached = false
		var progressDirty bool
		var childDone bool
		var childSummary string
		var childFailed string

		for _, st := range steps {
			switch {
			case st.Type == "PLANNER_RESPONSE" && st.Source == "MODEL":
				if tot := st.InputTokens + st.CacheReadTokens + st.OutputTokens; tot > 0 {
					sub.tokens = tot
				}
				if st.Status == "ERROR" {
					msg := firstNonEmptyLine(st.Error)
					if msg == "" {
						msg = firstNonEmptyLine(st.Content)
					}
					if msg == "" {
						msg = "Subagent error"
					}
					childFailed = msg
					continue
				}
				if len(st.ToolCalls) > 0 {
					var blocks []cli.Block
					if strings.TrimSpace(st.Content) != "" {
						blocks = append(blocks, cli.Text{Text: st.Content})
					}
					for _, tc := range st.ToolCalls {
						sub.childStep++
						subCallID := fmt.Sprintf("%s:sub:%d", sub.callID, sub.childStep)
						decoded := decodeTranscriptArgs(tc.Args)
						if tc.Name == "invoke_subagent" {
							sub.spawnedChild = true
						}
						if tc.Name == "send_message" {
							if rec, _ := decoded["Recipient"].(string); rec != "" && (sid == "" || rec == sid) {
								sub.sentToParent = true
							}
						}
						mappedName, mappedArgs := translateToolCall(tc.Name, decoded, mcpNames)
						blocks = append(blocks, cli.ToolCall{ID: subCallID, Name: mappedName, Input: mappedArgs})
						sub.pendingCalls = append(sub.pendingCalls, subCallID)
						sub.toolUses++
						sub.lastTool = mappedName
						if act := subagentToolActivity(mappedName, mappedArgs); act != "" {
							sub.activity = act
						}
					}
					if !fastForward {
						outMsgs = append(outMsgs, cli.Message{Role: cli.Assistant, Parent: sub.callID, Blocks: blocks})
					}
					progressDirty = true
				} else {
					if strings.TrimSpace(st.Content) != "" && !fastForward {
						outMsgs = append(outMsgs, cli.Message{Role: cli.Assistant, Parent: sub.callID, Blocks: []cli.Block{cli.Text{Text: st.Content}}})
					}
					if st.Status == "DONE" && (!sub.spawnedChild || sub.sentToParent) {
						childDone = true
						childSummary = firstNonEmptyLine(st.Content)
					} else if strings.TrimSpace(st.Thinking) != "" {
						sub.activity = "Thinking"
						progressDirty = true
					}
				}
			case st.Type == "GENERIC" && st.Source == "MODEL":
				if len(sub.pendingCalls) > 0 {
					subCallID := sub.pendingCalls[0]
					sub.pendingCalls = sub.pendingCalls[1:]
					if !fastForward {
						outMsgs = append(outMsgs, cli.Message{
							Role:   cli.User,
							Parent: sub.callID,
							Blocks: []cli.Block{cli.ToolResult{
								ToolUseID: subCallID,
								Text:      unwrapToolResult(st.Content),
								IsError:   st.Status == "ERROR",
							}},
						})
					}
					if len(sub.pendingCalls) == 0 {
						sub.activity = "Thinking"
						progressDirty = true
					}
				}
			}
		}

		// Determine if this subagent finished in this poll cycle.
		if body, ok := completedByParent[sub.convID]; ok {
			sub.running = false
			sum := firstNonEmptyLine(body)
			if sum == "" {
				sum = childSummary
			}
			endedEv = &cli.TaskChanged{
				Phase: cli.TaskEnded,
				Task: cli.Task{
					ID:       sub.callID,
					Status:   "completed",
					Summary:  sum,
					ToolUses: -1,
					Tokens:   -1,
				},
			}
			bgChanged = true
		} else if childFailed != "" {
			sub.running = false
			endedEv = &cli.TaskChanged{
				Phase: cli.TaskEnded,
				Task: cli.Task{
					ID:       sub.callID,
					Status:   "failed",
					Summary:  childFailed,
					ToolUses: -1,
					Tokens:   -1,
				},
			}
			bgChanged = true
		} else if childDone {
			sub.running = false
			endedEv = &cli.TaskChanged{
				Phase: cli.TaskEnded,
				Task: cli.Task{
					ID:       sub.callID,
					Status:   "completed",
					Summary:  childSummary,
					ToolUses: -1,
					Tokens:   -1,
				},
			}
			bgChanged = true
		} else if progressDirty {
			progressEv = &cli.TaskChanged{
				Phase: cli.TaskProgress,
				Task: cli.Task{
					ID:          sub.callID,
					ToolUseID:   sub.callID,
					Description: sub.activity,
					LastTool:    sub.lastTool,
					ToolUses:    sub.toolUses,
					Tokens:      sub.tokens,
				},
			}
		}
		c.mu.Unlock()

		for _, ev := range outMsgs {
			if !emit(ev) {
				return
			}
		}
		if progressEv != nil {
			if !emit(*progressEv) {
				return
			}
		}
		if endedEv != nil {
			if !emit(*endedEv) {
				return
			}
		}
	}

	// 3. Complete any running subagent that had a parent [Message] completion
	// even if its child transcript file was absent.
	var fallbackEnded []cli.TaskChanged
	c.mu.Lock()
	for _, id := range c.subOrder {
		sub := c.subagents[id]
		if sub == nil || !sub.running || sub.convID == "" {
			continue
		}
		if body, ok := completedByParent[sub.convID]; ok {
			sub.running = false
			fallbackEnded = append(fallbackEnded, cli.TaskChanged{
				Phase: cli.TaskEnded,
				Task: cli.Task{
					ID:       sub.callID,
					Status:   "completed",
					Summary:  firstNonEmptyLine(body),
					ToolUses: -1,
					Tokens:   -1,
				},
			})
			bgChanged = true
		}
	}
	var allBG []cli.Task
	if bgChanged {
		allBG = c.allBackgroundTasksLocked()
	}
	c.mu.Unlock()

	for _, ev := range fallbackEnded {
		if !emit(ev) {
			return
		}
	}
	if bgChanged {
		emit(cli.BackgroundTasks{Tasks: allBG})
	}
	if len(listedBatches) > 0 {
		c.reconcileListedSubagents(listedBatches[len(listedBatches)-1], async)
	}
}

// bindBirthsLocked matches newly discovered subagent births from the parent
// transcript to unbound acpSubagent records. c.mu is held.
func (c *acpSession) bindBirthsLocked(births []subBirth, preferUncompleted bool) {
	if len(births) == 0 {
		return
	}
	// Filter to births whose convID has not already been bound.
	var unseen []subBirth
	for _, b := range births {
		if b.convID == "" || c.seenConvIDs[b.convID] {
			continue
		}
		unseen = append(unseen, b)
	}
	if len(unseen) == 0 {
		return
	}
	used := make([]bool, len(unseen))

	matchBirth := func(sub *acpSubagent, onlyUncompleted, reverse bool) int {
		pick := func(pred func(subBirth) bool) int {
			if reverse {
				for i := len(unseen) - 1; i >= 0; i-- {
					if used[i] || (onlyUncompleted && unseen[i].completed) {
						continue
					}
					if pred(unseen[i]) {
						return i
					}
				}
				return -1
			}
			for i := range unseen {
				if used[i] || (onlyUncompleted && unseen[i].completed) {
					continue
				}
				if pred(unseen[i]) {
					return i
				}
			}
			return -1
		}
		if sub.role != "" && sub.prompt != "" {
			if idx := pick(func(b subBirth) bool { return b.role == sub.role && b.prompt == sub.prompt }); idx >= 0 {
				return idx
			}
		}
		if sub.role != "" {
			if idx := pick(func(b subBirth) bool { return b.role == sub.role }); idx >= 0 {
				return idx
			}
		}
		return pick(func(subBirth) bool { return true })
	}

	for _, id := range c.subOrder {
		sub := c.subagents[id]
		if sub == nil || sub.convID != "" {
			continue
		}
		idx := -1
		if preferUncompleted {
			idx = matchBirth(sub, true, false)
			if idx < 0 && sub.reattached {
				// Fallback for a subagent that completed during restart:
				// prefer the newest matching birth.
				idx = matchBirth(sub, false, true)
			}
		} else {
			idx = matchBirth(sub, false, false)
		}
		if idx < 0 {
			continue
		}
		used[idx] = true
		b := unseen[idx]
		sub.convID = b.convID
		if sub.transcriptPath == "" {
			sub.transcriptPath = b.logPath
		}
		c.subByConv[b.convID] = sub
		c.seenConvIDs[b.convID] = true
	}
}

func (c *acpSession) bindListedSubagents(items []listedSubagent, async bool) {
	emit := func(evs ...cli.Event) bool {
		if async {
			return c.emitSubagent(evs...)
		}
		if len(evs) > 0 {
			c.emit(0, evs...)
		}
		return true
	}
	var progress []cli.TaskChanged

	c.mu.Lock()
	for _, item := range items {
		if item.ConversationID == "" {
			continue
		}
		sub := c.subByConv[item.ConversationID]
		if sub == nil && !c.seenConvIDs[item.ConversationID] {
			// Bind to an unbound running subagent by role, else FIFO.
			for _, id := range c.subOrder {
				cand := c.subagents[id]
				if cand != nil && cand.convID == "" && cand.running && item.Role != "" && cand.role == item.Role {
					sub = cand
					break
				}
			}
			if sub == nil {
				for _, id := range c.subOrder {
					cand := c.subagents[id]
					if cand != nil && cand.convID == "" && cand.running {
						sub = cand
						break
					}
				}
			}
			if sub != nil {
				sub.convID = item.ConversationID
				c.subByConv[item.ConversationID] = sub
				c.seenConvIDs[item.ConversationID] = true
			}
		}
		if sub == nil {
			continue
		}
		if sub.transcriptPath == "" && item.Transcript != "" {
			sub.transcriptPath = fileURIToPath(item.Transcript)
		}
		if sub.transcriptPath == "" && c.appDataDir != "" {
			sub.transcriptPath = transcriptPathFor(c.appDataDir, item.ConversationID)
		}
		if sub.running && sub.activity == "" && item.StateDetail != "" {
			sub.activity = formatStateDetail(item.StateDetail)
			progress = append(progress, cli.TaskChanged{
				Phase: cli.TaskProgress,
				Task: cli.Task{
					ID:          sub.callID,
					ToolUseID:   sub.callID,
					Description: sub.activity,
					ToolUses:    -1,
					Tokens:      -1,
				},
			})
		}
	}
	c.mu.Unlock()

	for _, ev := range progress {
		if !emit(ev) {
			return
		}
	}
}

// reconcileListedSubagents marks any bound running subagent absent from agy's
// active subagent list as completed. c.emitMu is held.
func (c *acpSession) reconcileListedSubagents(items []listedSubagent, async bool) {
	emit := func(evs ...cli.Event) bool {
		if async {
			return c.emitSubagent(evs...)
		}
		if len(evs) > 0 {
			c.emit(0, evs...)
		}
		return true
	}
	activeByConv := make(map[string]bool, len(items))
	for _, item := range items {
		if item.ConversationID != "" {
			activeByConv[item.ConversationID] = true
		}
	}
	var ended []cli.TaskChanged
	var allBG []cli.Task
	c.mu.Lock()
	for _, id := range c.subOrder {
		sub := c.subagents[id]
		if sub == nil || !sub.running || sub.convID == "" {
			continue
		}
		if !activeByConv[sub.convID] {
			sub.running = false
			ended = append(ended, cli.TaskChanged{
				Phase: cli.TaskEnded,
				Task: cli.Task{
					ID:       sub.callID,
					Status:   "completed",
					ToolUses: -1,
					Tokens:   -1,
				},
			})
		}
	}
	if len(ended) > 0 {
		allBG = c.allBackgroundTasksLocked()
	}
	c.mu.Unlock()

	for _, ev := range ended {
		if !emit(ev) {
			return
		}
	}
	if len(ended) > 0 {
		emit(cli.BackgroundTasks{Tasks: allBG})
	}
}

func transcriptPathFor(appDataDir, convID string) string {
	if appDataDir == "" || convID == "" || strings.ContainsAny(convID, "/\\*?[") {
		return ""
	}
	return filepath.Join(appDataDir, "brain", convID, ".system_generated", "logs", "transcript.jsonl")
}

func fileSizeOf(path string) int64 {
	if path == "" {
		return 0
	}
	if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
		return st.Size()
	}
	return 0
}

// readTranscriptLines reads complete newline-terminated JSONL steps from path
// starting at offset. An incomplete trailing line (no '\n' yet) is left unread
// so the next poll picks it up once the writer finishes flushing.
func readTranscriptLines(path string, offset int64) ([]transcriptStep, int64) {
	if path == "" {
		return nil, offset
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, offset
	}
	defer f.Close()
	if offset > 0 {
		if _, err := f.Seek(offset, io.SeekStart); err != nil {
			return nil, offset
		}
	}
	r := bufio.NewReaderSize(f, 64*1024)
	var out []transcriptStep
	cur := offset
	for {
		line, err := r.ReadBytes('\n')
		if err != nil {
			if errors.Is(err, io.EOF) {
				// Leave any partial line without trailing '\n' for the next poll.
				break
			}
			break
		}
		cur += int64(len(line))
		trimmed := strings.TrimSpace(string(line))
		if trimmed == "" {
			continue
		}
		var st transcriptStep
		if json.Unmarshal([]byte(trimmed), &st) == nil {
			out = append(out, st)
		}
	}
	return out, cur
}

// parseInvokeSubagentResult extracts conversationId and logAbsoluteUri from
// agy's invoke_subagent result text (either ACP output or transcript GENERIC).
func parseInvokeSubagentResult(text string) (convID, logPath string) {
	if text == "" {
		return "", ""
	}
	search := text
	if idx := strings.Index(search, "Created the following subagent:"); idx >= 0 {
		search = search[idx:]
	}
	brace := strings.IndexByte(search, '{')
	if brace < 0 {
		return "", ""
	}
	var obj struct {
		ConversationID string `json:"conversationId"`
		LogAbsoluteURI string `json:"logAbsoluteUri"`
	}
	if err := json.NewDecoder(strings.NewReader(search[brace:])).Decode(&obj); err != nil {
		return "", ""
	}
	if obj.ConversationID == "" {
		return "", ""
	}
	return obj.ConversationID, fileURIToPath(obj.LogAbsoluteURI)
}

// parseManageSubagentsList extracts the active subagent list from agy's
// manage_subagents {Action: "list"} result text.
func parseManageSubagentsList(text string) ([]listedSubagent, bool) {
	if text == "" {
		return nil, false
	}
	if strings.Contains(text, "0 active subagent") || strings.Contains(text, "No active subagents") {
		return []listedSubagent{}, true
	}
	idx := strings.Index(text, "active subagent(s):")
	if idx < 0 {
		return nil, false
	}
	rest := text[idx:]
	bracket := strings.IndexByte(rest, '[')
	if bracket < 0 {
		return nil, false
	}
	var items []listedSubagent
	if err := json.NewDecoder(strings.NewReader(rest[bracket:])).Decode(&items); err != nil {
		return nil, false
	}
	return items, true
}

// parseSubagentMessage parses an agy parent SYSTEM_MESSAGE carrying a subagent
// message: `[Message] timestamp=... sender=<convID> priority=... content=<text>`.
func parseSubagentMessage(content string) (sender, body string, ok bool) {
	idx := strings.Index(content, "[Message] ")
	if idx < 0 {
		return "", "", false
	}
	rest := content[idx+len("[Message] "):]
	sIdx := strings.Index(rest, "sender=")
	if sIdx < 0 {
		return "", "", false
	}
	afterSender := rest[sIdx+len("sender="):]
	end := strings.IndexAny(afterSender, " \t\r\n")
	if end <= 0 {
		return "", "", false
	}
	sender = afterSender[:end]
	tail := afterSender[end:]
	if cIdx := strings.Index(tail, "content="); cIdx >= 0 {
		body = tail[cIdx+len("content="):]
		if closeTag := strings.Index(body, "</SYSTEM_MESSAGE>"); closeTag >= 0 {
			body = body[:closeTag]
		}
		body = strings.TrimSpace(body)
	}
	return sender, body, true
}

// decodeTranscriptArgs unwraps JSON-encoded string values that agy writes
// inside transcript.jsonl tool_calls[].args (e.g. `"\"foo\""` -> `"foo"`,
// `"true"` -> `true`).
func decodeTranscriptArgs(raw map[string]any) map[string]any {
	if len(raw) == 0 {
		return map[string]any{}
	}
	out := make(map[string]any, len(raw))
	for k, v := range raw {
		if s, ok := v.(string); ok {
			var decoded any
			if json.Unmarshal([]byte(s), &decoded) == nil {
				out[k] = decoded
				continue
			}
		}
		out[k] = v
	}
	return out
}

func fileURIToPath(uri string) string {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return ""
	}
	if !strings.HasPrefix(uri, "file://") {
		return uri
	}
	u, err := url.Parse(uri)
	if err != nil || u.Path == "" {
		return strings.TrimPrefix(uri, "file://")
	}
	return u.Path
}

func formatStateDetail(detail string) string {
	detail = strings.TrimSpace(detail)
	if detail == "" {
		return ""
	}
	return strings.ToUpper(detail[:1]) + detail[1:]
}

func subagentToolActivity(name string, args map[string]any) string {
	str := func(k string) string { s, _ := args[k].(string); return strings.TrimSpace(s) }
	if d := str("description"); d != "" && (name == "Bash" || name == "Agent" || name == "Task") {
		return firstNonEmptyLine(d)
	}
	base := func(p string) string {
		if p == "" {
			return ""
		}
		return filepath.Base(p)
	}
	switch name {
	case "Bash":
		if cmd := firstNonEmptyLine(str("command")); cmd != "" {
			return "Running " + cmd
		}
		return "Running command"
	case "Read":
		if f := base(str("file_path")); f != "" {
			return "Reading " + f
		}
		return "Reading file"
	case "Edit":
		if f := base(str("file_path")); f != "" {
			return "Editing " + f
		}
		return "Editing file"
	case "Write":
		if f := base(str("file_path")); f != "" {
			return "Writing " + f
		}
		return "Writing file"
	case "Grep":
		if pat := firstNonEmptyLine(str("pattern")); pat != "" {
			return "Searching for " + pat
		}
		return "Searching"
	case "Glob":
		if pat := firstNonEmptyLine(str("pattern")); pat != "" {
			return "Listing " + pat
		}
		return "Listing files"
	case "WebSearch":
		if q := firstNonEmptyLine(str("query")); q != "" {
			return "Searching the web for " + q
		}
		return "Searching the web"
	case "WebFetch":
		u := str("url")
		if i := strings.Index(u, "://"); i >= 0 {
			u = u[i+3:]
		}
		if i := strings.Index(u, "/"); i >= 0 {
			u = u[:i]
		}
		if u != "" {
			return "Reading " + u
		}
		return "Fetching URL"
	case "Agent", "Task":
		if p := firstNonEmptyLine(str("prompt")); p != "" {
			return p
		}
		return "Starting a subagent"
	case "send_message":
		return "Reporting back"
	}
	return name
}

func stringSliceArg(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok && strings.TrimSpace(s) != "" {
				out = append(out, strings.TrimSpace(s))
			}
		}
		return out
	}
	return nil
}
