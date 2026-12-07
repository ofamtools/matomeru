package filesystem

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"ofam.dev/matomeru/ext/exec"
)

// ExecRunner opens a target by running its exact argument vector. A runner
// may implement RunInteractive([]string) error for terminal handlers.
type ExecRunner interface {
	Run(argv []string) error
}

// FileHandler describes one matching handler and the exact command it runs.
type FileHandler struct {
	id, label string
	argv      []string
	terminal  bool
}

func (o FileHandler) ID() string     { return o.id }
func (o FileHandler) Label() string  { return o.label }
func (o FileHandler) Argv() []string { return slices.Clone(o.argv) }
func (o FileHandler) Terminal() bool { return o.terminal }

// FileHandle describes a resolved local path or URL.
type FileHandle struct {
	uri, localPath, mediaKind string
	err                       error
}

// Handle resolves a URI or a file path relative to the current directory.
func Handle(uri string) FileHandle { return HandleAt(uri, "", "") }

// HandleAt resolves paths relative to baseDir, and ~ relative to home.
// Empty values use the working directory and user's home, respectively.
func HandleAt(uri, baseDir, home string) FileHandle {
	uri = strings.TrimSpace(uri)
	local, err := localPath(uri)
	if err != nil {
		return FileHandle{uri: uri, err: err}
	}
	if local == "" {
		return FileHandle{uri: uri, mediaKind: "url"}
	}
	if local == "~" || strings.HasPrefix(local, "~/") {
		if home == "" {
			home, err = os.UserHomeDir()
			if err != nil {
				return FileHandle{uri: uri, err: err}
			}
		}
		local = filepath.Join(home, strings.TrimPrefix(strings.TrimPrefix(local, "~"), "/"))
	}
	if !filepath.IsAbs(local) {
		local = filepath.Join(baseDir, local)
	}
	local, err = filepath.Abs(local)
	if err != nil {
		return FileHandle{uri: uri, err: err}
	}
	media := handlerRules.MediaKinds[strings.ToLower(filepath.Ext(local))]
	if media == "" {
		media = "file"
	}
	if info, err := os.Stat(local); err == nil && info.IsDir() {
		media = "dir"
	}
	return FileHandle{uri: local, localPath: local, mediaKind: media}
}

func localPath(uri string) (string, error) {
	if uri == "" {
		return "", fmt.Errorf("filesystem: path or URL is required")
	}
	scheme, _, hasScheme := strings.Cut(uri, ":")
	if !hasScheme {
		return uri, nil
	}
	switch strings.ToLower(scheme) {
	case "http", "https":
		parsed, err := url.Parse(uri)
		if err != nil || parsed.Hostname() == "" {
			return "", fmt.Errorf("filesystem: invalid web URL %q", uri)
		}
		return "", nil
	case "file":
		parsed, err := url.Parse(uri)
		if err != nil || parsed.Path == "" || (parsed.Host != "" && !strings.EqualFold(parsed.Host, "localhost")) {
			return "", fmt.Errorf("filesystem: expected a local file URL: %q", uri)
		}
		return filepath.FromSlash(parsed.Path), nil
	}
	if strings.Contains(uri, "://") {
		return "", fmt.Errorf("filesystem: unsupported URL %q", uri)
	}
	return uri, nil
}

// URI returns the original web URL or the resolved absolute local path.
func (h FileHandle) URI() string { return h.uri }

// LocalPath returns the absolute path for local targets and "" for URLs.
func (h FileHandle) LocalPath() string { return h.localPath }

// MediaKind returns the configured kind of the target.
func (h FileHandle) MediaKind() string { return h.mediaKind }

// Err reports any error resolving the target.
func (h FileHandle) Err() error { return h.err }

// HandlersFor lists matching handlers in preference order.
func HandlersFor(uri string, opts ...HandlerOption) []FileHandler {
	return Handle(uri).Handlers(opts...)
}

// OptimalHandler returns the first matching handler.
func OptimalHandler(uri string, opts ...HandlerOption) (FileHandler, bool) {
	return Handle(uri).OptimalHandler(opts...)
}

// Launch runs the selected handler. An empty ID uses the first matching one.
func Launch(uri, handlerID string, opts ...HandlerOption) (FileHandler, error) {
	return Handle(uri).Launch(handlerID, opts...)
}

// Handlers lists matching handlers in preference order.
func (h FileHandle) Handlers(opts ...HandlerOption) []FileHandler {
	return h.handlers(resolveHandlerOptions(opts))
}

// OptimalHandler returns the first matching handler.
func (h FileHandle) OptimalHandler(opts ...HandlerOption) (FileHandler, bool) {
	if options := h.Handlers(opts...); len(options) != 0 {
		return options[0], true
	}
	return FileHandler{}, false
}

// Launch runs the selected handler and returns it even if launching fails.
// An empty ID uses the first matching handler.
func (h FileHandle) Launch(handlerID string, opts ...HandlerOption) (FileHandler, error) {
	if h.err != nil {
		return FileHandler{}, h.err
	}
	config := resolveHandlerOptions(opts)
	for _, handler := range h.handlers(config) {
		if handlerID != "" && handler.ID() != handlerID {
			continue
		}
		if runner, ok := config.runner.(interface{ RunInteractive([]string) error }); handler.terminal && ok {
			return handler, runner.RunInteractive(handler.Argv())
		}
		return handler, config.runner.Run(handler.Argv())
	}
	return FileHandler{}, fmt.Errorf("filesystem: no matching handler %q for %q", handlerID, h.uri)
}

// HandlerOption configures handler selection and launch.
type HandlerOption func(*handlerOptions)

type handlerOptions struct {
	binDir, editor, goos string
	runner               ExecRunner
}

// WithBinDir sets the directory searched for OFAM executables.
func WithBinDir(dir string) HandlerOption { return func(o *handlerOptions) { o.binDir = dir } }

// WithEditor overrides the EDITOR command used for text files.
func WithEditor(command string) HandlerOption {
	return func(o *handlerOptions) { o.editor = command }
}

// WithGOOS selects the OS-specific handler commands.
func WithGOOS(goos string) HandlerOption { return func(o *handlerOptions) { o.goos = goos } }

// WithExecRunner overrides how handler commands run.
func WithExecRunner(runner ExecRunner) HandlerOption {
	return func(o *handlerOptions) { o.runner = runner }
}

func resolveHandlerOptions(options []HandlerOption) handlerOptions {
	o := handlerOptions{editor: os.Getenv("EDITOR"), goos: runtime.GOOS, runner: processRunner{}}
	if home, err := os.UserHomeDir(); err == nil {
		o.binDir = filepath.Join(home, "bin")
	}
	for _, option := range options {
		option(&o)
	}
	if o.editor == "" {
		o.editor = "nvim"
	}
	if o.runner == nil {
		o.runner = processRunner{}
	}
	return o
}

type processRunner struct{}

func (processRunner) Run(argv []string) error {
	_, err := exec.Run(argv)
	return err
}

func (processRunner) RunInteractive(argv []string) error { return exec.RunInteractive(argv) }

//go:embed handlers.json
var handlersJSON []byte

var handlerRules = loadHandlerRules()

type handlerRule struct {
	ID         string              `json:"id"`
	Label      string              `json:"label"`
	Bin        string              `json:"bin"`
	MediaKinds []string            `json:"mediaKinds"`
	Argv       []string            `json:"argv"`
	ArgvByOS   map[string][]string `json:"argvByOS"`
	Terminal   bool                `json:"terminal"`
	Viewers    bool                `json:"viewers"`
}

type viewerRule struct {
	Bin        string   `json:"bin"`
	MediaKinds []string `json:"mediaKinds"`
	Extensions []string `json:"extensions"`
	Argv       []string `json:"argv"`
	Terminal   bool     `json:"terminal"`
}

type handlerTable struct {
	MediaKinds map[string]string `json:"mediaKinds"`
	Handlers   []handlerRule     `json:"handlers"`
	Viewers    []viewerRule      `json:"viewers"`
}

func loadHandlerRules() handlerTable {
	var rules handlerTable
	if err := json.Unmarshal(handlersJSON, &rules); err != nil {
		panic("subsystems/filesystem: handlers.json: " + err.Error())
	}
	return rules
}

func (h FileHandle) handlers(o handlerOptions) []FileHandler {
	if h.err != nil {
		return nil
	}
	dir := filepath.Dir(h.localPath)
	if h.mediaKind == "dir" {
		dir = h.localPath
	}
	args := map[string][]string{"uri": {h.uri}, "path": {h.localPath}, "dir": {dir}}
	var result []FileHandler
	for _, rule := range handlerRules.Handlers {
		if !slices.Contains(rule.MediaKinds, h.mediaKind) {
			continue
		}
		if rule.Viewers {
			result = append(result, o.viewers(h, rule, args)...)
			continue
		}
		command := rule.Argv
		if osArgv, ok := rule.ArgvByOS[o.goos]; ok {
			command = osArgv
		}
		if len(command) == 0 {
			continue
		}
		if rule.Bin != "" {
			bin := exec.Find(o.binDir, rule.Bin)
			if bin == "" {
				continue
			}
			args["bin"] = []string{bin}
		}
		if slices.Contains(command, "{editor}") {
			args["editor"] = editorArgv(o.editor)
		}
		if argv := expandArgv(command, args); len(argv) != 0 {
			result = append(result, FileHandler{id: rule.ID, label: rule.Label, argv: argv, terminal: rule.Terminal})
		}
	}
	return result
}

func (o handlerOptions) viewers(h FileHandle, rule handlerRule, args map[string][]string) []FileHandler {
	bins, _ := exec.DiscoverOFAMBinaries(o.binDir)
	installed := make(map[string]string, len(bins))
	for _, bin := range bins {
		installed[filepath.Base(bin)] = bin
	}
	ext := strings.ToLower(filepath.Ext(h.localPath))
	var result []FileHandler
	for _, viewer := range handlerRules.Viewers {
		if !slices.Contains(viewer.MediaKinds, h.mediaKind) ||
			(len(viewer.Extensions) != 0 && !slices.Contains(viewer.Extensions, ext)) {
			continue
		}
		bin := installed[viewer.Bin]
		if bin == "" && o.binDir != "" && !strings.HasPrefix(viewer.Bin, "o-") {
			bin, _ = exec.LookPath(filepath.Join(o.binDir, viewer.Bin))
		}
		if bin == "" {
			continue
		}
		id := rule.ID
		if len(result) != 0 {
			id += "/" + viewer.Bin
		}
		args["bin"] = []string{bin}
		if argv := expandArgv(viewer.Argv, args); len(argv) != 0 {
			result = append(result, FileHandler{id: id, label: rule.Label + " · " + viewer.Bin, argv: argv, terminal: viewer.Terminal})
		}
	}
	return result
}

func expandArgv(pattern []string, args map[string][]string) []string {
	argv := make([]string, 0, len(pattern))
	for _, part := range pattern {
		if key, ok := strings.CutPrefix(part, "{"); ok && strings.HasSuffix(key, "}") {
			values := args[strings.TrimSuffix(key, "}")]
			if len(values) == 0 {
				return nil
			}
			argv = append(argv, values...)
		} else {
			argv = append(argv, part)
		}
	}
	return argv
}

// editorArgv splits EDITOR into words without invoking a shell or expanding
// variables. A literal executable path takes precedence over word splitting.
func editorArgv(command string) []string {
	if _, err := exec.LookPath(command); err == nil {
		return []string{command}
	}
	var argv []string
	var word strings.Builder
	var quote rune
	started := false
	chars := []rune(command)
	for i := 0; i < len(chars); i++ {
		c := chars[i]
		switch {
		case c == '\\' && quote != '\'':
			if i+1 == len(chars) {
				return nil
			}
			next := chars[i+1]
			if quote == 0 || strings.ContainsRune("\\\"$`\n", next) {
				i++
				if next != '\n' {
					word.WriteRune(next)
					started = true
				}
			} else {
				word.WriteRune(c)
			}
		case quote != 0:
			if c == quote {
				quote = 0
			} else {
				word.WriteRune(c)
			}
		case c == '\'' || c == '"':
			quote, started = c, true
		case unicode.IsSpace(c):
			if started {
				argv = append(argv, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(c)
			started = true
		}
	}
	if quote != 0 {
		return nil
	}
	if started {
		argv = append(argv, word.String())
	}
	return argv
}
