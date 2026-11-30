package harness

import "strings"

// WithModel applies the configured model selector to the launch command.
// Existing model options in the command are replaced before appending a prompt.
func (e Entry) WithModel(model string) Entry {
	flag := strings.TrimSpace(e.ModelFlag)
	if model == "" || flag == "" || len(e.Command) == 0 {
		return e
	}
	args := make([]string, 0, len(e.Command)+2)
	args = append(args, e.Command[0])
	rest := e.Command[1:]
	for len(rest) > 0 && rest[0] != "--" {
		switch {
		case rest[0] == flag && len(rest) > 1 && !strings.HasPrefix(rest[1], "-"):
			rest = rest[2:]
		case rest[0] == flag || strings.HasPrefix(rest[0], flag+"="):
			rest = rest[1:]
		default:
			args = append(args, rest[0])
			rest = rest[1:]
		}
	}
	args = append(args, flag, model)
	e.Command = append(args, rest...)
	return e
}
