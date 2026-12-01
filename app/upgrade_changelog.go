package app

import (
	"regexp"
	"strconv"
	"strings"
)

var changelogTagRe = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)`)
var changelogExactTagRe = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)

type changelogVersion [3]int

// parseChangelogVersion reads the leading vX.Y.Z of a version or heading text.
func parseChangelogVersion(s string) (changelogVersion, bool) {
	m := changelogTagRe.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return changelogVersion{}, false
	}
	var v changelogVersion
	for i := 0; i < 3; i++ {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func (a changelogVersion) after(b changelogVersion) bool {
	for i := 0; i < 3; i++ {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

// changelogBetween returns the CHANGELOG sections newer than the running
// version (exclusive) up to the installed version (inclusive), each under a
// "### <heading>" line. The "## Unreleased" section is included only when the
// installed build is not a tagged release. Equal versions give "".
func changelogBetween(raw, running, installed string) string {
	running, installed = strings.TrimSpace(running), strings.TrimSpace(installed)
	if strings.TrimPrefix(running, "v") == strings.TrimPrefix(installed, "v") {
		return ""
	}
	runV, runOK := parseChangelogVersion(running)
	instV, instOK := parseChangelogVersion(installed)
	tagged := changelogExactTagRe.MatchString(installed)

	var out []string
	var keep bool
	for _, line := range strings.Split(raw, "\n") {
		if strings.HasPrefix(line, "## ") {
			title := strings.TrimSpace(strings.TrimPrefix(line, "## "))
			if strings.EqualFold(title, "Unreleased") {
				keep = !tagged
			} else if v, ok := parseChangelogVersion(title); ok {
				if runOK {
					keep = v.after(runV) && (!instOK || !v.after(instV))
				} else {
					// Running version unknown: only the installed version's section.
					keep = instOK && v == instV
				}
			} else {
				keep = false
			}
			if keep {
				out = append(out, "### "+title)
			}
			continue
		}
		if keep {
			out = append(out, line)
		}
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}
