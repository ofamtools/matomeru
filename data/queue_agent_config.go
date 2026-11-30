package data

import "ofam.dev/ochazuke/core"

const (
	FieldQueueAgentProfile         = "agentProfile"
	FieldQueuePromptSegment        = "promptSegment"
	FieldQueuePromptOverride       = "promptOverride"
	FieldQueueApprovalMode         = "approvalMode"
	FieldQueueDefaultWorkerProfile = "defaultWorkerProfile"

	QueueApprovalAutonomous = "autonomous"
	QueueApprovalOnly       = "approval_only"
)

func queueAgentFields() []FieldSpec {
	return []FieldSpec{
		str(FieldQueueAgentProfile, "agent_profiles id for a new agent started from this queue"),
		str(FieldQueuePromptSegment, "prompt_segments id for the queue handoff"),
		strFmt(FieldQueuePromptOverride, "text to prepend, or a template containing {{prompt}}", ShowFormatMarkdown),
		{Name: FieldQueueApprovalMode, Type: core.ParamString, Enum: []string{QueueApprovalAutonomous, QueueApprovalOnly}, Default: QueueApprovalAutonomous, Description: "queue approval mode"},
		str(FieldQueueDefaultWorkerProfile, "agent_profiles id for workers delegated by this queue"),
	}
}
