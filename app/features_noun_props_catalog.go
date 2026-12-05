package app

import (
	"ofam.dev/matomeru/views"
)

// featuresDeclaredNounProps lists the key properties of every noun that has
// no registered data.Schema: what an existing in-app noun carries today, and
// what a planned noun is meant to carry. Pure data, keyed by noun kind.
var featuresDeclaredNounProps = map[string][]views.FeaturesPropRow{
	// Existing in-app nouns.
	"project": {
		nprop("title", "string", "Project name, the title of its root task"),
		nprop("defaultDir", "path", "Directory new panes of the project start in"),
		nprop("repo", "ref", "Repository the project works in"),
		nprop("defaultHarness", "string", "Agent harness new agent panes use"),
		nprop("theme", "string", "Theme used while the project's tab is open"),
		nprop("navSections", "list", "Sections shown in the project's left nav"),
	},
	"preset": {
		nprop("name", "string", "Name the preset is applied by"),
		nprop("kind", "string", "What it stores: query, form, model or table"),
		nprop("target", "string", "Table or form the preset belongs to"),
		nprop("query", "object", "Saved filter, sort and group"),
		nprop("columns", "list", "Saved table columns"),
	},
	"draft": {
		nprop("key", "string", "Form, query or composer the draft belongs to"),
		nprop("value", "string", "Unsent text or field values"),
		nprop("cursor", "int", "Cursor position in the text"),
		nprop("updatedAt", "time", "When the draft last changed"),
	},
	"handler": {
		nprop("match", "string", "URL, file or path pattern the rule applies to"),
		nprop("target", "enum", "Where it opens: browser, reader, editor or pane"),
		nprop("command", "string", "Command run for a custom target"),
		nprop("priority", "int", "Order among matching rules"),
	},
	"macro": {
		nprop("register", "string", "Register the macro is stored in"),
		nprop("keys", "list", "Recorded key sequence"),
		nprop("recordedAt", "time", "When the macro was recorded"),
	},
	"approval": {
		nprop("pane", "ref", "Pane whose agent asked"),
		nprop("tool", "string", "Tool the agent wants to use"),
		nprop("input", "string", "Arguments of the tool call"),
		nprop("requestedAt", "time", "When the request came in"),
		nprop("decision", "enum", "allow, deny or pending"),
	},
	"hook": {
		nprop("pane", "ref", "Pane the event came from"),
		nprop("event", "string", "Hook event: state, tool call or final response"),
		nprop("state", "enum", "running, waiting, approval or idle"),
		nprop("payload", "object", "Event data sent by the harness"),
		nprop("at", "time", "When the daemon received the event"),
	},
	"side.split": {
		nprop("parentPane", "ref", "Pane the side terminal belongs to"),
		nprop("cwd", "path", "Directory shared with the parent pane"),
		nprop("task", "ref", "Task shared with the parent pane"),
		nprop("ratio", "float", "Width share of the side terminal"),
	},
	"scratch": {
		nprop("body", "markdown", "Text of the scratch pad"),
		nprop("visible", "bool", "Whether the scratch pad is shown"),
		nprop("updatedAt", "time", "When the text last changed"),
	},
	"bookmark": {
		nprop("pane", "ref", "Pinned agent pane"),
		nprop("slot", "int", "Jump slot of the bookmark"),
		nprop("label", "string", "Short name shown in the top bar chip"),
	},
	"attachment": {
		nprop("kind", "enum", "file, image, url or context"),
		nprop("path", "string", "File path or URL"),
		nprop("token", "string", "Rich token the attachment is written as in text"),
		nprop("size", "int", "Size in bytes of a stored file"),
	},
	"toast": {
		nprop("text", "string", "Message shown"),
		nprop("level", "enum", "info, success, warning or error"),
		nprop("expiresAt", "time", "When the toast goes away"),
	},
	"session": {
		nprop("pane", "ref", "Live agent pane of the session"),
		nprop("lane", "ref", "Lane the agent works on"),
		nprop("project", "ref", "Project the session belongs to"),
		nprop("hookState", "enum", "running, waiting, approval or idle"),
		nprop("checklist", "list", "Steps the agent reported"),
		nprop("needsAttention", "bool", "Whether the session waits on the owner"),
	},
	"thread": {
		nprop("task", "ref", "Task the conversation is about"),
		nprop("pane", "ref", "Agent pane taking part"),
		nprop("notes", "list", "Replies in order"),
		nprop("unreadCount", "int", "Replies not read yet"),
		nprop("lastActivity", "time", "When the last reply came in"),
	},
	"checklist": {
		nprop("session", "ref", "Session the list belongs to"),
		nprop("items", "list", "Steps with their text"),
		nprop("status", "enum", "pending, in progress or done, per step"),
		nprop("updatedAt", "time", "When the agent last reported"),
	},
	"job": {
		nprop("command", "string", "Command or action that runs"),
		nprop("status", "enum", "running, done or failed"),
		nprop("startedAt", "time", "When the job started"),
		nprop("exitCode", "int", "Exit code once finished"),
		nprop("output", "string", "Captured output"),
	},
	"chip": {
		nprop("kind", "enum", "directory, worktree, branch, git ref, PR, URL, file or path"),
		nprop("value", "string", "What the chip points at"),
		nprop("label", "string", "Short text drawn in the chip"),
		nprop("verbs", "list", "Actions the chip offers"),
	},
	"basedir": {
		nprop("path", "path", "Directory that is scanned"),
		nprop("scanDepth", "int", "How deep the scan looks for git repos"),
		nprop("repos", "list", "Repositories found under it"),
	},
	"pomodoro": {
		nprop("project", "ref", "Project the focus session is for"),
		nprop("startedAt", "time", "When the session started"),
		nprop("duration", "duration", "Length of the focus window"),
		nprop("budget", "duration", "Daily time budget of the project"),
		nprop("locked", "bool", "Whether other projects are locked out"),
	},
	"indicator": {
		nprop("glyph", "string", "Symbol drawn"),
		nprop("tone", "tone", "Semantic tone of the symbol"),
		nprop("fact", "string", "Fact that turns the indicator on"),
		nprop("surface", "string", "Where it is drawn: rail, row, nav or chrome"),
	},
	"dispatch.target": {
		nprop("pane", "ref", "Pane the work is sent to"),
		nprop("harness", "string", "Harness of a new agent"),
		nprop("cwd", "path", "Directory a new agent starts in"),
		nprop("newAgent", "bool", "Whether a new agent pane is started"),
	},
	"presentation": {
		nprop("kind", "string", "Noun the spec applies to"),
		nprop("columns", "list", "Table columns and their widths"),
		nprop("badges", "list", "Fields shown as badges"),
		nprop("layout", "string", "Layout variant of the record detail"),
	},
	"daemon": {
		nprop("pid", "int", "Process id"),
		nprop("version", "string", "Version the daemon runs"),
		nprop("socket", "path", "Unix socket the app connects to"),
		nprop("panes", "list", "PTYs the daemon hosts"),
		nprop("startedAt", "time", "When the daemon started"),
	},

	// Planned nouns.
	"link": {
		nprop("title", "string", "Name of the link"),
		nprop("url", "string", "URL or URL template"),
		nprop("placeholders", "list", "Names filled in from a form before opening"),
		nprop("tags", "list", "Tags for finding the link"),
	},
	"agent": {
		nprop("name", "string", "Identity of the agent"),
		nprop("model", "string", "Model the agent runs"),
		nprop("reasoning", "enum", "Reasoning level"),
		nprop("role", "string", "Role, such as orchestrator, worker or reviewer"),
		nprop("pane", "ref", "Pane the agent runs in"),
	},
	"mcp.server": {
		nprop("name", "string", "Server name"),
		nprop("command", "string", "Command or URL that reaches the server"),
		nprop("status", "enum", "connected, failed or off"),
		nprop("harnesses", "list", "Harnesses it is configured for"),
	},
	"mcp.tool": {
		nprop("name", "string", "Tool name"),
		nprop("server", "ref", "Server that offers the tool"),
		nprop("inputSchema", "object", "Schema the call form is built from"),
		nprop("description", "string", "What the tool does"),
	},
	"workflow": {
		nprop("name", "string", "Workflow name"),
		nprop("steps", "list", "MCP tool calls in order"),
		nprop("inputs", "object", "Values asked for before a run"),
		nprop("lastRun", "ref", "Most recent run"),
	},
	"host": {
		nprop("name", "string", "Machine name"),
		nprop("address", "string", "How the daemon is reached"),
		nprop("status", "enum", "online or offline"),
		nprop("panes", "list", "Panes running on the host"),
	},
	"idea": {
		nprop("title", "string", "Short name of the idea"),
		nprop("body", "markdown", "What there is to explore"),
		nprop("status", "enum", "open, exploring or dropped"),
		nprop("agentPickup", "bool", "Always false: no agent may pick an idea up as work"),
	},
	"mark": {
		nprop("name", "string", "Mark letter"),
		nprop("kind", "enum", "location or content"),
		nprop("page", "string", "Page a location mark points at"),
		nprop("target", "ref", "Record, line or hunk a content mark points at"),
		nprop("scroll", "int", "Scroll position of a location mark"),
	},
	"release": {
		nprop("version", "string", "Version tag"),
		nprop("installed", "bool", "Whether the version is installed"),
		nprop("running", "bool", "Whether the running app is this version"),
		nprop("changelog", "markdown", "Entries of the release"),
		nprop("url", "string", "GitHub release page"),
	},
	"chat.log": {
		nprop("harness", "string", "Harness that wrote the log"),
		nprop("path", "path", "JSONL file the log is rebuilt from"),
		nprop("turns", "list", "Prompts, replies and tool calls in order"),
		nprop("tokens", "int", "Tokens the conversation used"),
		nprop("pane", "ref", "Pane the conversation ran in"),
	},
	"prompt": {
		nprop("title", "string", "Name of the prompt"),
		nprop("type", "enum", "report, question, research, development or tooling"),
		nprop("body", "markdown", "Prompt text"),
		nprop("tags", "list", "Tags for finding the prompt"),
		nprop("model", "string", "Model the prompt is meant for"),
		nprop("harness", "string", "Harness the prompt is meant for"),
	},
	"issue": {
		nprop("tracker", "enum", "github or linear"),
		nprop("key", "string", "Issue number or key"),
		nprop("title", "string", "Issue title"),
		nprop("state", "enum", "open, in progress or closed"),
		nprop("url", "string", "Page of the issue"),
		nprop("task", "ref", "Task tracking the issue"),
	},
	"decision": {
		nprop("title", "string", "What is decided"),
		nprop("options", "list", "Choices that were offered"),
		nprop("chosen", "string", "The choice taken"),
		nprop("group", "string", "Group shown as one entry in the project nav"),
		nprop("decidedAt", "time", "When it was decided"),
	},
	"inventory.item": {
		nprop("inventoryKind", "string", "Kind made on the fly that the item belongs to"),
		nprop("title", "string", "Name of the item"),
		nprop("fields", "object", "Values of the kind's fields"),
		nprop("links", "list", "Scenarios that reuse the item"),
	},
	"reminder": {
		nprop("title", "string", "What to be reminded of"),
		nprop("dueAt", "time", "Next time it is due"),
		nprop("repeat", "string", "How often it comes back"),
		nprop("enabled", "bool", "Whether the reminder is on"),
		nprop("snoozedUntil", "time", "Hidden until this time"),
	},
	"action.item": {
		nprop("source", "enum", "slack, github, linear, agent or schedule"),
		nprop("title", "string", "What needs attention"),
		nprop("url", "string", "Where it came from"),
		nprop("state", "enum", "new, seen, dismissed or promoted"),
		nprop("task", "ref", "Task it was promoted to"),
	},
	"place": {
		nprop("project", "ref", "Project that works here"),
		nprop("directories", "list", "Directories of the place"),
		nprop("worktree", "path", "Worktree the panes share"),
		nprop("branch", "string", "Branch the panes share"),
		nprop("panes", "list", "Panes working in the place"),
	},
	"skill": {
		nprop("name", "string", "Name of the asset"),
		nprop("harness", "string", "Harness the asset belongs to"),
		nprop("kind", "enum", "skill, agent definition or hook"),
		nprop("path", "path", "File the asset lives in"),
		nprop("description", "string", "When the asset is used"),
	},
}
