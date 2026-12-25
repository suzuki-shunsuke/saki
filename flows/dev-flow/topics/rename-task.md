# Renaming a Task

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

The human may ask to change a task id at any time. When asked:

1. Confirm that no directory in tasks/ uses the new id
1. Rename `tasks/<old id>/` to `tasks/<new id>/`, and set `name` in task.yaml to the new id (`saki task set <new id> name <new id>`)
1. Search tasks/ for the old id and replace the references to it with the new id
    - In task.yaml: `parent` of the children (the tasks and child projects of a project, and the sub tasks of a task), the investigation task's `derived_tasks`, and the derived task's `derived_from`. Find the children with `saki task search --limit 0 parent:<old id>`: the result has the task itself too, so take only the tasks whose `parent` is the old id. Replace an id in a list with `saki task remove` and then `saki task add`, and a single value with `saki task set`
    - In a project's Checklist: don't edit it. After the rename, run `saki task update-project <project id>` for the project above the task, so that saki regenerates its row
    - In documents: ids written in other tasks' Follow-ups, and the original task's id and links to its documents in the Background of tasks created from Follow-ups or from an investigation task
1. If this session works on the task, set the herdr pane with `--old-id` as "Setting the herdr Pane" in steps/start.md says

Don't change anything outside tasks/, such as the branch, the worktree, or the pull request's title and body.
