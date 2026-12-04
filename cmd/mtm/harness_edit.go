package main

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"ofam.dev/matomeru/harness"
	"ofam.dev/oden"
)

// harnessConfigPath is the user's harnesses.json the harness verbs read and
// write.
func harnessConfigPath() string { return filepath.Join(configDir(), "harnesses.json") }

// mtmHarnessNounCommands are the harness noun's CLI verbs beyond list: show,
// test-launch, and the writers of harnesses.json (each keeps a dated backup).
func mtmHarnessNounCommands() []oden.Command {
	launchParams := []oden.Parameter{
		{Name: "prompt", Type: "string", Description: "Prompt to place as the harness's prompt mode places it"},
		{Name: "mcp-url", Type: "string", Description: "MCP URL to expand into the harness's mcpFlag"},
	}
	return []oden.Command{
		{
			Name:    "show",
			Summary: "show one harness: every field, where it is defined, installed and default",
			Usage:   "<id>",
			Handle: func(c *oden.Ctx) error {
				id, err := oneHarnessID(c, "show")
				if err != nil {
					return err
				}
				cfg, err := harness.LoadFile(harnessConfigPath())
				if err != nil {
					return err
				}
				listed := harness.List(probeOAIHarnesses(c.Context), cfg, harnessConfigPath())
				i := slices.IndexFunc(listed, func(l harness.Listed) bool { return l.ID == id })
				if i < 0 {
					return fmt.Errorf("no harness %q (mtm harness list)", id)
				}
				p, err := c.Parse(nil)
				if err != nil {
					return err
				}
				return emit(c.Stdout, p, listed[i], oden.View{})
			},
		},
		{
			Name:       "test-launch",
			Aliases:    []string{"test_launch"},
			Summary:    "print the exact launch command of a harness without starting it",
			Usage:      "<id> [--prompt TEXT] [--mcp-url URL]",
			Parameters: launchParams,
			Handle: func(c *oden.Ctx) error {
				p, err := c.Parse(launchParams)
				if err != nil {
					return err
				}
				if len(p.Positional()) != 1 {
					return errors.New("usage: mtm harness test-launch <id> [--prompt TEXT] [--mcp-url URL]")
				}
				cfg, err := harness.LoadFile(harnessConfigPath())
				if err != nil {
					return err
				}
				entry, ok := harness.ResolveEntry(p.Positional()[0], cfg)
				if !ok {
					return fmt.Errorf("no harness %q (mtm harness list)", p.Positional()[0])
				}
				argv, env, inArgv := harness.BuildLaunchCommandWithPrompt(entry, p.String("mcp-url"), "PANE_ID", p.String("prompt"))
				fmt.Fprintln(c.Stdout, harness.ShellJoin(argv))
				for _, k := range slices.Sorted(maps.Keys(env)) {
					fmt.Fprintf(c.Stdout, "env %s=%s\n", k, env[k])
				}
				if strings.TrimSpace(p.String("prompt")) != "" && !inArgv {
					fmt.Fprintln(c.Stdout, "prompt: typed into the pane after launch")
				}
				return nil
			},
		},
		harnessWriter("edit", "<id> <field> [value]", "set a field of a harness in harnesses.json (an empty value removes it)", 2, 3,
			func(cfg *harness.FileConfig, args []string) (string, error) {
				value := ""
				if len(args) > 2 {
					value = args[2]
				}
				return "edited " + args[0] + " " + args[1], harness.Edit(cfg, args[0], args[1], value)
			}),
		harnessWriter("set-default", "<id>", "make a harness the default", 1, 1,
			func(cfg *harness.FileConfig, args []string) (string, error) {
				return args[0] + " is the default harness", harness.SetDefault(cfg, args[0])
			}),
		harnessWriter("duplicate", "<id> [new-id]", "copy a harness into a new harnesses.json entry", 1, 2,
			func(cfg *harness.FileConfig, args []string) (string, error) {
				newID := ""
				if len(args) > 1 {
					newID = args[1]
				}
				id, err := harness.Duplicate(cfg, args[0], newID)
				return "duplicated " + args[0] + " as " + id, err
			}),
		harnessWriter("disable", "<id>", "leave a harness out of the launch pickers", 1, 1,
			func(cfg *harness.FileConfig, args []string) (string, error) {
				return "disabled " + args[0], harness.SetDisabled(cfg, args[0], true)
			}),
		harnessWriter("enable", "<id>", "put a disabled harness back in the launch pickers", 1, 1,
			func(cfg *harness.FileConfig, args []string) (string, error) {
				return "enabled " + args[0], harness.SetDisabled(cfg, args[0], false)
			}),
	}
}

func oneHarnessID(c *oden.Ctx, verb string) (string, error) {
	p, err := c.Parse(nil)
	if err != nil {
		return "", err
	}
	if len(p.Positional()) != 1 {
		return "", fmt.Errorf("usage: mtm harness %s <id>", verb)
	}
	return strings.ToLower(strings.TrimSpace(p.Positional()[0])), nil
}

// harnessWriter is one harnesses.json writer verb: load the file, apply,
// write it back after a dated backup (harnesses.json.bak-YYYY-MM-DD).
func harnessWriter(name, usage, summary string, minArgs, maxArgs int, apply func(*harness.FileConfig, []string) (string, error)) oden.Command {
	return oden.Command{
		Name:    name,
		Aliases: []string{strings.ReplaceAll(name, "-", "_")},
		Summary: summary,
		Usage:   usage,
		Handle: func(c *oden.Ctx) error {
			p, err := c.Parse(nil)
			if err != nil {
				return err
			}
			args := p.Positional()
			if len(args) < minArgs || len(args) > maxArgs {
				return fmt.Errorf("usage: mtm harness %s %s", name, usage)
			}
			path := harnessConfigPath()
			cfg, err := harness.LoadFile(path)
			if err != nil {
				return err
			}
			msg, err := apply(&cfg, args)
			if err != nil {
				return err
			}
			backup, err := harness.SaveWithBackup(path, cfg, time.Now())
			if err != nil {
				return err
			}
			fmt.Fprintf(c.Stdout, "%s (%s)\n", msg, path)
			if backup != "" {
				fmt.Fprintf(c.Stdout, "backup: %s\n", backup)
			}
			return nil
		},
	}
}
