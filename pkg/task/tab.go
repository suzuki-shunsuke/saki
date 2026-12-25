package task

// NewTaskTabLabel is the label of the herdr tab of a session started from the new task form of
// saki serve, whose task isn't decided yet.
const NewTaskTabLabel = "new task"

// TabLabel returns the label of the herdr tab of the sessions of the task with the task id id.
// saki serve finds the tab of a task by it.
func TabLabel(id string) string {
	return "task " + id
}
