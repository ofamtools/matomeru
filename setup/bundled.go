package setup

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
)

// SkillsFS returns every embedded skill, rooted at the skills directory:
// <name>/SKILL.md plus each skill's bundled files (references/, agents/).
func SkillsFS() fs.FS {
	sub, err := fs.Sub(embeddedSkillsFS, "assets/skills")
	if err != nil {
		panic(err)
	}
	return sub
}

// bundledFiles lists, sorted, the embed paths of every file es carries
// besides its SKILL.md.
func bundledFiles(fsys fs.FS, es embeddedSkill) []string {
	var out []string
	_ = fs.WalkDir(fsys, path.Dir(es.embedPath), func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && p != es.embedPath {
			out = append(out, p)
		}
		return nil
	})
	slices.Sort(out)
	return out
}

// seedBundledFiles writes each bundled file of es under skillDir, the same
// way SKILL.md is seeded: unchanged files are left alone, check and dry-run
// only report.
func seedBundledFiles(es embeddedSkill, skillDir string, opts Options) ([]Action, error) {
	var actions []Action
	root := path.Dir(es.embedPath)
	for _, p := range bundledFiles(embeddedSkillsFS, es) {
		want, err := fs.ReadFile(embeddedSkillsFS, p)
		if err != nil {
			return actions, fmt.Errorf("read embedded file %s: %w", p, err)
		}
		rel := p[len(root)+1:]
		target := filepath.Join(skillDir, filepath.FromSlash(rel))
		act, err := seedOneFile(target, want, opts)
		act.Target = "hub/" + es.name + "/" + rel
		actions = append(actions, act)
		if err != nil {
			return actions, err
		}
	}
	return actions, nil
}

// seedOneFile converges target to want and reports what it did.
func seedOneFile(target string, want []byte, opts Options) (Action, error) {
	act := Action{Component: "skills", Path: target}
	existing, rerr := os.ReadFile(target)
	exists := rerr == nil
	if rerr != nil && !os.IsNotExist(rerr) {
		return act, fmt.Errorf("read %s: %w", target, rerr)
	}
	switch {
	case exists && bytes.Equal(existing, want):
		act.Status = StatusUnchanged
	case opts.Check && !exists:
		act.Status, act.Detail = StatusMissing, "embedded skill file not seeded"
	case opts.Check:
		act.Status, act.Detail = StatusOutdated, "embedded skill file differs from hub copy"
	case opts.DryRun && !exists:
		act.Status = StatusWouldCreate
	case opts.DryRun:
		act.Status = StatusWouldUpdate
	default:
		backup, err := atomicWriteWithBackup(target, want, 0o644, opts.now())
		if err != nil {
			return act, fmt.Errorf("write %s: %w", target, err)
		}
		act.Status, act.Backup = StatusCreated, backup
		if exists {
			act.Status = StatusUpdated
		}
	}
	return act, nil
}
