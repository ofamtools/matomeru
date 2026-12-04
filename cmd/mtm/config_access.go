package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"text/tabwriter"

	"ofam.dev/matomeru/app"
	"ofam.dev/oden"
)

func configAccessCommands() []oden.Command {
	return []oden.Command{
		{Name: "defaults", Summary: "print or materialize every packaged default", Usage: "[--kind KIND] [--dir DIR] [--json]", Parameters: []oden.Parameter{{Name: "kind", Type: "string", Default: "all", Description: "Configuration domain, or all"}, {Name: "dir", Type: "string", Description: "Write default files into this directory"}, {Name: "json", Type: "bool", Description: "Print JSON (the default)"}}, Handle: configDefaultsCommand},
		{Name: "sources", Summary: "list every configuration source and override path", Usage: "[--json]", Parameters: []oden.Parameter{{Name: "json", Type: "bool", Description: "Print JSON"}}, Handle: configSourcesCommand},
		{Name: "edit", Summary: "open a user override file, creating a minimal file if missing", Usage: "KIND [--path]", Parameters: []oden.Parameter{{Name: "path", Type: "bool", Description: "Print the override path without creating or opening it"}}, Handle: configEditCommand},
	}
}
func configDefaultsCommand(c *oden.Ctx) error {
	params := configAccessCommands()[0].Parameters
	p, err := c.Parse(params)
	if err != nil {
		return err
	}
	if len(p.Positional()) != 0 {
		return errors.New("usage: mtm config defaults [--kind KIND] [--dir DIR] [--json]")
	}
	access, err := app.NewConfigAccess()
	if err != nil {
		return err
	}
	var out any
	if p.String("dir") != "" {
		out, err = access.Materialize(p.String("kind"), p.String("dir"))
	} else {
		out, err = access.Defaults(p.String("kind"))
	}
	if err != nil {
		return err
	}
	return emit(c.Stdout, p, out, oden.View{})
}
func configSourcesCommand(c *oden.Ctx) error {
	p, err := c.Parse(configAccessCommands()[1].Parameters)
	if err != nil {
		return err
	}
	if len(p.Positional()) != 0 {
		return errors.New("usage: mtm config sources [--json]")
	}
	access, err := app.NewConfigAccess()
	if err != nil {
		return err
	}
	sources := access.Sources(configDir())
	if p.Format() == oden.FormatJSON {
		return printJSON(c.Stdout, sources)
	}
	w := tabwriter.NewWriter(c.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "KIND\tDEFAULTS\tUSER PATH\tDROP-IN DIRECTORY\tEXISTS\tOVERRIDES\tDESCRIPTION")
	for _, s := range sources {
		fmt.Fprintf(w, "%s\t%d\t%s\t%s\t%t\t%d\t%s %s\n", s.Kind, s.DefaultCount, s.UserPath, s.DropInDir, s.UserExists, s.OverrideCount, s.Description, s.Error)
	}
	return w.Flush()
}
func configEditCommand(c *oden.Ctx) error {
	p, err := c.Parse(configAccessCommands()[2].Parameters)
	if err != nil {
		return err
	}
	pos := p.Positional()
	if len(pos) != 1 {
		return errors.New("usage: mtm config edit KIND [--path]")
	}
	access, err := app.NewConfigAccess()
	if err != nil {
		return err
	}
	path, err := access.OverridePath(configDir(), pos[0])
	if err != nil {
		return err
	}
	if p.Bool("path") {
		_, err = fmt.Fprintln(c.Stdout, path)
		return err
	}
	path, err = access.EnsureOverride(configDir(), pos[0])
	if err != nil {
		return err
	}
	editor := os.Getenv("EDITOR")
	if editor == "" {
		editor = "vi"
	}
	// EDITOR is intentionally a shell command (e.g. code --wait). The path
	// remains a separate positional argument, never interpolated into shell text.
	command := exec.CommandContext(c.Context, "sh", "-c", editor+` "$1"`, "mtm-config-edit", path)
	command.Stdin, command.Stdout, command.Stderr = c.Stdin, c.Stdout, c.Stderr
	return command.Run()
}
