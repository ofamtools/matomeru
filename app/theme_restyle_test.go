package app

import (
	"slices"
	"strings"
	"testing"

	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui/themecheck"
)

// TestThemeChangeRestylesEveryFrame renders three representative frames (a
// project page with the work gutter, the code viewer with a highlight and a
// visual selection, the Settings form modal) under two themes: every colour
// a frame holds is one of the theme's own colours, and the frames' colours
// change with the theme.
func TestThemeChangeRestylesEveryFrame(t *testing.T) {
	themes := []string{"ochazuke-dark", "ochazuke-light"}
	colours := map[string]map[string][]string{}
	for _, name := range themes {
		frames := map[string]string{}

		a, d := openProjectTabOnNav(t, "tasks")
		setAppSetting(a, SetTheme, name)
		frames["project"] = redraw(d)
		a.Shell.State = a.settingsOpen(a.State(), core.Command{}).State
		frames["form"] = redraw(d)
		checkFrames(t, a, name, frames)

		ca, cd, src := setupCodeViewerApp(t)
		setAppSetting(ca, SetTheme, name)
		cd.Keys("2")
		runCodeOpen(t, ca, cd, map[string]any{"file": src, "startLine": 5, "endLine": 7, "label": "Caller hunk"})
		cd.Keys("j", "V", "j")
		code := map[string]string{"code": redraw(cd)}
		checkFrames(t, ca, name, code)
		frames["code"] = code["code"]
		for surface, want := range map[string]string{"project": "○ Child", "form": "ui.theme", "code": "func Process"} {
			if plain := ansiRe.ReplaceAllString(frames[surface], ""); !strings.Contains(plain, want) {
				t.Fatalf("%s under %s does not show %q:\n%s", surface, name, want, plain)
			}
		}

		colours[name] = map[string][]string{}
		for surface, frame := range frames {
			colours[name][surface] = themecheck.FrameColours(frame)
		}
	}
	for surface := range colours[themes[0]] {
		if slices.Equal(colours[themes[0]][surface], colours[themes[1]][surface]) {
			t.Errorf("%s: the same colours under %s and %s: %q", surface, themes[0], themes[1], colours[themes[0]][surface])
		}
	}
}

// redraw draws the screen again (a resize message drops the shell's cached
// view) and returns it with its escape codes.
func redraw(d *Driver) string {
	d.Send(resize(d.App.Shell.W, d.App.Shell.H))
	return d.App.Shell.View().Content
}

func checkFrames(t *testing.T, a *App, name string, frames map[string]string) {
	t.Helper()
	if a.Shell.Theme.Name != name {
		t.Fatalf("theme = %q, want %q", a.Shell.Theme.Name, name)
	}
	for surface, frame := range frames {
		if len(themecheck.FrameColours(frame)) == 0 {
			t.Errorf("%s under %s: no colours drawn", surface, name)
		}
		if foreign := themecheck.ForeignColours(frame, a.Shell.Theme); len(foreign) > 0 {
			t.Errorf("%s under %s: colours outside the theme: %q", surface, name, foreign)
		}
	}
}
