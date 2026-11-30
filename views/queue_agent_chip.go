package views

func appendQueueAgentChip(line *spanLine, chip string) {
	if chip != "" {
		line.write("  ["+chip+"]", "muted")
	}
}
