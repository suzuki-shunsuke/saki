# Creating a Task

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Follow this for every task you create, whichever file told you to create it. Create task.yaml as "Writing task.yaml" in the core instructions says, and record the session as "Recording the Session" in steps/start.md says.

- `saki task create` sets `assignees` to a list of the one login `saki assignee` prints. This tells whose task a task is when tasks/ is shared with git. It applies to every task you create: a new task, a sub task, an investigation task, a task created from an investigation task or from Follow-ups, a task split off during design, and a task for a pull request that already exists
    - If the login can't be decided, `saki task create` leaves `assignees` empty with a warning. Tell the human in a sentence with the warning, and continue. Don't retry
- When you create a sub task, set the child's `parent` to the parent's task id (`--parent` of `saki task create`). The parent has no list of its children: they are found by their `parent`. Setting `parent` replaces the current parent
- When you create a task from an investigation task's Next Tasks, set both the investigation task's `derived_tasks` and the new task's `derived_from`. Distinguish these from sub tasks (one task split per pull request). Don't set them for a task created from an investigation task's Follow-ups: like a task created from an implementation task's Follow-ups, it is linked by the id written in the original task's Follow-ups and by the original task written in its Background

## Task ID

When you create a task, decide its task id yourself and create `tasks/<task id>/` without asking the human to confirm it.
Humans almost always accepted the proposed id as it was, and asking only made the agent stop before writing the overview.
This applies to every task you create: a new task, a sub task, an investigation task, a task created from an investigation task or from Follow-ups, a task split off during design, and a task for a pull request that already exists.

- Choose an id that no directory in tasks/ already uses
- Keep it short and make it tell what the task is
- Follow the naming of the existing tasks in tasks/ (e.g. a prefix with the product name, the separator)
- When you ask the human to approve the overview, show the task id with it, so that the human can ask for another id there. That is the approval in step 1 of Steps, in step 1 of investigation tasks, and in step 3 of "When a Pull Request Already Exists" in topics/existing-pr.md
