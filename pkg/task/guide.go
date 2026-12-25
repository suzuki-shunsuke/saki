package task

import "strings"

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

// Guide returns the path of the file of dev-flow holding the steps of the stage that the type
// and the status of a task tell. It returns "" when they don't tell the stage (draft, blocked,
// and pending) and when the task isn't worked on with dev-flow (a review of pr-review and an
// item). The core instructions of dev-flow have the same table.
func Guide(typ, status string) string {
	switch typ {
	case TypeImplementation:
		return implementationGuide(status)
	case TypeInvestigation:
		return investigationGuide(status)
	case TypeProject:
		return projectGuide(status)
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
