# Drafting a Task for Later

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

When you create a task from the approved Next Tasks of an investigation task, from the Follow-ups chosen in step 3 of "Investigation Tasks" in steps/investigation.md or in step 4 of Steps, or for a row of a project's Checklist (step 4 of "The Flow of a Project" in topics/project.md), you are in another task's session.
Create the task as a draft and stop there: writing the overview's review and approval into this session would leave the new task's design in another task's session, and the new task's own session would lack it.
The new task is started later in its own session.

This doesn't apply to sub tasks or to a task split off during design (see "Document Layout" in the core instructions).

In the original task's session (for a child project, follow "Nested Projects" in topics/project.md instead of steps 1 and 2 below, and then steps 3 and 4):

1. Decide the task id as "Task ID" in topics/create-task.md says, create task.yaml with `saki task create` (see "Writing task.yaml" in the core instructions), and generate the documents from the templates
    - Set `type` to `implementation`, or to `investigation` if deciding what to do needs investigation, whichever way the task is created
    - For a row of a project's Checklist, set `parent` to the project id, and write the project in Background. After writing the documents, run `saki task update-project <project id>` (see "Linking a Task to a Project" in topics/project.md)
    - Record this session in the draft's `parent_session` with `saki task set-session --parent-session <task id>` (see "Recording the Session" in steps/start.md). Leave its `session` empty: it is the session the draft is started in later
    - Set `status` to `draft` (the default of `saki task create`): nobody works on it until it is started in its own session
    - Write the short description, `assignees`, and the other fields as "Short Description" in the core instructions and "task.yaml" in the core instructions say
1. Write only what is known in this session in the overview: What / Why / Out of Scope / Background, and for an investigation task also Scope, and the Questions and Done When in What. Don't guess: leave What or Why empty if it isn't known, and don't add the other sections of an implementation task without something to write. In an investigation task, keep all the headings of the template, and leave empty only those you know nothing about. For an implementation task, follow "Writing the Overview" in steps/overview.md, and for an investigation task, what "1. Settle the Investigation's Direction (Human Approves)" in steps/investigation.md says to write in each section
    - In Background, write which task it came from
    - Write the open questions known in this session in Open Questions for an implementation task. An investigation task's template has no Open Questions, so write them as candidate Questions
    - Create details.md, and record how the task came about (which task and which Next Task or Follow-up it came from, what the human said or decided about it) and what you ran to verify the claims you wrote (see "Verify Before Writing" in the core instructions)
    - Don't write User-Facing Changes, Internal Details, and Code Changes (Findings and after for an investigation task). Write details already known in details.md
1. Don't ask the human to approve the draft, and don't open a pane for it. "Work on each task in its own herdr pane" is about starting work on a task, and creating a draft is not starting it. Leave the herdr pane alone (see "Setting the herdr Pane" in steps/start.md)
1. Tell the human the ids of the tasks you created, and that each is started by opening its session from `saki serve`

Then the original task continues its own flow: an investigation task is set to `done`, and a task in step 4 continues to the merge.

A draft of a child project starts from step 1 of "The Flow of a Project" in topics/project.md in its own session (see "Nested Projects" in topics/project.md).
