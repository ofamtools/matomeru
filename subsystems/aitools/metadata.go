package aitools

import "strings"

// definitionMetadata reads the catalog keys from a Markdown YAML header or
// the top-level assignments of a TOML agent or command.
func definitionMetadata(raw string) map[string]string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	metadata := map[string]string{}
	separator := "="
	if strings.TrimSpace(lines[0]) == "---" {
		separator = ":"
		lines = lines[1:]
	}
	for n, line := range lines {
		if line == "---" || (separator == "=" && strings.HasPrefix(line, "[")) {
			break
		}
		if strings.TrimLeft(line, " \t") != line {
			continue
		}
		key, value, ok := strings.Cut(line, separator)
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		switch key {
		case "name", "description", "modes", "agents":
			metadata[key] = metadataValue(strings.TrimSpace(value), lines[n+1:], separator == ":")
		}
	}
	return metadata
}

func metadataValue(value string, following []string, yaml bool) string {
	if yaml && (value == "" || strings.Contains("|>", value[:1])) {
		var lines []string
		for _, line := range following {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				if trimmed == line {
					break
				}
				lines = append(lines, strings.TrimSpace(strings.TrimPrefix(trimmed, "- ")))
			}
		}
		if value == "" {
			return strings.Join(lines, ", ")
		}
		return strings.Join(lines, " ")
	}
	return strings.Trim(value, "\"'")
}

func listMetadata(value string) []string {
	var out []string
	for item := range strings.SplitSeq(strings.Trim(value, "[]"), ",") {
		if item = strings.Trim(strings.TrimSpace(item), "\"'"); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// definitionSummary provides a short description for Markdown without one in its header.
func definitionSummary(raw string) string {
	header := false
	for i, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "---" {
			if i == 0 || header {
				header = !header
			}
			continue
		}
		if !header && line != "" && !strings.HasPrefix(line, "#") {
			runes := []rune(line)
			return string(runes[:min(len(runes), 300)])
		}
	}
	return ""
}
