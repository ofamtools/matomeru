package config

import (
	"os"
	"path/filepath"
	"strings"

	"ofam.dev/ochazuke/config"
)

// The prompt-context setting keys and defaults: the one source the app's
// settings registry and headless clients (CLI, MCP, daemon) all read.
//
// PromptContextKey names the context marks every prompt that starts or hands
// work to an agent carries, joined with "+": "official", "pinned", "starred"
// (any combination), or "none". AutoInjectProjectContextKey off means "none".
const (
	PromptContextKey                = "agents.promptContext"
	AutoInjectProjectContextKey     = "context.autoInjectProjectContext"
	DefaultPromptContext            = "official+pinned+starred"
	PromptContextNone               = "none"
	DefaultAutoInjectProjectContext = true
)

// PromptContextSet resolves the effective prompt-context set from any string
// and bool settings lookup: the auto-inject switch off gives "none", a blank
// set gives the default.
func PromptContextSet(str func(string, string) string, flag func(string, bool) bool) string {
	if flag != nil && !flag(AutoInjectProjectContextKey, DefaultAutoInjectProjectContext) {
		return PromptContextNone
	}
	set := DefaultPromptContext
	if str != nil {
		set = str(PromptContextKey, DefaultPromptContext)
	}
	if strings.TrimSpace(set) == "" {
		return DefaultPromptContext
	}
	return strings.TrimSpace(set)
}

// LoadPromptContext reads dir/settings.json for the prompt-context set (not
// gated) and the auto-inject switch; an empty dir or a missing or unreadable
// file gives the defaults.
func LoadPromptContext(dir string) (set string, autoInject bool) {
	var raw []byte
	if strings.TrimSpace(dir) != "" {
		if b, err := os.ReadFile(filepath.Join(dir, "settings.json")); err == nil {
			raw = b
		}
	}
	settings, err := config.LoadSettings(raw, nil)
	if err != nil {
		return DefaultPromptContext, DefaultAutoInjectProjectContext
	}
	return PromptContextSet(settings.String, nil), settings.Bool(AutoInjectProjectContextKey, DefaultAutoInjectProjectContext)
}

// LoadPromptContextSet is the effective prompt-context set of dir's
// settings: "none" when auto-inject is off.
func LoadPromptContextSet(dir string) string {
	set, on := LoadPromptContext(dir)
	if !on {
		return PromptContextNone
	}
	return set
}

// ResolvePromptContextSet is the prompt-context set of one dispatch: its own
// explicit set, else dir's settings set; the auto-inject switch off gives
// "none" unless the dispatch asks for project context explicitly (include).
func ResolvePromptContextSet(explicit string, include *bool, dir string) string {
	if set := strings.TrimSpace(explicit); set != "" {
		return set
	}
	set, autoInject := LoadPromptContext(dir)
	if !autoInject && (include == nil || !*include) {
		return PromptContextNone
	}
	return set
}
