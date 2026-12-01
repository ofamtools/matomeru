package app

import "strings"

// Values of the outline.markdown setting.
const (
	OutlineMarkdownRendered    = "rendered"
	OutlineMarkdownRawOnCursor = "raw-on-cursor"
	OutlineMarkdownOff         = "off"
)

// outlineMarkdownMode is the effective outline.markdown value; an unknown
// value reads as the default.
func (a *App) outlineMarkdownMode() string {
	if a == nil || a.cfg == nil || a.cfg.Settings == nil {
		return OutlineMarkdownRendered
	}
	switch v := strings.ToLower(strings.TrimSpace(a.cfg.Settings.String(SetOutlineMarkdown, OutlineMarkdownRendered))); v {
	case OutlineMarkdownRawOnCursor, OutlineMarkdownOff:
		return v
	}
	return OutlineMarkdownRendered
}

// outlineLabelFormat returns the tree.Model LabelFormat and LabelFormatCursor
// the outline.markdown setting selects.
func (a *App) outlineLabelFormat() (format, cursor string) {
	switch a.outlineMarkdownMode() {
	case OutlineMarkdownOff:
		return "plain", ""
	case OutlineMarkdownRawOnCursor:
		return "markdown", "raw"
	}
	return "markdown", "rendered"
}
