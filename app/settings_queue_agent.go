package app

import (
	"cmp"
	"strings"

	"ofam.dev/matomeru/data"
	"ofam.dev/ochazuke/core"
)

const SetQueueShowAgentChip = "queue.showAgentChip"

func queueAgentChipSetting() core.ParamSpec {
	return core.ParamSpec{Name: SetQueueShowAgentChip, Type: core.ParamBool, Default: true, Description: "show the profile, prompt segment and approval mode on each queue"}
}

func (a *App) queueAgentChips(snap queueSnapshot) map[string]string {
	if !a.cfg.Settings.Bool(SetQueueShowAgentChip, true) {
		return nil
	}
	chips := make(map[string]string, len(snap.queues))
	for _, q := range snap.queues {
		profile, segment, mode := "—", "—", data.QueueApprovalAutonomous
		if rec := snap.queueRecord(q.Name); rec != nil {
			profile = cmp.Or(strings.TrimSpace(rec.Text(data.FieldQueueAgentProfile)), profile)
			segment = cmp.Or(strings.TrimSpace(rec.Text(data.FieldQueuePromptSegment)), segment)
			mode = cmp.Or(strings.TrimSpace(rec.Text(data.FieldQueueApprovalMode)), mode)
		}
		chips[q.Name] = strings.Join([]string{profile, segment, mode}, " · ")
	}
	return chips
}
