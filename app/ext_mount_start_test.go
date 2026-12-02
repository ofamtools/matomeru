package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"ofam.dev/matomeru/ext"
)

const fakeAINouns = `#!/bin/sh
case "$1" in
  catalog) printf '%s\n' '{"name":"o-ai","schemas":[{"kind":"ai.model","title":"Model","plural":"Models","fields":[{"name":"title","type":"string"}]},{"kind":"ai.agent","title":"Agent","plural":"Agents","fields":[{"name":"title","type":"string"}]}]}' ;;
  --version) printf '%s\n' 'o-ai 1.0' ;;
esac
`

func mountStartApp(t *testing.T, name, script string, mountOnStart bool) *App {
	t.Helper()
	a, _ := demo(t)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	a.opts.Extensions = ext.New(ext.Options{Tools: []string{name}})
	a.ext.Extensions = a.opts.Extensions
	a.opts.ExtensionDirs = []string{dir}
	if !mountOnStart {
		a.cfg.userSettings[SetExtensionsMountOnStart] = false
		a.reloadSettings()
	}
	stop := a.Start(func(tea.Msg) {})
	t.Cleanup(stop)
	a.WaitBackground()
	a.Shell.Update(wakeMsg())
	return a
}

func TestExtensionsMountOnStart(t *testing.T) {
	for _, on := range []bool{true, false} {
		a := mountStartApp(t, "o-ai", fakeAINouns, on)
		for _, kind := range []string{"ai.model", "ai.agent"} {
			if got := a.isExternalKind(kind); got != on {
				t.Errorf("mountOnStart=%v: %s mounted = %v", on, kind, got)
			}
		}
	}
}

func TestFailedCatalogAppearsInAbout(t *testing.T) {
	a := mountStartApp(t, "o-bad", "#!/bin/sh\ncase \"$1\" in\n  catalog) echo catalog exploded >&2; exit 3 ;;\n  --version) echo 'o-bad 1.0' ;;\nesac\n", true)
	about := FormatAboutMarkdown(a.BuildAboutInfo())
	if !strings.Contains(about, "Catalog failed:") || !strings.Contains(about, "catalog exploded") {
		t.Fatalf("About lacks the catalog failure:\n%s", about)
	}
}
