package app

import (
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/views"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
	"ofam.dev/ochazuke/widgets/modal"
	"ofam.dev/ochazuke/widgets/picker"
	"ofam.dev/ochazuke/widgets/toast"
	"ofam.dev/ochazuke/widgets/tree"
)

const (
	taskNoteComposerModalID = "task.note.composer"
	threadNoteIDPrefix      = "note:"
	threadLockedMessage     = "thread is append-only · press r to reply"
)

var agentStatusCycleOrder = []string{
	data.AgentStatusNone,
	data.AgentStatusQueued,
	data.AgentStatusWorking,
	data.AgentStatusNeedsYou,
	data.AgentStatusDone,
}

func (a *App) showNoteIndicatorsEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetTasksShowNoteIndicators, true)
}

func (a *App) inlineNoteThreadsEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetTasksInlineNoteThreads, true)
}

func (a *App) lockThreadEditsEnabled() bool {
	return a != nil && a.cfg != nil && a.cfg.Settings != nil && a.cfg.Settings.Bool(SetTasksLockThreadEdits, false)
}

func (a *App) autoInjectProjectContextEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetContextAutoInject, true)
}

func (a *App) outlineGutterEnabled() bool {
	return a == nil || a.cfg == nil || a.cfg.Settings == nil || a.cfg.Settings.Bool(SetOutlineGutter, true)
}

// enrichTaskTreeNode adds note-thread facts and metadata indicators to a task
// tree.Node during tree construction.
func (a *App) enrichTaskTreeNode(rec data.Record, nd *tree.Node, threads map[string][]data.Record) {
	if nd == nil || rec.Kind != data.KindTask {
		return
	}
	notes := threads[rec.ID]
	unreadAgentNotes := 0
	totalAttachments := 0
	if v, ok := rec.Value("attachments"); ok {
		totalAttachments += len(data.DecodeAttachments(v))
	}
	for _, n := range notes {
		if strings.TrimSpace(n.Text("authorKind")) == "agent" && strings.TrimSpace(n.Text("readAt")) == "" {
			unreadAgentNotes++
		}
		if v, ok := n.Value("attachments"); ok {
			totalAttachments += len(data.DecodeAttachments(v))
		}
	}

	threadExpanded := a.inlineNoteThreadsEnabled() && a.trees != nil && a.trees.expandedThreads[rec.ID]

	if nd.Facts == nil {
		nd.Facts = map[string]any{}
	}
	nd.Facts["noteCount"] = len(notes)
	nd.Facts["hasNotes"] = len(notes) > 0
	nd.Facts["hasUnreadAgentNotes"] = unreadAgentNotes > 0
	nd.Facts["unreadAgentNotes"] = unreadAgentNotes
	nd.Facts["threadExpanded"] = threadExpanded
	nd.Facts["hasAttachments"] = totalAttachments > 0

	if a.outlineGutterEnabled() && nd.Gutter == "" && unreadAgentNotes > 0 {
		nd.Gutter = "•"
		nd.GutterTone = "icon.unread"
	}
	a.applyWorkMark(rec, nd, a.workMarkLaneStates())
	a.applyWorkExtras(rec, nd)

	if a.showNoteIndicatorsEnabled() {
		if len(notes) > 0 {
			if unreadAgentNotes > 0 {
				nd.Meta = append(nd.Meta, ui.TreeMeta{
					Text: fmt.Sprintf("● 💬 %d", len(notes)),
					Tone: "warning",
				})
			} else {
				nd.Meta = append(nd.Meta, ui.TreeMeta{
					Text: fmt.Sprintf("💬 %d", len(notes)),
					Tone: "muted",
				})
			}
		}
		if totalAttachments > 0 {
			nd.Meta = append(nd.Meta, ui.TreeMeta{
				Text: fmt.Sprintf("📎 %d", totalAttachments),
				Tone: "info",
			})
		}
	}
}

// attachTaskThreadNodes prepends inline note child nodes onto every expanded
// task in nodes after views.TreeFromNodes finishes converting subtasks, so both
// inline note threads and child subtasks coexist cleanly.
func (a *App) attachTaskThreadNodes(nodes []tree.Node, threads map[string][]data.Record) {
	if !a.inlineNoteThreadsEnabled() || a.trees == nil || len(a.trees.expandedThreads) == 0 {
		return
	}
	var walk func(ns []tree.Node)
	walk = func(ns []tree.Node) {
		for i := range ns {
			walk(ns[i].Children)
			if !a.trees.expandedThreads[ns[i].ID] {
				continue
			}
			if drawer := a.taskDrawerRows(ns[i].ID, a.threadNoteNodes(ns[i].ID, threads[ns[i].ID])); len(drawer) > 0 {
				ns[i].Children = append(drawer, ns[i].Children...)
			}
		}
	}
	walk(nodes)
}

// threadNoteNodes are a task's inline note rows.
func (a *App) threadNoteNodes(taskID string, notes []data.Record) []tree.Node {
	noteNodes := make([]tree.Node, 0, len(notes))
	for _, note := range notes {
		noteRef := note.Ref()
		authorKind := strings.TrimSpace(note.Text("authorKind"))
		if authorKind == "" {
			authorKind = "owner"
		}
		icon := "●"
		iconTone := "info"
		gutterTone := "muted"
		switch authorKind {
		case "agent":
			icon = "◆"
			iconTone = "accent"
			gutterTone = "accent"
		case "system":
			icon = "·"
			iconTone = "muted"
		}
		var badges []ui.Badge
		if authorKind == "agent" && strings.TrimSpace(note.Text("readAt")) == "" {
			badges = append(badges, ui.Badge{Text: "● new", Tone: "warning"})
		}
		if v, ok := note.Value("attachments"); ok {
			if atts := data.DecodeAttachments(v); len(atts) > 0 {
				badges = append(badges, ui.Badge{Text: fmt.Sprintf("📎 %d", len(atts)), Tone: "info"})
			}
		}
		var meta []ui.TreeMeta
		if !note.CreatedAt.IsZero() {
			meta = append(meta, ui.TreeMeta{Text: formatRelativeTimeShort(note.CreatedAt, a.now()), Tone: "muted"})
		}
		noteNodes = append(noteNodes, tree.Node{
			ID:         threadNoteIDPrefix + note.ID,
			Scope:      data.KindNote,
			Ref:        &noteRef,
			Gutter:     "│",
			GutterTone: gutterTone,
			Icon:       icon,
			IconTone:   iconTone,
			Label:      formatThreadNoteLabel(note),
			Badges:     badges,
			Meta:       meta,
			Facts: map[string]any{
				"isThreadNote": true,
				"parentTaskID": taskID,
				"authorKind":   authorKind,
			},
		})
	}
	return noteNodes
}

func formatRelativeTimeShort(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := now.Sub(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}

func formatThreadNoteLabel(note data.Record) string {
	authorKind := strings.TrimSpace(note.Text("authorKind"))
	if authorKind == "" {
		authorKind = "owner"
	}
	authorLabel := strings.TrimSpace(note.Text("authorLabel"))
	tag := authorKind
	if authorLabel != "" && !strings.EqualFold(authorLabel, authorKind) {
		tag = authorKind + ":" + authorLabel
	}

	summary := ""
	if body := strings.TrimSpace(note.Text("body")); body != "" {
		for _, ln := range strings.Split(body, "\n") {
			if s := strings.TrimSpace(ln); s != "" {
				summary = s
				break
			}
		}
	}
	if summary == "" {
		summary = strings.TrimSpace(note.Text("title"))
	}
	if summary == "" {
		summary = "(empty note)"
	}
	return fmt.Sprintf("[%s] %s", tag, clip(summary, 72))
}

func isThreadNoteRow(row tree.VisibleRow) bool {
	if row.Node.Facts != nil {
		if isNote, ok := row.Node.Facts["isThreadNote"].(bool); ok && isNote {
			return true
		}
	}
	return strings.HasPrefix(row.ID, threadNoteIDPrefix)
}

func threadNoteParentTaskID(row tree.VisibleRow) string {
	if row.Node.Facts != nil {
		if pid, ok := row.Node.Facts["parentTaskID"].(string); ok && pid != "" {
			return pid
		}
	}
	return row.ParentID
}

func (a *App) isTaskThreadLocked(taskID string) bool {
	if a.lockThreadEditsEnabled() {
		return true
	}
	if taskID == "" || a.Store == nil {
		return false
	}
	if rec, err := a.Store.Get(core.Ref{Kind: data.KindTask, ID: taskID}); err == nil && rec != nil {
		return rec.Bool("threadLocked")
	}
	return false
}

func (a *App) refuseLockedThreadEdit() {
	a.say("%s", threadLockedMessage)
	a.pushToast(threadLockedMessage, toast.Warn)
}

func hasNonNoteSubtasks(nd tree.Node) bool {
	for _, ch := range nd.Children {
		if ch.Facts != nil {
			if isNote, ok := ch.Facts["isThreadNote"].(bool); (ok && isNote) || ch.Facts["workExtra"] == true {
				continue
			}
		}
		if !strings.HasPrefix(ch.ID, threadNoteIDPrefix) {
			return true
		}
	}
	return false
}

func (a *App) toggleTaskThread(tm *tree.Model, treeID string, isWork bool, taskID string) bool {
	if !a.inlineNoteThreadsEnabled() {
		a.say("inline note threads are disabled (tasks.inlineNoteThreads=false)")
		return false
	}
	if a.trees == nil || taskID == "" {
		return false
	}
	if a.trees.expandedThreads == nil {
		a.trees.expandedThreads = map[string]bool{}
	}
	notes, err := a.Store.TaskNotes(taskID)
	if err != nil {
		a.fail("task notes", err)
		return false
	}
	currentlyExpanded := a.trees.expandedThreads[taskID]
	if !currentlyExpanded && a.taskDrawerEmpty(taskID, len(notes)) {
		a.say("no notes on %s · press r to reply", a.title(core.Ref{Kind: data.KindTask, ID: taskID}))
		return false
	}

	if currentlyExpanded {
		delete(a.trees.expandedThreads, taskID)
		if tm != nil {
			if row, ok := tm.Focused(); ok && isTaskDrawerRow(row) && threadNoteParentTaskID(row) == taskID {
				tm.SelectedID = taskID
			}
			a.syncTreeModel(tm, data.KindTask, treeID)
			if isWork {
				a.syncIndexTreeToTable(treeID, data.KindTask, tm)
			}
		}
		a.say("collapsed note thread for %s", a.title(core.Ref{Kind: data.KindTask, ID: taskID}))
		return true
	}

	a.trees.expandedThreads[taskID] = true
	if a.trees.folded[data.KindTask] != nil {
		delete(a.trees.folded[data.KindTask], taskID)
	}
	if tm != nil {
		delete(tm.Folded, taskID)
	}
	marked, _ := a.Store.MarkTaskNotesRead(taskID, a.now(), User)
	if tm != nil {
		a.syncTreeModel(tm, data.KindTask, treeID)
		a.saveTreeFolded(data.KindTask, treeID, tm)
		if isWork {
			a.syncIndexTreeToTable(treeID, data.KindTask, tm)
		}
	}
	if marked > 0 {
		a.say("expanded %d note(s) · marked %d agent note(s) read", len(notes), marked)
	} else {
		a.say("expanded %d note(s)", len(notes))
	}
	return true
}

// handleLeafTaskFoldThread lets z a / z o / z c toggle inline note threads on
// leaf tasks that have notes and no subtasks.
func (a *App) handleLeafTaskFoldThread(tm *tree.Model, treeID string, isWork bool, cmdID string) bool {
	if tm == nil || !a.inlineNoteThreadsEnabled() {
		return false
	}
	row, ok := focusedRecordRow(tm)
	if !ok || row.Draft || row.ID == "" || isTaskDrawerRow(row) {
		return false
	}
	if row.Node.Facts == nil {
		return false
	}
	if !taskDrawerHasRows(row.Node) || hasNonNoteSubtasks(row.Node) {
		return false
	}
	expanded := a.trees != nil && a.trees.expandedThreads[row.ID]
	switch cmdID {
	case tree.CmdFoldToggle:
		return a.toggleTaskThread(tm, treeID, isWork, row.ID)
	case tree.CmdFoldOpen:
		if !expanded {
			return a.toggleTaskThread(tm, treeID, isWork, row.ID)
		}
	case tree.CmdFoldClose:
		if expanded {
			return a.toggleTaskThread(tm, treeID, isWork, row.ID)
		}
	}
	return false
}

// focusedTaskAndNote resolves the focused task ID (and optional inline/focused
// note ID) from a ref the command names (a key row's {ref: $facts.pageRef},
// when no target is given), any active task tree (including workTable,
// outlineTree, and projectOutlineTree) or the subject ref.
func (a *App) focusedTaskAndNote(s core.State, c core.Command) (taskID, noteID string, ok bool) {
	if ref, named := a.noteAboutRef(c); named && c.Target == nil {
		if tid, nid, found := a.taskOfRecord(ref); found {
			return tid, nid, true
		}
	}
	if tm, kind, treeID, _, active := a.activeTree(s); active && kind == data.KindTask {
		a.syncTreeModel(tm, kind, treeID)
		if row, has := tm.Focused(); has && !row.Draft && row.ID != "" {
			if tid, nid, found := taskOfTreeRow(row); found {
				return tid, nid, true
			}
		}
	}
	ref, hasSub := a.subject(s, c)
	if !hasSub || ref.ID == "" {
		return "", "", false
	}
	return a.taskOfRecord(ref)
}

// taskOfRecord is the task a record answers as: a task itself; one rule for
// every other record: its task reference, else its about task.
func (a *App) taskOfRecord(ref core.Ref) (taskID, noteID string, ok bool) {
	if ref.ID == "" {
		return "", "", false
	}
	if ref.Kind == data.KindTask {
		return ref.ID, "", true
	}
	if rec, err := a.Store.Get(ref); err == nil && rec != nil {
		if tRef, hasTask := rec.RefField("task"); hasTask && tRef.Kind == data.KindTask && tRef.ID != "" {
			return tRef.ID, ref.ID, true
		}
	}
	if rels, err := a.Store.RelatedRecords(ref, data.RelAbout, data.Outgoing); err == nil {
		for _, rel := range rels {
			if rel.Kind == data.KindTask && rel.ID != "" {
				return rel.ID, ref.ID, true
			}
		}
	}
	return "", "", false
}

// resolveFocusedTaskID resolves the focused task ID from an active tree (mapping
// inline thread note nodes back to their parent task) or from the subject ref.
func (a *App) resolveFocusedTaskID(s core.State, c core.Command) (string, bool) {
	taskID, _, ok := a.focusedTaskAndNote(s, c)
	return taskID, ok
}

// --- Verb handlers --------------------------------------------------------------

// taskAgentToggle flips agent pickup on the selected tasks (the marks and
// visual range, read in the verb's selection shape: roots by default), else
// the focused task. Over several tasks it queues them all when any is not
// queued (as the items its group makes: one item for all the roots and
// their subtrees by default), else removes them all, so one press never
// leaves them mixed.
func (a *App) taskAgentToggle(s core.State, c core.Command) core.StepResult {
	taskIDs := a.selectedTaskIDs(s, c)
	if len(taskIDs) == 0 {
		a.say("no task selected")
		return core.Next(s)
	}
	nextForAgent, err := a.anyTaskOffAgentQueue(taskIDs)
	if err != nil {
		a.fail("agent toggle", err)
		return core.Next(s)
	}
	var title string
	var changed int
	if nextForAgent {
		title, changed = a.queueTasksForAgent(queueSubmission{roots: taskIDs, group: a.queueGroup(c)})
	} else {
		title, changed = a.setTasksAgentFlag(taskIDs, false, data.AgentStatusNone, "agent toggle")
	}
	if changed == 0 {
		return core.Next(s)
	}
	a.invalidateQueueViews()
	if nextForAgent {
		msg := fmt.Sprintf("Queued %s for agent pickup", title)
		a.say("%s", msg)
		a.pushToast(msg, toast.Ok)
	} else {
		msg := fmt.Sprintf("Removed %s from agent queue", title)
		a.say("%s", msg)
		a.pushToast(msg, toast.Info)
	}
	return core.Next(s)
}

// anyTaskOffAgentQueue reports whether any of taskIDs is not queued for
// agent pickup.
func (a *App) anyTaskOffAgentQueue(taskIDs []string) (bool, error) {
	for _, id := range taskIDs {
		rec, err := a.Store.Get(core.Ref{Kind: data.KindTask, ID: id})
		if err != nil {
			return false, err
		}
		cur := strings.TrimSpace(rec.Text("agentStatus"))
		if !rec.Bool("forAgent") && (cur == "" || cur == data.AgentStatusNone) {
			return true, nil
		}
	}
	return false, nil
}

// queueTasksForAgent flags sub for agent pickup as the items its group
// makes and returns a label for the status line (the one item's title with
// its "+N", else a count) and how many items were queued.
func (a *App) queueTasksForAgent(sub queueSubmission) (string, int) {
	var title string
	changed := 0
	group := data.NormalizeQueueGroup(sub.group)
	for _, roots := range data.QueueItemRoots(sub.roots, group) {
		rec, err := a.Store.QueueItem(data.QueueItemRequest{
			Lead:       roots[0],
			LeadFields: map[string]any{"forAgent": true, "agentStatus": data.AgentStatusQueued, "agentDispatchedAt": nil, "agentDispatchedPane": nil},
			With:       roots[1:],
			Subtree:    group == data.QueueGroupOne || group == data.QueueGroupEach,
			Summary:    "agent flag task:" + roots[0] + ": " + data.AgentStatusQueued,
		}, User)
		if err != nil {
			a.fail("agent toggle", err)
			continue
		}
		changed++
		title = fmt.Sprintf("%q", a.queueItemLabel(*rec))
	}
	if changed > 1 {
		title = fmt.Sprintf("%d items", changed)
	}
	return title, changed
}

// setTasksAgentFlag sets forAgent and status on each of taskIDs and returns
// a label for the status line (the one task's quoted title, else a count)
// and how many changed.
func (a *App) setTasksAgentFlag(taskIDs []string, forAgent bool, status, what string) (string, int) {
	var title string
	changed := 0
	for _, id := range taskIDs {
		updated, err := a.Store.SetTaskAgentFlag(core.Ref{Kind: data.KindTask, ID: id}, forAgent, status, "", User)
		if err != nil {
			a.fail(what, err)
			continue
		}
		changed++
		title = fmt.Sprintf("%q", views.Title(a.schema(data.KindTask), updated))
	}
	if changed > 1 {
		title = fmt.Sprintf("%d tasks", changed)
	}
	return title, changed
}

// taskAgentStatus sets (or, with no status arg, cycles) the agent status of
// the selected tasks, else the focused task. Cycling over several tasks
// moves them all to the status after the first one's, so they end alike.
func (a *App) taskAgentStatus(s core.State, c core.Command) core.StepResult {
	taskIDs := a.selectedTaskIDs(s, c)
	if len(taskIDs) == 0 {
		a.say("no task selected")
		return core.Next(s)
	}
	nextStatus := strings.TrimSpace(c.Arg("status"))
	if nextStatus == "" {
		rec, err := a.Store.Get(core.Ref{Kind: data.KindTask, ID: taskIDs[0]})
		if err != nil || rec == nil {
			a.fail("agent status", err)
			return core.Next(s)
		}
		cur := strings.TrimSpace(rec.Text("agentStatus"))
		if cur == "" {
			if rec.Bool("forAgent") {
				cur = data.AgentStatusQueued
			} else {
				cur = data.AgentStatusNone
			}
		}
		idx := slices.Index(agentStatusCycleOrder, cur)
		nextStatus = agentStatusCycleOrder[(idx+1)%len(agentStatusCycleOrder)]
	}
	forAgent := nextStatus != data.AgentStatusNone
	title, changed := a.setTasksAgentFlag(taskIDs, forAgent, nextStatus, "agent status")
	if changed == 0 {
		return core.Next(s)
	}
	msg := fmt.Sprintf("%s · agentStatus -> %s", title, nextStatus)
	a.say("%s", msg)
	a.pushToast(msg, toast.Ok)
	return core.Next(s)
}

func (a *App) taskThreadToggle(s core.State, c core.Command) core.StepResult {
	if !a.inlineNoteThreadsEnabled() {
		a.say("inline note threads are disabled (tasks.inlineNoteThreads=false)")
		return core.Next(s)
	}
	tm, kind, treeID, isWork, ok := a.activeTree(s)
	if !ok || kind != data.KindTask {
		a.say("focus a task tree to toggle note threads")
		return core.Next(s)
	}
	a.syncTreeModel(tm, kind, treeID)
	row, has := focusedRecordRow(tm)
	if !has || row.Draft || row.ID == "" {
		a.say("no task selected")
		return core.Next(s)
	}
	taskID := row.ID
	if isTaskDrawerRow(row) {
		taskID = threadNoteParentTaskID(row)
	}
	a.toggleTaskThread(tm, treeID, isWork, taskID)
	return core.Next(s)
}

func (a *App) taskNoteReply(s core.State, c core.Command) core.StepResult {
	taskID, ok := a.resolveFocusedTaskID(s, c)
	if !ok {
		a.say("no task selected to reply to")
		return core.Next(s)
	}
	taskRef := core.Ref{Kind: data.KindTask, ID: taskID}
	taskRec, err := a.Store.Get(taskRef)
	if err != nil {
		a.fail("task note reply", err)
		return core.Next(s)
	}
	taskTitle := views.Title(a.schema(data.KindTask), *taskRec)
	cwd := a.defaultDirForTask(taskRef)
	if cwd == "" {
		if wd, wdErr := os.Getwd(); wdErr == nil {
			cwd = wd
		}
	}

	cm := newRichComposerModal(a, richComposerSpec{
		ID:                taskNoteComposerModalID,
		Scope:             "composer",
		Title:             "Note Reply · " + taskTitle,
		Subtitle:          fmt.Sprintf("Task %s · append-only thread", taskID),
		InputTitle:        "Note",
		Placeholder:       "Write note reply… (@file, @ctx, @agent, $skill, /cmd · ctrl+v/f attach · ctrl+s save)",
		Cwd:               cwd,
		DraftKey:          "task.note:" + taskID,
		ShowDeliveryModes: false,
		ContextTaskID:     taskID,
		OnSubmit: func(text string, attachments []data.Attachment, _ ComposerMode) (tea.Cmd, error) {
			body := text
			if strings.TrimSpace(body) == "" && len(attachments) > 0 {
				body = "Attached " + attachments[0].Label
			}
			note, err := a.Store.AppendTaskNote(data.AppendTaskNoteInput{
				TaskID:      taskID,
				Body:        body,
				AuthorKind:  "owner",
				AuthorLabel: "owner",
				Attachments: attachments,
			}, User)
			if err != nil {
				return nil, err
			}
			if about, ok := a.noteAboutRef(c); ok {
				if _, _, err := a.Store.Relate(data.RelateInput{From: note.Ref(), Kind: data.RelAbout, To: about}, User); err != nil {
					a.fail("relate note about "+data.RefText(about), err)
				}
			}
			a.openTaskThread(taskID)
			a.afterModal(func(st core.State) core.State {
				if tm, kind, treeID, isWork, active := a.activeTree(st); active && kind == data.KindTask {
					delete(tm.Folded, taskID)
					a.syncTreeModel(tm, kind, treeID)
					a.saveTreeFolded(kind, treeID, tm)
					if isWork {
						a.syncIndexTreeToTable(treeID, kind, tm)
					}
				}
				msg := fmt.Sprintf("Added note to %q", taskTitle)
				a.say("%s", msg)
				a.pushToast(msg, toast.Ok)
				return a.sendNoteToAgent(st, taskID, note.ID, body, a.noteSendMode(c))
			})
			return nil, nil
		},
	})

	a.say("reply to %s · ctrl+s appends note · ctrl+v/f attach · @file @ctx @agent $skill /cmd", taskTitle)
	return core.Next(a.pushModal(s, cm))
}

// openTaskThread unfolds taskID's row and, with inline note threads on,
// opens its thread, so a new note shows where it was written.
func (a *App) openTaskThread(taskID string) {
	if a.trees == nil {
		return
	}
	if a.trees.expandedThreads == nil {
		a.trees.expandedThreads = map[string]bool{}
	}
	if a.inlineNoteThreadsEnabled() {
		a.trees.expandedThreads[taskID] = true
	}
	if a.trees.folded[data.KindTask] != nil {
		delete(a.trees.folded[data.KindTask], taskID)
	}
}

// noteAboutRef reads the optional ref param of task.note.reply.
func (a *App) noteAboutRef(c core.Command) (core.Ref, bool) {
	raw, ok := c.Args["ref"]
	if !ok || raw == nil {
		return core.Ref{}, false
	}
	if ref, ok := data.AsRef(raw); ok {
		return ref, true
	}
	if kind, id, ok := strings.Cut(strings.TrimSpace(data.Text(raw)), ":"); ok && kind != "" && id != "" {
		return core.Ref{Kind: kind, ID: id}, true
	}
	return core.Ref{}, false
}

// noteSendMode is the send param, else the notes.sendToAgent setting.
func (a *App) noteSendMode(c core.Command) string {
	mode := strings.TrimSpace(c.Arg("send"))
	if mode == "" && a.cfg != nil && a.cfg.Settings != nil {
		mode = a.cfg.Settings.String(SetNotesSendToAgent, "live")
	}
	switch mode {
	case "off", "pick":
		return mode
	}
	return "live"
}

// sendNoteToAgent delivers a saved note through the Threads page's path
// (deliverThread): off only saves; live sends when the thread's pane is a
// live agent; pick always opens the target picker. A saved note is never lost.
func (a *App) sendNoteToAgent(s core.State, taskID, noteID, text, mode string) core.State {
	if mode == "off" {
		return s
	}
	if mode == "pick" {
		th, ok, err := a.Store.AgentThreadByID(taskID)
		if err != nil || !ok {
			a.fail("send note to agent", err)
			return s
		}
		return a.openThreadTargetPicker(s, th.WithoutMessage(noteID), text, fmt.Sprintf("Send %q to", th.Title))
	}
	if _, _, live := a.liveThreadPane(taskID); !live {
		a.say("note saved · no live agent on this thread to send it to")
		return s
	}
	return a.sendThreadMessage(s, taskID, noteID, text)
}

func (a *App) sendTaskQueueDispatch(items []data.AgentQueueItem, pane data.Record) {
	a.finishTaskQueueDispatch(items, pane, false)
}

func (a *App) finishTaskQueueDispatch(items []data.AgentQueueItem, pane data.Record, promptDelivered bool) {
	if !promptDelivered {
		prompt := a.composeQueuePrompt("", data.FormatAgentQueuePrompt(items, ""))
		a.deliverDispatchedPrompt(pane, prompt)
	}
	if a.Store != nil && len(items) > 0 {
		ids := make([]string, 0, len(items))
		for _, it := range items {
			if it.Task.ID != "" {
				ids = append(ids, it.Task.ID)
			}
		}
		_, _ = a.Store.MarkTasksDispatched(ids, pane.ID, a.now(), User)
	}
	paneTitle := views.Title(a.schema(data.KindPane), pane)
	msg := fmt.Sprintf("Dispatched %d queued task(s) to %s", len(items), paneTitle)
	a.say("%s", msg)
	a.pushToast(msg, toast.Ok)
}

func (a *App) handleTaskQueueNoTarget(s core.State, explicitPane, projectID, taskID string, items []data.AgentQueueItem, errMsg string) core.State {
	if strings.TrimSpace(explicitPane) != "" || len(a.liveAgentPanes()) > 0 {
		a.say("%s", errMsg)
		a.pushToast(errMsg, toast.Warn)
		return s
	}
	if projectID == "" && len(items) > 0 {
		projectID = a.Store.RootTaskID(items[0].Task.ID)
	}
	if taskID == "" && len(items) > 0 {
		taskID = items[0].Task.ID
	}
	title := fmt.Sprintf("Dispatch %d queued task(s) to", len(items))
	if len(items) == 1 {
		title = fmt.Sprintf("Dispatch %q to", views.Title(a.schema(data.KindTask), items[0].Task))
	}
	return a.openDispatchTargetPicker(s, dispatchTargetRequest{
		Title: title, ProjectID: projectID, TaskID: taskID,
		Defaults: data.DispatchTargetSpec{NewAgent: true, IncludeProjectContext: a.autoInjectProjectContextEnabled()},
		BuildPrompt: func(_ data.DispatchTargetSpec, _ data.Record) (string, bool) {
			return a.composeQueuePrompt("", data.FormatAgentQueuePrompt(items, "")), true
		},
		OnTarget: func(_ data.DispatchTargetSpec, pane data.Record, promptDelivered bool) {
			a.finishTaskQueueDispatch(items, pane, promptDelivered)
		},
	})
}

func (a *App) taskQueueDispatch(s core.State, c core.Command) core.StepResult {
	var (
		focusedTaskID string
		ancestors     []string
		rootProjectID string
	)
	inProjectOutline := a.inProjectOutlineTree(&s)
	activeProjectID := ""
	if inProjectOutline {
		activeProjectID = a.activeProjectOutlineID(s)
	}
	if taskID, ok := a.resolveFocusedTaskID(s, c); ok {
		focusedTaskID = taskID
		if nodes, err := a.recordTreeNodes(data.KindTask); err == nil {
			if _, anc, found := findTreeSubtreeWithAncestors(nodes, taskID); found {
				ancestors = anc
				if len(anc) > 0 {
					rootProjectID = anc[len(anc)-1]
				}
			}
		}
		if len(ancestors) == 0 {
			ancestors = []string{taskID}
		}
	}
	if activeProjectID != "" && !slices.Contains(ancestors, activeProjectID) {
		ancestors = append(ancestors, activeProjectID)
	}

	includeProj := a.autoInjectProjectContextEnabled()
	var items []data.AgentQueueItem
	var err error
	if inProjectOutline && activeProjectID != "" {
		items, err = a.Store.QueryAgentQueue(data.AgentQueueFilter{
			ProjectID:             activeProjectID,
			Status:                data.AgentStatusQueued,
			IncludeSubtree:        true,
			IncludeNotes:          true,
			IncludeContext:        true,
			IncludeProjectContext: &includeProj,
			ContextSet:            a.promptContextSet(),
		})
		if err != nil {
			a.fail("dispatch agent queue", err)
			return core.Next(s)
		}
	} else {
		if focusedTaskID != "" {
			items, err = a.Store.QueryAgentQueue(data.AgentQueueFilter{
				ProjectID:             focusedTaskID,
				Status:                data.AgentStatusQueued,
				IncludeSubtree:        true,
				IncludeNotes:          true,
				IncludeContext:        true,
				IncludeProjectContext: &includeProj,
				ContextSet:            a.promptContextSet(),
			})
			if err != nil {
				a.fail("dispatch agent queue", err)
				return core.Next(s)
			}
		}
		if len(items) == 0 && rootProjectID != "" && rootProjectID != focusedTaskID {
			items, err = a.Store.QueryAgentQueue(data.AgentQueueFilter{
				ProjectID:             rootProjectID,
				Status:                data.AgentStatusQueued,
				IncludeSubtree:        true,
				IncludeNotes:          true,
				IncludeContext:        true,
				IncludeProjectContext: &includeProj,
				ContextSet:            a.promptContextSet(),
			})
			if err != nil {
				a.fail("dispatch agent queue", err)
				return core.Next(s)
			}
		}
		if len(items) == 0 {
			items, err = a.Store.QueryAgentQueue(data.AgentQueueFilter{
				Status:                data.AgentStatusQueued,
				IncludeSubtree:        true,
				IncludeNotes:          true,
				IncludeContext:        true,
				IncludeProjectContext: &includeProj,
				ContextSet:            a.promptContextSet(),
			})
			if err != nil {
				a.fail("dispatch agent queue", err)
				return core.Next(s)
			}
		}
	}
	if len(items) == 0 {
		msg := "no queued agent tasks to dispatch · press w on a task to queue it"
		a.say("%s", msg)
		a.pushToast(msg, toast.Warn)
		return core.Next(s)
	}

	target, candidates, errMsg := a.resolveOutlineTriagePane(data.KindTask, ancestors, refArgID(c, "pane"))
	if errMsg != "" {
		return core.Next(a.handleTaskQueueNoTarget(s, refArgID(c, "pane"), rootProjectID, focusedTaskID, items, errMsg))
	}
	if target != nil {
		a.sendTaskQueueDispatch(items, *target)
		return core.Next(s)
	}

	paneSchema := a.schema(data.KindPane)
	pickerItems := make([]picker.Item, 0, len(candidates))
	for _, p := range candidates {
		r := p.Ref()
		title := views.Title(paneSchema, p)
		var sub []string
		if h := strings.TrimSpace(p.Text("harness")); h != "" {
			sub = append(sub, h)
		}
		if tRef, hasTask := p.RefField("task"); hasTask {
			sub = append(sub, a.title(tRef))
		}
		pickerItems = append(pickerItems, picker.Item{
			ID:       p.ID,
			Title:    title,
			Subtitle: strings.Join(sub, " · "),
			Ref:      &r,
			Scope:    data.KindPane,
			Badges:   views.StatusBadges(paneSchema, p),
			Keywords: []string{title, p.ID, p.Text("harness")},
			Data:     p,
		})
	}
	pm := picker.New("Dispatch agent queue to pane", pickerItems)
	pm.Placeholder = "pick an agent pane to receive queued tasks"
	m := a.newPickerModal(pm, modal.PickerOptions{
		ID:       "task.queue.dispatch.pane",
		PageSize: 8,
		OnConfirm: func(picked picker.Item) modal.Result {
			paneRec, ok := picked.Data.(data.Record)
			if !ok && picked.Ref != nil {
				if rec, err := a.Store.Get(*picked.Ref); err == nil && rec != nil {
					paneRec = *rec
					ok = true
				}
			}
			if ok {
				a.sendTaskQueueDispatch(items, paneRec)
			}
			return modal.Result{Handled: true, Close: true, CloseReason: modal.CloseSubmit}
		},
	})
	a.say("pick an agent pane to dispatch %d queued task(s)", len(items))
	return core.Next(a.pushModal(s, m))
}
