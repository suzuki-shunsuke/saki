# Starting the Flow

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Start this flow when a human asks for an implementation, even if the skill is not explicitly invoked.

However, do not start it for small changes that need no design, such as typo fixes, dependency updates, or fixes of a few lines.
If a human judges it necessary and explicitly invokes the skill, start the flow regardless of the size of the change.

1. Look in tasks/ for a task corresponding to the request. Skip tasks whose `type` is `pr-review`: they are reviews of pull requests created by others, handled by the pr-review flow (`saki skill show pr-review`), not this flow. Also skip projects (`type: project`), unless the human asks about a project
1. If there is none, create task.yaml with `saki task create --status agent-overview`, record this session in its `session` if this pane is dedicated to the task (see "Recording the Session"), and generate the task documents from the templates before writing any code, write Background / What / Why / Scope / Out of Scope, and ask the human for a review (start from step 1 of Steps). If the request is too vague to write these, ask what they want implemented
    - Decide the task id and create the task as "Creating a Task" in topics/create-task.md says
    - If what to do (What) is not yet decided and investigation or organizing information is needed to decide it, start an investigation task (see "Investigation Tasks" in steps/investigation.md)
    - If a pull request already exists and you bring it into the flow, follow "When a Pull Request Already Exists" in topics/existing-pr.md instead: the task is created with another `status`
    - If the human asks to create a project, follow "Projects" in topics/project.md instead
1. If there is one, determine the progress from task.yaml's `type` and `status`, the Next Action at the top of the task's `README.md`, which sections are filled in, and the decision log in details.md, and resume from the next step. A project and an item have no Next Action: use `status`, `status_detail`, and details.md instead. Name the herdr tab after the task (see "Naming the herdr Tab"). If this pane is dedicated to the task, record this session in its `session` unless it is already there (see "Recording the Session"): this also covers resuming the task after the human ran `/clear` in the pane
    - If the work needs the task's worktree and it no longer exists (it was removed by "Cleaning Up a Finished Task" in steps/cleanup.md, for example when a cancelled task is resumed), create it again from the task's branch and record its path in `worktrees` of task.yaml (see "Recording the Worktree" in steps/implement.md)

Work on each task in its own herdr pane.

- If your prompt contains "This pane is dedicated to this task. Don't open another pane.", you are already in that pane: proceed here without opening another pane
- Otherwise, open a new pane in herdr, start Claude Code there, and give it the prompt `Run "saki skill show dev-flow", then "saki skill show dev-flow steps/start.md" in a separate command, and follow the instructions. This pane is dedicated to this task. Don't open another pane.` followed by the request

## Naming the herdr Tab

`saki serve` creates the tab of a task started from its new task form with the label `new task`, because the task id isn't decided yet.
Once the task id is decided, rename that tab to `task <task id>`, the same label `saki serve` gives the tab of a session started with a task's open button, so that the tabs of tasks running in parallel can be told apart.

- Only an agent whose prompt contains "This pane is dedicated to this task. Don't open another pane." does this. An agent that opens another pane for the task leaves its own tab alone
- Do it once, when the id of the task this session works on is decided: when you decide the task id of a new task (before creating `tasks/<task id>/`), or when you find the task to resume in tasks/
- Don't do it for a task you create for another task, such as a sub task, a task derived from an investigation task, a task created from Follow-ups, a task split off during design, or a task or child project created for a row of a project's Checklist. The tab belongs to the task this session works on
- Rename the tab only when the environment variable `HERDR_TAB_ID` is set and the tab's current label is exactly `new task`. Otherwise do nothing and say nothing about it. Any other label was given by `saki serve`, the human, or another task, so don't overwrite it

```sh
herdr tab get "$HERDR_TAB_ID" # the current label is result.tab.label
herdr tab rename "$HERDR_TAB_ID" "task <task id>"
```

- If `herdr` isn't found or returns an error, tell the human in a sentence and continue the task. Don't retry
- If the task id changes later in this session, and the tab still has the label `task <old task id>` you gave it in this session, rename it to `task <new task id>`. Don't rename a tab you didn't rename in this session, even if its label is `task <old task id>`. If you have moved your pane (see "Moving the Pane to the Repository's Workspace"), use the id of its tab now, `result.pane.tab_id` of `herdr pane get "$HERDR_PANE_ID"`, instead of `HERDR_TAB_ID`

### Moving the Pane to the Repository's Workspace

`saki serve` creates the tabs of a task's sessions in the herdr workspace named after the task's repository, so that the sessions of each repository are together.
A session started from the new task form is in the workspace of `saki serve` instead, because the repository isn't known when it starts.
Once it is, move your pane to the repository's workspace:

```sh
saki herdr move tasks/<task id>
```

- `tasks/<task id>` is relative to the directory holding tasks/, where the session started. If you have moved to another directory, such as a worktree, give the task directory's absolute path
- Only an agent that renamed its tab from `new task` in this session, as above, does this
- Do it once, after renaming the tab: for a new task, after generating its task.yaml, or, if `repositories` is empty then, after you first write a repository to it in this session; for a task you found in tasks/ to resume, right after renaming the tab
- Don't do it for a task you create for another task, as with the tab
- The command decides the repository from task.yaml, and moves the pane to a new tab of the workspace, with the label of the tab, creating the workspace when there is none. It does nothing when the task has no repository or the pane is already there. It prints what it did
- If `saki` isn't found or the command fails, tell the human in a sentence with its error and continue the task. Don't retry
- After the pane is moved, `HERDR_TAB_ID` is the id of the closed tab: don't use it. `HERDR_PANE_ID` still works, so cleaning up a finished task closes the pane as usual

## Recording the Session

task.yaml records two Claude Code sessions, so that `saki serve` opens the right one:

- `session`: the session working on the task. The task's open button in `saki serve` focuses or resumes it, and the events of its pull requests are sent to it
- `parent_session`: the session that only created the task for another task, to be worked on later in another session. It is a record to trace how the task came about: the task's parent button in `saki serve` opens it, but its open button doesn't, and no events are sent to it

The session that works on a task writes itself in `session`, and the session that only creates a task writes itself in `parent_session`:

- In a pane dedicated to the task (your prompt contains "This pane is dedicated to this task. Don't open another pane."), run `saki task set-session <task id>` when you start working on the task, unless `session` is already this session: when you create the task (including a session started from the new task form of `saki serve`) and when you resume it. A session already there is replaced. This covers a human running `/clear` in the pane and asking you to resume the task: the session ID changes, and you write the new one
- When this session goes on to work on a task it created for another task, such as a sub task, a task split off during design, or a task derived from an investigation task, run `saki task set-session <task id>` when you start working on it, but only if its `session` is empty or already this session. If another session is there, the task already has its own session: don't work on it here, and tell the human. Replacing a session is only for a pane dedicated to the task, not for taking a task from another live session
- When you create a task to be worked on later in another session, run `saki task set-session --parent-session <task id>` right after creating its task.yaml. This covers drafts (see "Drafting a Task for Later" in topics/draft.md) and sub tasks or split-off tasks you don't go on to work on in this session
- A session that isn't dedicated to the task and doesn't work on it, such as one that opens a new pane for the task (see "Starting the Flow"), doesn't write `session`. It writes `parent_session` only when it created the task to be worked on later, as above

If `saki task add-session` is mentioned somewhere, it was removed: use `saki task set-session` as above.

## Starting a Draft

This is for a draft created as "Drafting a Task for Later" in topics/draft.md says. For a sub task or a task split off during design, don't follow the steps below: set `status` to the value of the stage it starts from, judged from its documents and Next Action (see "Sub Tasks and Parent Tasks" in topics/sub-tasks.md), and read the file of that stage.

In the draft task's session, `status` (`draft`) and the Next Action tell that step 1 starts from writing the overview, or the investigation's direction for an investigation task. Follow step 1 of Steps for an implementation task, and step 1 of "Investigation Tasks" in steps/investigation.md for an investigation task.

1. Set `status` to `agent-overview`
1. Don't generate task.yaml and the documents again: they already exist
1. Read the draft, write the empty sections, and revise the written ones. The draft has been neither reviewed nor approved. For an implementation task, judge again whether each Open Question is blocking
1. Continue with the rest of that step 1

## Next

Read the file of the stage the task is at (see "Files for Each Stage" in the core instructions): `steps/overview.md` for a new implementation task, `steps/investigation.md` for a new investigation task, `topics/existing-pr.md` to bring an existing pull request into the flow, and `topics/project.md` for a project.
