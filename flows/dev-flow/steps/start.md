# Starting the Flow

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Start this flow when a human asks for an implementation, even if the skill is not explicitly invoked.

However, do not start it for small changes that need no design, such as typo fixes, dependency updates, or fixes of a few lines.
If a human judges it necessary and explicitly invokes the skill, start the flow regardless of the size of the change.

1. Look in tasks/ for a task corresponding to the request. Skip tasks whose `type` is `pr-review`: they are reviews of pull requests created by others, handled by the pr-review flow (`saki skill show pr-review`), not this flow. Also skip projects (`type: project`), unless the human asks about a project
1. If there is none, create task.yaml with `saki task create --status agent-overview`, record this session in its `session` if this pane is dedicated to the task (see "Recording the Session"), and generate the task documents from the templates before writing any code, write the overview (What / Why, and Out of Scope and Background if needed, for an implementation task), and ask the human for a review (start from step 1 of Steps). If the request is too vague to write these, ask what they want implemented
    - Decide the task id and create the task as "Creating a Task" in topics/create-task.md says
    - If what to do (What) is not yet decided and investigation or organizing information is needed to decide it, start an investigation task (see "Investigation Tasks" in steps/investigation.md)
    - If a pull request already exists and you bring it into the flow, follow "When a Pull Request Already Exists" in topics/existing-pr.md instead: the task is created with another `status`
    - If the human asks to create a project, follow "Projects" in topics/project.md instead
1. If there is one, determine the progress as "Where to Resume" says, and resume from the next step. Set the herdr pane (see "Setting the herdr Pane"). If this pane is dedicated to the task, record this session in its `session` unless it is already there (see "Recording the Session"): this also covers resuming the task after the human ran `/clear` in the pane
    - If the work needs the task's worktree and it no longer exists (it was removed by "Cleaning Up a Finished Task" in steps/cleanup.md, for example when a cancelled task is resumed), create it again from the task's branch and record its path in `worktrees` of task.yaml (see "Recording the Worktree" in shared/worktree.md)

Work on each task in its own herdr pane.

- If your prompt contains "This pane is dedicated to this task. Don't open another pane.", you are already in that pane: proceed here without opening another pane
- Otherwise, open a new pane in herdr, start Claude Code there, and give it the prompt `Run "saki skill show dev-flow", then "saki skill show dev-flow steps/start.md" in a separate command, and follow the instructions. This pane is dedicated to this task. Don't open another pane.` followed by the request

## Where to Resume

Determine the progress from task.yaml's `type`, `status`, and `status_detail`, which sections of the task's `README.md` are written, and the decision log in details.md.

- When `status` is `agent-impl`, or doesn't tell the stage (`draft`, `blocked`, `pending`, and `cancel` or `done` being resumed), look at these too:
    - `worktrees`, and `pull_requests` and the state of the pull requests
    - The events of the pull requests recorded in details.md, including comments not handled yet, and its section `Agent Reviews`
    - `Places to Look At` in details.md, and its `head:`
    - Whether the task has sub tasks (`saki task search --limit 0 parent:<task id>`)
- When `status` is `agent-design` or `human-design`, or doesn't tell the stage, tell from details.md and `pull_requests` whether an existing pull request is being brought into the flow and its overview isn't approved yet. If so, follow `topics/existing-pr.md`. `pull_requests` alone doesn't tell it: it isn't empty either when a task is designed again from `human-close`
- If the document was made from an older template, follow "Documents Made from an Older Template" in the core instructions. Its Next Action, if any, tells the progress too

## Setting the herdr Pane

A session started from the new task form of `saki serve` is in a tab named `new task`, in the workspace of `saki serve`, because the task id and the repository aren't known when it starts.
Name the tab after the task and move the pane to the workspace of the task's repository, as `saki serve` does for the other sessions of a task, with one command:

```sh
saki task set-pane <task id>
```

- Only an agent whose prompt contains "This pane is dedicated to this task. Don't open another pane." runs it, and only for the task this session works on. Don't run it for a task you create for another task, such as a sub task, a task derived from an investigation task, a task created from Follow-ups, a task split off during design, or a task or child project created for a row of a project's Checklist
- Run it at these points:
    - After creating the task's task.yaml, or when you find the task to resume in tasks/
    - After you first write a repository to `repositories` that was empty: the pane isn't moved without one
    - After the id of the task changed: `saki task set-pane <new task id> --old-id <old task id>`
- The command decides whether to rename the tab and move the pane, and doesn't touch a tab with another name. Don't do either with `herdr` yourself. If it changed nothing, say nothing about it
- If it fails, tell the human in a sentence with its error and continue the task. Don't retry
- After the pane is moved, `HERDR_TAB_ID` is the id of the closed tab: don't use it. `HERDR_PANE_ID` still works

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

This is for a draft created as "Drafting a Task for Later" in topics/draft.md says. For a sub task or a task split off during design, don't follow the steps below: set `status` to the value of the stage it starts from, judged from its `status_detail` and documents (see "Sub Tasks and Parent Tasks" in topics/sub-tasks.md), and read the file of that stage.

A `draft` whose `status_detail` doesn't tell another stage starts from step 1: writing the overview, or the investigation's direction for an investigation task. Follow step 1 of Steps for an implementation task, and step 1 of "Investigation Tasks" in steps/investigation.md for an investigation task.

1. Set `status` to `agent-overview`
1. Don't generate task.yaml and the documents again: they already exist
1. Read the draft, write what is missing, and revise what is written. For an implementation task, add a section only if there is something to write, and delete the empty headings an older template left if there is nothing to write. An investigation task's template has empty headings to fill in. The draft has been neither reviewed nor approved. For an implementation task, judge again whether each Open Question is blocking
1. Continue with the rest of that step 1

## Next

Read the file of the stage the task is at (see "Files for Each Stage" in the core instructions): `steps/overview.md` for a new implementation task, `steps/investigation.md` for a new investigation task, `topics/existing-pr.md` to bring an existing pull request into the flow, and `topics/project.md` for a project.
