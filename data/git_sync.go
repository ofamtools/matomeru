package data

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"ofam.dev/ochazuke/core"
)

// Kinds of the git nouns (data/nouns/branch.json, pr.json) and the relation
// kinds their link rules make.
const (
	KindBranch = "branch"
	KindPR     = "pr"
	RelBranch  = "branch"
	RelPR      = "pr"
)

// CommandRunner runs one program in dir and returns its standard output.
// The sync verbs take one so tests hand in a fake git and gh.
type CommandRunner func(ctx context.Context, dir, name string, args ...string) ([]byte, error)

// ExecRunner runs the program on PATH.
func ExecRunner(ctx context.Context, dir, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Dir = dir
	out, err := cmd.Output()
	if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
		return out, fmt.Errorf("%s %s: %w: %s", name, strings.Join(args, " "), err, strings.TrimSpace(string(ee.Stderr)))
	}
	return out, err
}

// GitSyncOptions narrows a branch or pull request sync.
type GitSyncOptions struct {
	// Repos are the repo records to read (name, path or ID); empty reads
	// every unarchived repo record.
	Repos []string `json:"repos,omitempty"`
	// DryRun reports what the sync would write and writes nothing.
	DryRun bool `json:"dryRun,omitempty"`
	// Limit caps the pull requests read per repo (pr sync; 0: 100).
	Limit int `json:"limit,omitempty"`
	// Run runs git and gh (nil: ExecRunner).
	Run CommandRunner `json:"-"`
}

// GitSyncRepo is what a sync read from one repo.
type GitSyncRepo struct {
	Repo    core.Ref `json:"repo"`
	Name    string   `json:"name"`
	Path    string   `json:"path,omitempty"`
	Seen    int      `json:"seen"`
	Skipped string   `json:"skipped,omitempty"` // why the repo was not read
	Error   string   `json:"error,omitempty"`
	// Worktrees are the other repo records of the same repository (same
	// git common dir), related to this one through worktreeOf.
	Worktrees []string `json:"worktrees,omitempty"`
}

// GitSyncResult is what a branch or pull request sync did (or, dry, would do).
type GitSyncResult struct {
	Kind      string        `json:"kind"`
	DryRun    bool          `json:"dryRun"`
	Created   int           `json:"created"`
	Updated   int           `json:"updated"`
	Unchanged int           `json:"unchanged"`
	Repos     []GitSyncRepo `json:"repos"`
	ChangeSet int64         `json:"changeSet,omitempty"`
}

// gitSyncItem is one branch or pull request read from a repo: the key that
// finds its record and the fields the sync writes.
type gitSyncItem struct {
	repo   core.Ref
	key    string
	fields map[string]any
}

// gitSyncSpec is what differs between the branch and the pull request sync.
type gitSyncSpec struct {
	kind   string
	keyBy  string // field holding the key (name, url)
	scoped bool   // the key is unique within the repo (relation repo)
	read   func(ctx context.Context, run CommandRunner, repo Record, opts GitSyncOptions) ([]map[string]any, string, error)
}

// SyncBranches reads each repo's local branches with git for-each-ref and
// writes one branch record per repo and name, in one change set. It is
// idempotent: a second run with nothing changed writes nothing.
func (s *Store) SyncBranches(ctx context.Context, opts GitSyncOptions, actor core.Actor) (GitSyncResult, error) {
	return s.syncGit(ctx, gitSyncSpec{kind: KindBranch, keyBy: "name", scoped: true, read: readGitBranches}, opts, actor)
}

// SyncPRs reads each GitHub repo's pull requests with gh pr list (every
// state) and writes one pr record per URL, in one change set. Idempotent.
func (s *Store) SyncPRs(ctx context.Context, opts GitSyncOptions, actor core.Actor) (GitSyncResult, error) {
	return s.syncGit(ctx, gitSyncSpec{kind: KindPR, keyBy: "url", read: readGitHubPRs}, opts, actor)
}

func (s *Store) syncGit(ctx context.Context, spec gitSyncSpec, opts GitSyncOptions, actor core.Actor) (GitSyncResult, error) {
	res := GitSyncResult{Kind: spec.kind, DryRun: opts.DryRun}
	run := opts.Run
	if run == nil {
		run = ExecRunner
	}
	groups, unresolved, err := s.syncRepoGroups(ctx, run, opts.Repos)
	if err != nil {
		return res, err
	}
	var items []gitSyncItem
	for _, g := range groups {
		repo := g.main
		entry := GitSyncRepo{Repo: repo.Ref(), Name: repo.Text("name"), Path: repo.Text("path")}
		for _, other := range g.others {
			entry.Worktrees = append(entry.Worktrees, other.Text("name"))
		}
		rows, skipped, err := spec.read(ctx, run, repo, opts)
		entry.Skipped, entry.Seen = skipped, len(rows)
		if err != nil {
			entry.Error = err.Error()
		}
		for _, fields := range rows {
			items = append(items, gitSyncItem{repo: repo.Ref(), key: Text(fields[spec.keyBy]), fields: fields})
		}
		res.Repos = append(res.Repos, entry)
	}
	res.Repos = append(res.Repos, unresolved...)
	build := func(t *txn) error {
		for _, g := range groups {
			if _, err := t.linkWorktreeFolders(g); err != nil {
				return err
			}
		}
		return t.upsertGitItems(spec, items, &res)
	}
	if opts.DryRun {
		return res, s.dryWrite(actor, build)
	}
	cs, err := s.write(actor, spec.kind+".sync", fmt.Sprintf("%s sync: %d repos", spec.kind, len(groups)), 0, false, build)
	if cs != nil {
		res.ChangeSet = cs.Number
	}
	return res, err
}

// syncRepoGroups resolves every unarchived repo record to its repository
// and keeps the repositories one of want names (all when empty), so a sync
// asked for a worktree folder reads its main repo once.
func (s *Store) syncRepoGroups(ctx context.Context, run CommandRunner, want []string) ([]gitRepoGroup, []GitSyncRepo, error) {
	all, err := s.syncRepoRecords(nil)
	if err != nil {
		return nil, nil, err
	}
	picked, err := s.syncRepoRecords(want)
	if err != nil {
		return nil, nil, err
	}
	in := refSet(picked)
	groups, unresolved := gitRepoGroups(ctx, run, all)
	groups = slices.DeleteFunc(groups, func(g gitRepoGroup) bool {
		return !in[g.main.Ref()] && !slices.ContainsFunc(g.others, func(r Record) bool { return in[r.Ref()] })
	})
	unresolved = slices.DeleteFunc(unresolved, func(u GitSyncRepo) bool { return !in[u.Repo] })
	return groups, unresolved, nil
}

// syncRepoRecords are the unarchived repo records want names (all when empty).
func (s *Store) syncRepoRecords(want []string) ([]Record, error) {
	res, err := s.Query(Query{Kind: KindRepo})
	if err != nil {
		return nil, err
	}
	var out []Record
	for _, rec := range res.Items {
		if rec.IsArchived() {
			continue
		}
		if len(want) > 0 && !slices.ContainsFunc(want, func(w string) bool {
			w = strings.TrimSpace(w)
			return w == rec.ID || w == rec.Text("name") || (w != "" && cleanLinkPath(w) == cleanLinkPath(rec.Text("path")))
		}) {
			continue
		}
		out = append(out, rec)
	}
	return out, nil
}

// upsertGitItems writes the items: a record per key (per repo when the key
// is scoped), created or patched where a field differs, related to its repo.
func (t *txn) upsertGitItems(spec gitSyncSpec, items []gitSyncItem, res *GitSyncResult) error {
	existing, err := t.gitSyncIndex(spec)
	if err != nil {
		return err
	}
	repoRel := RelationSpec{Kind: RelRepo, TargetKinds: []string{KindRepo}}
	tag := LinkTag(spec.kind, "repo", "name")
	for _, it := range items {
		if it.key == "" {
			continue
		}
		idx := gitSyncKey(spec, it.repo, it.key)
		ref, found := existing[idx]
		if !found {
			ref = core.Ref{Kind: spec.kind, ID: newID()}
			if err := t.createRecord(ref, CreateInput{Kind: spec.kind, ID: ref.ID, Fields: it.fields}, t.actor); err != nil {
				return err
			}
			existing[idx] = ref
			res.Created++
		} else {
			changed, err := t.patchChangedFields(ref, it.fields)
			if err != nil {
				return err
			}
			if changed {
				res.Updated++
			} else {
				res.Unchanged++
			}
		}
		if err := t.ensureLinked(ref, repoRel, tag, it.repo); err != nil {
			return err
		}
	}
	return nil
}

// ensureLinked adds the relation from ref to target through spec unless one
// is there; it removes nothing.
func (t *txn) ensureLinked(ref core.Ref, spec RelationSpec, tag string, target core.Ref) error {
	rels, err := relationsOf(t.tx, ref, spec.Kind, Outgoing)
	if err != nil {
		return err
	}
	for _, rel := range rels {
		if rel.To == target {
			return nil
		}
	}
	rel := Relation{From: ref, Kind: spec.Kind, To: target, Meta: map[string]any{LinkMetaKey: tag}}
	return t.apply(FieldChange{Ref: ref, Op: OpRelate, New: rel})
}

// gitSyncIndex maps each stored record of the spec's kind by its key (and,
// when scoped, by each repo it relates to).
func (t *txn) gitSyncIndex(spec gitSyncSpec) (map[string]core.Ref, error) {
	recs, err := recordsOfKind(t.tx, spec.kind)
	if err != nil {
		return nil, err
	}
	out := map[string]core.Ref{}
	for _, rec := range recs {
		key := strings.TrimSpace(rec.Text(spec.keyBy))
		if key == "" {
			continue
		}
		if !spec.scoped {
			if _, ok := out[key]; !ok {
				out[key] = rec.Ref()
			}
			continue
		}
		rels, err := relationsOf(t.tx, rec.Ref(), RelRepo, Outgoing)
		if err != nil {
			return nil, err
		}
		for _, rel := range rels {
			if _, ok := out[gitSyncKey(spec, rel.To, key)]; !ok {
				out[gitSyncKey(spec, rel.To, key)] = rec.Ref()
			}
		}
	}
	return out, nil
}

func gitSyncKey(spec gitSyncSpec, repo core.Ref, key string) string {
	if !spec.scoped {
		return key
	}
	return repo.Kind + "/" + repo.ID + "\x00" + key
}

// patchChangedFields patches the fields whose text differs from the
// record's; it reports whether it wrote any.
func (t *txn) patchChangedFields(ref core.Ref, fields map[string]any) (bool, error) {
	rec, err := t.s.loadRecord(t.tx, ref)
	if err != nil {
		return false, err
	}
	diff := map[string]any{}
	for k, v := range fields {
		old, _ := rec.Value(k)
		if Text(old) != Text(v) {
			diff[k] = v
		}
	}
	if len(diff) == 0 {
		return false, nil
	}
	return true, t.patch(PatchInput{Ref: ref, Fields: diff})
}
