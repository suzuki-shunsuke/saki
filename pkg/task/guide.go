package task

import "strings"

// The flows, the skills whose instructions tasks are worked on with.
const (
	flowDevFlow  = "dev-flow"
	flowPRReview = "pr-review"
)

// The files of dev-flow holding the steps of the stages, printed by
// `saki skill show dev-flow <path>`.
const (
	guideOverview      = "steps/overview.md"
	guideDesign        = "steps/design.md"
	guideImplement     = "steps/implement.md"
	guideDecide        = "steps/decide.md"
	guideInvestigation = "steps/investigation.md"
	guideCleanup       = "steps/cleanup.md"
	guideProject       = "topics/project.md"
)

// The files of pr-review holding the steps of the stages, printed by
// `saki skill show pr-review <path>`.
const (
	guideReviewHandover = "steps/handover.md"
	guideReviewCleanup  = "shared/cleanup.md"
)

// GuideFile is a file of a flow, printed by `saki skill show <Flow> <Path>`.
type GuideFile struct {
	Flow string
	Path string
}

// Guide returns the file holding the steps of the stage that the type and the status of a task
// tell. It returns the zero value when they don't tell the stage (such as draft, blocked, and
// pending, and doing of a review) and when the task isn't worked on with a flow (an item). The
// core instructions of dev-flow have the same table for its tasks.
func Guide(typ, status string) GuideFile {
	flow, path := flowDevFlow, ""
	switch typ {
	case TypeImplementation:
		path = implementationGuide(status)
	case TypeInvestigation:
		path = investigationGuide(status)
	case TypeProject:
		path = projectGuide(status)
	case TypePRReview:
		flow, path = flowPRReview, reviewGuide(status)
	}
	if path == "" {
		return GuideFile{}
	}
	return GuideFile{Flow: flow, Path: path}
}

func reviewGuide(status string) string {
	switch status {
	case statusInReview:
		return guideReviewHandover
	case statusDone, statusCancel:
		return guideReviewCleanup
	}
	return ""
}

func investigationGuide(status string) string {
	switch {
	case status == statusDone, status == statusCancel:
		return guideCleanup
	case strings.HasPrefix(status, "agent-"), strings.HasPrefix(status, "human-"):
		return guideInvestigation
	}
	return ""
}

func projectGuide(status string) string {
	switch status {
	case ProjectNotStarted, ProjectInProgress, ProjectBlocked, ProjectWaiting:
		return guideProject
	case ProjectCompleted, ProjectCancelled:
		return guideCleanup
	}
	return ""
}

func implementationGuide(status string) string {
	switch status {
	case statusAgentOverview, statusHumanOverview:
		return guideOverview
	case statusAgentDesign, statusHumanDesign:
		return guideDesign
	case statusAgentImpl, statusHumanImpl:
		return guideImplement
	case statusHumanPR, statusHumanClose:
		return guideDecide
	case statusDone, statusCancel:
		return guideCleanup
	}
	return ""
}
