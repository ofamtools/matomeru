package harness

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
)

// AlwaysHeadlessStrip are the strip patterns every headless run applies,
// whatever the harness declares: a headless run reads text it did not write
// (a transcript), so it never keeps a flag that lifts permission checks or the
// sandbox.
var AlwaysHeadlessStrip = []string{"--dangerously-*", "--allow-dangerously-*"}

// HeadlessCommand returns the argv and environment that run entry once
// without a terminal, reading the prompt on stdin and printing the answer on
// stdout: Command without the stripped arguments, then the headless
// arguments. A harness that declares no headless arguments (or no strip list)
// inherits those of the built-in harness running the same executable, so a
// custom "claude-fable" (claude --model ...) runs headless the way "claude"
// does. It reports false when no headless form is known.
//
// A strip pattern is an exact argument ("exec"), a prefix ending in "*"
// ("--dangerously-*"), or a flag ending in "=" ("--sandbox="), which drops
// both "--sandbox=x" and "--sandbox x". Command[0] is never stripped.
func HeadlessCommand(entry Entry) ([]string, map[string]string, bool) {
	if len(entry.Command) == 0 || entry.Shell {
		return nil, nil, false
	}
	headless, strip := entry.Headless, entry.HeadlessStrip
	if len(headless) == 0 || len(strip) == 0 {
		exe := filepath.Base(entry.Command[0])
		for _, def := range DefaultConfigs() {
			if len(def.Command) == 0 || len(def.Headless) == 0 || filepath.Base(def.Command[0]) != exe {
				continue
			}
			if len(headless) == 0 {
				headless = def.Headless
			}
			if len(strip) == 0 {
				strip = def.HeadlessStrip
			}
			break
		}
	}
	if len(headless) == 0 {
		return nil, nil, false
	}
	argv := []string{entry.Command[0]}
	argv = append(argv, stripArgs(entry.Command[1:], append(slices.Clone(AlwaysHeadlessStrip), strip...))...)
	return append(argv, headless...), maps.Clone(entry.Env), true
}

// stripArgs returns args without those matching a strip pattern.
func stripArgs(args, patterns []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		drop, withValue := false, false
		for _, p := range patterns {
			switch {
			case strings.HasSuffix(p, "*"):
				drop = strings.HasPrefix(args[i], strings.TrimSuffix(p, "*"))
			case strings.HasSuffix(p, "="):
				flag := strings.TrimSuffix(p, "=")
				drop = args[i] == flag || strings.HasPrefix(args[i], p)
				withValue = args[i] == flag
			default:
				drop = args[i] == p
			}
			if drop {
				break
			}
		}
		if !drop {
			out = append(out, args[i])
		} else if withValue {
			i++ // the flag's value
		}
	}
	return out
}
