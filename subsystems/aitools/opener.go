package aitools

import (
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"ofam.dev/matomeru/ext/aitoolhost"
	"ofam.dev/matomeru/subsystems/values"
)

// OpenerSpec is one possible way to open an artifact.
type OpenerSpec struct {
	id, label string
	argv      []string
	terminal  bool
}

func (o OpenerSpec) ID() string     { return o.id }
func (o OpenerSpec) Label() string  { return o.label }
func (o OpenerSpec) Argv() []string { return slices.Clone(o.argv) }

type artifactTarget struct {
	uri, local, media string
}

func (s settings) artifactTarget(uri, base string) (artifactTarget, error) {
	uri = strings.TrimSpace(uri)
	if uri == "" {
		return artifactTarget{}, fmt.Errorf("aitools: enter an artifact path or URL")
	}
	if u, err := url.Parse(uri); err == nil && u.Scheme != "" {
		switch strings.ToLower(u.Scheme) {
		case "http", "https":
			if u.Hostname() == "" {
				return artifactTarget{}, fmt.Errorf("aitools: URL is missing its host")
			}
			return artifactTarget{uri: uri, media: "url"}, nil
		case "file":
			if u.Path == "" || (u.Host != "" && u.Host != "localhost") {
				return artifactTarget{}, fmt.Errorf("aitools: expected a local file URL")
			}
			uri = u.Path
		default:
			if strings.Contains(uri, "://") {
				return artifactTarget{}, fmt.Errorf("aitools: unsupported artifact URL scheme %q", u.Scheme)
			}
		}
	}
	local := resolvePath(s.home, base, uri)
	media := firstText(openers.MediaKinds[strings.ToLower(filepath.Ext(local))], "file")
	if info, err := os.Stat(local); err == nil && info.IsDir() {
		media = "dir"
	}
	return artifactTarget{uri: local, local: local, media: media}, nil
}

func (e *engine) OpenersFor(uri string) []OpenerSpec {
	target, err := e.cfg.artifactTarget(uri, "")
	if err != nil {
		return nil
	}
	return e.cfg.openersFor(target)
}

func (s settings) openersFor(target artifactTarget) []OpenerSpec {
	var result []OpenerSpec
	for _, rule := range openers.Openers {
		if !slices.Contains(rule.MediaKinds, target.media) {
			continue
		}
		if rule.Viewers {
			result = append(result, s.findViewers(target, rule)...)
		} else if opener, ok := s.commandOpener(target, rule); ok {
			result = append(result, opener)
		}
	}
	return result
}

func (s settings) commandOpener(target artifactTarget, rule openerRule) (OpenerSpec, bool) {
	argv := rule.Argv
	if osArgv, ok := rule.ArgvByOS[s.goos]; ok {
		argv = osArgv
	}
	if len(argv) == 0 {
		return OpenerSpec{}, false
	}
	params := target.params()
	switch argv[0] {
	case "{mtm}":
		params["mtm"] = aitoolhost.Find(s.binDir, "mtm")
		if params["mtm"] == "" {
			return OpenerSpec{}, false
		}
	case "{editor}":
		// A literal path takes precedence over a command followed by flags.
		editor := []string{s.editor}
		if !aitoolhost.Available(s.editor) {
			editor = strings.Fields(s.editor)
		}
		if len(editor) == 0 {
			return OpenerSpec{}, false
		}
		argv = append(editor, argv[1:]...)
	}
	return OpenerSpec{id: rule.ID, label: rule.Label, argv: expandArgv(argv, params), terminal: rule.Terminal}, true
}

func (s settings) findViewers(target artifactTarget, rule openerRule) []OpenerSpec {
	var result []OpenerSpec
	for _, viewer := range openers.Viewers {
		if !slices.Contains(viewer.MediaKinds, target.media) {
			continue
		}
		if len(viewer.Extensions) > 0 && !slices.Contains(viewer.Extensions, strings.ToLower(filepath.Ext(target.local))) {
			continue
		}
		bin := filepath.Join(s.binDir, viewer.Bin)
		if !aitoolhost.Available(bin) {
			continue
		}
		id := rule.ID
		if len(result) > 0 {
			id += "/" + viewer.Bin
		}
		params := target.params()
		params["bin"] = bin
		result = append(result, OpenerSpec{
			id: id, label: rule.Label + " · " + viewer.Bin, argv: expandArgv(viewer.Argv, params), terminal: viewer.Terminal,
		})
	}
	return result
}

func (t artifactTarget) params() map[string]string {
	dir := filepath.Dir(t.local)
	if t.media == "dir" {
		dir = t.local
	}
	return map[string]string{"uri": t.uri, "path": t.local, "dir": dir, "name": filepath.Base(t.local)}
}

func expandArgv(pattern []string, params map[string]string) []string {
	argv := make([]string, len(pattern))
	for i, part := range pattern {
		if key, ok := strings.CutPrefix(part, "{"); ok && strings.HasSuffix(key, "}") {
			part = params[strings.TrimSuffix(key, "}")]
		}
		argv[i] = part
	}
	return argv
}

func (e *engine) Open(ref values.Ref, openerID string) (OpenerSpec, error) {
	artifact, openerID, err := e.resolveOpen(ref, openerID)
	if err != nil {
		return OpenerSpec{}, err
	}
	for _, opener := range e.OpenersFor(artifact.Field("uri").DisplayText()) {
		if openerID == "" || opener.ID() == openerID {
			return opener, e.cfg.open(opener)
		}
	}
	return OpenerSpec{}, fmt.Errorf("aitools: no matching opener for %s", artifact.Ref())
}

func (e *engine) resolveOpen(ref values.Ref, openerID string) (values.Record, string, error) {
	rec, err := e.Load(ref)
	if err != nil {
		return rec, "", err
	}
	switch ref.Kind {
	case ArtifactKind:
		return rec, openerID, nil
	case OpenerKind:
		artifact, _ := rec.Field("artifact").AsRef()
		openerID = firstText(openerID, rec.Field("openerId").DisplayText())
		rec, err := e.Load(artifact)
		return rec, openerID, err
	default:
		return rec, "", fmt.Errorf("aitools: %s is not an artifact or opener", ref)
	}
}

func (s settings) open(opener OpenerSpec) error {
	if s.exec != nil {
		return s.exec.Run(opener.Argv())
	}
	return aitoolhost.Open(s.mtm, opener.Argv(), opener.terminal)
}
