# Cleaning Up a Finished Task

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Follow `shared/cleanup.md` to remove the task's worktrees and close the herdr pane the session runs in. It says when to clean up and what to do.
This applies to implementation tasks, investigation tasks, and projects alike. The rules below are those of dev-flow, in addition to that file.

- If the task is a sub task (its `parent` is a task which isn't a project), update the parent as `topics/sub-tasks.md` says before running the command, which closes the pane
- "Nothing is left for the human to decide or answer" means that the Next Action is "None (done)" or "None (cancelled)", and deciding which Follow-ups become tasks and creating them are finished
- Going on to work on another task includes writing the overview of a task derived from an investigation task
- For a project and an item, read `done` and `cancel` as `completed` and `cancelled`, and read the condition on the Next Action as "nothing is left for the human to decide or answer in this session", because they have no Next Action. A project's session is also cleaned up once it has created and linked the children of the Checklist (step 4 of "The Flow of a Project" in topics/project.md), with the same conditions except the first. While the project runs, saki regenerates it as its children are updated. A project and an item create no worktree
