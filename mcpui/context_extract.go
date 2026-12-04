package mcpui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"ofam.dev/matomeru/contextitems"
	"ofam.dev/matomeru/data"
	"ofam.dev/matomeru/panesearch"
	"ofam.dev/ochazuke/core"
)

// context.extract runs the extraction rules (contextitems; the bundled
// rules.json under the user's context_rules.json) over one target and
// stores what they find as context records, one per value, related to the
// target and to the task (project) in effect. It composes what exists:
// the rules (contextitems.Extract), the one-record-per-value lookup
// (Store.FindContextByCanonKey), Store.Create and the context relation
// (Store.Relate). Running it again adds nothing.

const (
	// ToolContextExtract is the context.extract tool (and verb).
	ToolContextExtract = "context.extract"
	// ContextRulesFile is the user's rule file in the config directory.
	ContextRulesFile = "context_rules.json"
	// ContextKindsSource is the enum source the context noun's contextKind
	// joins (data/nouns/context.json enumFrom): the rules' kinds.
	ContextKindsSource = "contextKinds"
	// ExtractTargetClipboard is the target that reads the clipboard.
	ExtractTargetClipboard = "clipboard"
)

// What a target is (ContextExtractResult.TargetKind; also each new context
// record's source).
const (
	ExtractFromClipboard = "clipboard"
	ExtractFromRecord    = "record"
	ExtractFromFile      = "file"
	ExtractFromDir       = "dir"
	ExtractFromText      = "text"
)

// Bounds of what a path target reads: a file's first maxExtractFileBytes;
// a directory's entries (not recursive) and the first maxExtractDirFiles
// regular files in it, each to maxExtractFileBytes, at most
// maxExtractDirBytes in all.
const (
	maxExtractFileBytes = 1 << 20
	maxExtractDirFiles  = 64
	maxExtractDirBytes  = 4 << 20
)

// ContextExtractArgs are the arguments of context.extract.
type ContextExtractArgs struct {
	// Target is "clipboard", a record ref ("kind:id"), or a path (a file or
	// a directory); any other text is extracted as it is.
	Target string `json:"target"`
	Pane   string `json:"pane,omitempty"`
	Task   string `json:"task,omitempty"`
	DryRun bool   `json:"dryRun,omitempty"`
	By     string `json:"by,omitempty"`
}

// ExtractedContext is one value found, with the context record that holds it.
type ExtractedContext struct {
	Kind    string       `json:"kind"`
	Value   string       `json:"value"`
	Rule    string       `json:"rule,omitempty"`
	Line    int          `json:"line,omitempty"`
	Col     int          `json:"col,omitempty"`
	Context *data.Record `json:"context,omitempty"`
	Created bool         `json:"created,omitempty"`
}

// ContextExtractResult is what context.extract returns.
type ContextExtractResult struct {
	Target     string             `json:"target"`
	TargetKind string             `json:"targetKind"`
	Source     *core.Ref          `json:"source,omitempty"`
	Task       string             `json:"task,omitempty"`
	Pane       string             `json:"pane,omitempty"`
	DryRun     bool               `json:"dryRun,omitempty"`
	Items      []ExtractedContext `json:"items"`
	Found      int                `json:"found"`
	Created    int                `json:"created"`
	Related    int                `json:"related"`
	Notes      []string           `json:"notes,omitempty"`
}

// LoadContextRules is the bundled rules with dir's context_rules.json laid
// over them, {{nouns}} filled with every kind reg registers. The rule set is
// never nil; the error names what in the user's file did not load.
func LoadContextRules(dir string, reg *data.Registry) (*contextitems.Ruleset, error) {
	f := contextitems.DefaultRuleFile()
	var errs []error
	if dir != "" {
		raw, err := os.ReadFile(filepath.Join(dir, ContextRulesFile))
		switch {
		case err == nil:
			layered, lerr := contextitems.LayerJSON(f, raw)
			if lerr != nil {
				errs = append(errs, fmt.Errorf("%s: %w", ContextRulesFile, lerr))
			}
			f = layered
		case !errors.Is(err, os.ErrNotExist):
			errs = append(errs, err)
		}
	}
	if f.Vars == nil {
		f.Vars = map[string]string{}
	}
	f.Vars["nouns"] = nounAlternation(f.Vars["nouns"], reg)
	rs, err := contextitems.Compile(f)
	if err != nil {
		errs = append(errs, fmt.Errorf("%s: %w", ContextRulesFile, err))
	}
	reg.SetEnumSource(ContextKindsSource, rs.Kinds())
	return rs, errors.Join(errs...)
}

// nounAlternation is a regexp alternation of base's words and every kind reg
// registers, longest first.
func nounAlternation(base string, reg *data.Registry) string {
	words := strings.Split(base, "|")
	for _, s := range reg.List() {
		words = append(words, regexp.QuoteMeta(s.Kind))
	}
	words = slices.DeleteFunc(words, func(w string) bool { return w == "" })
	sort.Slice(words, func(i, j int) bool {
		if len(words[i]) != len(words[j]) {
			return len(words[i]) > len(words[j])
		}
		return words[i] < words[j]
	})
	return strings.Join(slices.Compact(words), "|")
}

// SystemClipboardText reads the system clipboard (pbpaste on macOS, else
// the first of wl-paste, xclip and xsel that is installed).
func SystemClipboardText() (string, error) {
	for _, argv := range [][]string{{"pbpaste"}, {"wl-paste", "-n"}, {"xclip", "-selection", "clipboard", "-o"}, {"xsel", "--clipboard", "--output"}} {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		if out, err := exec.Command(argv[0], argv[1:]...).Output(); err == nil {
			return string(out), nil
		}
	}
	return "", errors.New("no clipboard reader found (pbpaste, wl-paste, xclip or xsel)")
}

// Extract implements context.extract.
func (c *ContextTools) Extract(ctx context.Context, actor core.Actor, args ContextExtractArgs) (*ContextExtractResult, error) {
	if c == nil || c.store == nil {
		return nil, errors.New("store is nil")
	}
	target := strings.TrimSpace(args.Target)
	if target == "" {
		return nil, errors.New("target is required: clipboard, a record ref (kind:id) or a path")
	}
	rs := c.Rules
	res := &ContextExtractResult{Target: target, DryRun: args.DryRun, Pane: strings.TrimSpace(args.Pane), Items: []ExtractedContext{}}
	if rs == nil {
		var err error
		if rs, err = LoadContextRules(c.ConfigDir, c.store.Registry()); err != nil {
			res.Notes = append(res.Notes, err.Error())
		}
	}
	src, err := c.resolveExtractTarget(ctx, target)
	if err != nil {
		return nil, err
	}
	res.TargetKind, res.Notes = src.kind, append(res.Notes, src.notes...)
	res.Task = c.extractTask(args, src)

	found := contextitems.Extract(src.text, contextitems.Options{Rules: rs, BaseDir: src.baseDir, Source: src.kind, KeepLines: src.keepLines})
	if !args.DryRun && src.path != "" {
		// The file or directory is a context record of its own: the source
		// its items relate from.
		self, _, err := c.storeExtracted(actor, rs, src, contextitems.Item{Kind: src.kind, Value: src.path, Canon: rs.CanonKey(src.kind, src.path)}, res)
		if err != nil {
			return nil, err
		}
		ref := self.Ref()
		src.ref = &ref
	}
	res.Source = src.ref
	for _, it := range found {
		if masked := panesearch.MaskSecrets(it.Value); masked != it.Value {
			it.Value, it.Canon = masked, "" // the key is made from the masked value
		}
		out := ExtractedContext{Kind: it.Kind, Value: it.Value, Rule: it.Rule, Line: it.Line, Col: it.Col}
		if !args.DryRun {
			rec, made, err := c.storeExtracted(actor, rs, src, it, res)
			if err != nil {
				return nil, err
			}
			out.Context, out.Created = rec, made
		}
		res.Items = append(res.Items, out)
	}
	res.Found = len(res.Items)
	return res, nil
}

// extractTask is the task the results belong to: the argument, else the
// pane's task.
func (c *ContextTools) extractTask(args ContextExtractArgs, src extractSource) string {
	if t := strings.TrimSpace(args.Task); t != "" {
		return t
	}
	if p := strings.TrimSpace(args.Pane); p != "" {
		if rec, err := c.store.Get(paneRef(p)); err == nil {
			if ref, ok := rec.RefField("task"); ok && ref.Kind == data.KindTask {
				return ref.ID
			}
		}
	}
	return ""
}

// storeExtracted is it's context record (found by its canonical key, else
// created) with the context relations from the source, the task and the
// pane, each written once.
func (c *ContextTools) storeExtracted(actor core.Actor, rs *contextitems.Ruleset, src extractSource, it contextitems.Item, res *ContextExtractResult) (*data.Record, bool, error) {
	canon := it.Canon
	if canon == "" {
		canon = rs.CanonKey(it.Kind, it.Value)
	}
	var rec *data.Record
	made := false
	if recs, err := c.store.FindContextByCanonKey(canon); err == nil && len(recs) > 0 {
		rec = &recs[0]
	} else {
		fields := map[string]any{
			"title": extractedTitle(it), "value": it.Value, "contextKind": it.Kind,
			"source": src.kind, "canonKey": canon, data.ContextOccurrencesField: 1,
		}
		for k, v := range map[string]any{"language": it.Language, "line": it.Line, "col": it.Col} {
			if v != "" && v != 0 {
				fields[k] = v
			}
		}
		if res.Task != "" {
			fields["task"] = taskRef(res.Task)
		}
		if res.Pane != "" {
			fields["pane"] = paneRef(res.Pane)
		}
		created, _, err := c.store.Create(data.CreateInput{Kind: data.KindContext, Fields: fields}, actor)
		if err != nil {
			return nil, false, err
		}
		rec, made = created, true
		res.Created++
	}
	froms := []*core.Ref{src.ref}
	if res.Task != "" {
		t := taskRef(res.Task)
		froms = append(froms, &t)
	}
	if res.Pane != "" {
		p := paneRef(res.Pane)
		froms = append(froms, &p)
	}
	for _, from := range froms {
		if from == nil || *from == rec.Ref() {
			continue
		}
		added, err := c.relateOnce(*from, rec.Ref(), actor)
		if err != nil {
			return nil, false, err
		}
		if added {
			res.Related++
		}
	}
	return rec, made, nil
}

// relateOnce writes from -context-> to unless it is there.
func (c *ContextTools) relateOnce(from, to core.Ref, actor core.Actor) (bool, error) {
	rels, err := c.store.Related(from, data.RelContext, data.Outgoing)
	if err != nil {
		return false, err
	}
	if slices.ContainsFunc(rels, func(r data.Relation) bool { return r.From == from && r.To == to }) {
		return false, nil
	}
	_, _, err = c.store.Relate(data.RelateInput{From: from, Kind: data.RelContext, To: to}, actor)
	return err == nil, err
}

// extractedTitle is a new record's title: the item's label, a code
// snippet's first line, else its value.
func extractedTitle(it contextitems.Item) string {
	if t := strings.TrimSpace(it.Label); t != "" {
		return t
	}
	if strings.Contains(it.Value, "\n") {
		return data.CodeContextTitle(it.Value, it.Language)
	}
	return it.Value
}

// extractSource is a resolved target: the text to extract from and what
// it came from.
type extractSource struct {
	kind    string
	text    string
	ref     *core.Ref // the record, for a record target
	path    string    // the file or directory, for a path target
	baseDir string
	// keepLines: the text is not terminal output (a record's properties,
	// a file), so lines are not joined as soft-wrapped.
	keepLines bool
	notes     []string
}

// resolveExtractTarget reads target: the clipboard, a record (kind:id of a
// registered noun), a file or directory, else the text itself.
func (c *ContextTools) resolveExtractTarget(ctx context.Context, target string) (extractSource, error) {
	if strings.EqualFold(target, ExtractTargetClipboard) {
		read := c.Clipboard
		if read == nil {
			read = SystemClipboardText
		}
		text, err := read()
		if err != nil {
			return extractSource{}, err
		}
		return extractSource{kind: ExtractFromClipboard, text: text}, nil
	}
	if kind, id, ok := strings.Cut(target, ":"); ok && id != "" {
		if _, registered := c.store.Registry().Get(kind); registered {
			if rec, err := c.store.Get(core.Ref{Kind: kind, ID: id}); err == nil && rec != nil {
				ref := rec.Ref()
				text := recordText(*rec)
				if c.CapturedText != nil {
					if captured, ok := c.CapturedText(ctx, ref); ok {
						text += "\n" + captured
					}
				}
				return extractSource{kind: ExtractFromRecord, text: text, ref: &ref, keepLines: true}, nil
			}
		}
	}
	if p := expandTargetPath(target); p != "" {
		if fi, err := os.Stat(p); err == nil {
			if fi.IsDir() {
				return dirSource(p), nil
			}
			return fileSource(p), nil
		}
	}
	return extractSource{kind: ExtractFromText, text: target}, nil
}

// recordText is every text property of rec: each string value (and each
// string in a list) of its fields, local overrides included, in name order.
func recordText(rec data.Record) string {
	fields := rec.MergedFields()
	names := make([]string, 0, len(fields))
	for name := range fields {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, name := range names {
		switch v := fields[name].(type) {
		case string:
			b.WriteString(v + "\n")
		case []any:
			for _, e := range v {
				if s, ok := e.(string); ok {
					b.WriteString(s + "\n")
				}
			}
		case []string:
			b.WriteString(strings.Join(v, "\n") + "\n")
		}
	}
	return b.String()
}

// expandTargetPath is target as an absolute path (~ expanded).
func expandTargetPath(target string) string {
	p := target
	if rest, ok := strings.CutPrefix(p, "~"); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
		home, err := os.UserHomeDir()
		if err != nil {
			return ""
		}
		p = home + rest
	}
	abs, err := filepath.Abs(p)
	if err != nil {
		return ""
	}
	return abs
}

// fileSource is a file's text: its first maxExtractFileBytes (a binary file
// gives none).
func fileSource(p string) extractSource {
	src := extractSource{kind: ExtractFromFile, path: p, baseDir: filepath.Dir(p), keepLines: true}
	text, note := readTextFile(p, maxExtractFileBytes)
	src.text = text
	if note != "" {
		src.notes = append(src.notes, note)
	}
	return src
}

// dirSource is a directory's text: its entries' paths (one level, not
// recursive) and the text of its regular files, bounded (see
// maxExtractDirFiles, maxExtractDirBytes). A tree is never walked: each
// subdirectory is a dir item, which can be extracted in turn.
func dirSource(p string) extractSource {
	src := extractSource{kind: ExtractFromDir, path: p, baseDir: p, keepLines: true}
	entries, err := os.ReadDir(p)
	if err != nil {
		src.notes = append(src.notes, err.Error())
		return src
	}
	var b strings.Builder
	read, budget := 0, maxExtractDirBytes
	for _, e := range entries {
		full := filepath.Join(p, e.Name())
		b.WriteString(full + "\n")
		if !e.Type().IsRegular() {
			continue
		}
		if read >= maxExtractDirFiles || budget <= 0 {
			continue
		}
		text, note := readTextFile(full, min(maxExtractFileBytes, budget))
		if note != "" {
			src.notes = append(src.notes, note)
		}
		b.WriteString(text + "\n")
		read++
		budget -= len(text)
	}
	if n := countRegular(entries); n > read {
		src.notes = append(src.notes, fmt.Sprintf("%s: read %d of %d files (bounds: %d files, %d bytes; not recursive)", p, read, n, maxExtractDirFiles, maxExtractDirBytes))
	}
	src.text = b.String()
	return src
}

func countRegular(entries []os.DirEntry) int {
	n := 0
	for _, e := range entries {
		if e.Type().IsRegular() {
			n++
		}
	}
	return n
}

// readTextFile is the first limit bytes of p, or "" and a note for a file
// that cannot be read or holds binary data.
func readTextFile(p string, limit int) (string, string) {
	f, err := os.Open(p)
	if err != nil {
		return "", err.Error()
	}
	defer f.Close()
	buf := make([]byte, limit)
	n, err := io.ReadFull(f, buf)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", err.Error()
	}
	buf = buf[:n]
	if bytes.IndexByte(buf[:min(n, 8192)], 0) >= 0 {
		return "", p + ": binary, not read"
	}
	note := ""
	if n == limit {
		note = fmt.Sprintf("%s: read the first %d bytes", p, limit)
	}
	return string(buf), note
}

// runtimeCapturedText reads a record's captured screen from the pane
// runtime (records it holds no terminal for give none).
func runtimeCapturedText(rt PaneRuntime) func(context.Context, core.Ref) (string, bool) {
	return func(ctx context.Context, ref core.Ref) (string, bool) {
		snap, found, err := rt.Snapshot(ctx, ref.ID)
		if err != nil || !found {
			return "", false
		}
		return strings.Join(snap.Plain, "\n"), true
	}
}
