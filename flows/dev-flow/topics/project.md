# Projects

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

A project (`type: project` in task.yaml) is a unit above tasks: it groups the tasks done for one goal, so that a human can see where the whole stands and explain it to others.
As tasks run in parallel with AI, each task moves fast, but the overall picture gets lost. A project fills that gap.

- A project's document is for humans to read and explain to others. Don't write details such as Behaviour or Implementation Plan: link to each task's document instead
- A project creates no pull request, so it has no `pr-explanation.md`
- A task may belong to no project. Nothing changes for such tasks
- saki generates the project's Checklist and `status` from the task.yaml of its children (see "Updating the Project"). Nobody writes them by hand

## The Project Document

Generate the project's `README.md` from `saki skill show dev-flow templates/project.md`. It starts with the title and the short description, followed by Status, Goal, Due Date, Why, and Background. Status comes first because it changes most often.
Unlike other tasks, a project's document has no Next Action: the Checklist tells what is going on and what waits for whom.

- Status: holds the Checklist, a table of what to do to reach the Goal, one item per row. "The Checklist" in this section means this table. saki generates it between the two marker lines of the template (`<!-- saki:checklist:start -->` and `<!-- saki:checklist:end -->`). Don't write between them by hand: it's overwritten. The project's overall status isn't written in the document: it is in task.yaml's `status`, shown in `saki serve`'s list
    - status: the row's status, as `<emoji> <label>` (see "Project Status Values")
    - due date: the child's `due_date`
    - check: a link to the child's document, with the title of the document. An item's description, without a link
    - status detail: the child's `status_detail`. For a task with sub tasks and a child project, saki adds the numbers of their statuses (e.g. `implementing X (sub tasks: 🏃 1 ✅ 2)`, `waiting for the review of [the PR](...) (⏳ 1 ⚪ 3 ✅ 2)`)
    - You may write text outside the markers, such as a note before the table
- Goal: the ideal state the project reaches
- Due Date: why the project's target date is that date, with links (OKRs, announced deadlines, and so on) if any. Write "Undecided" if not decided. Don't write the date itself here: it is kept only in `due_date` of the project's task.yaml, so that it isn't written in two places which can differ. The human decides the date: set it with `saki task set <project id> due_date <YYYY-MM-DD>` (empty if undecided), or the human edits it in the parent project's Checklist in `saki serve`. The date is shown in the `due_date` column of `saki serve`'s list and in the parent project's Checklist, which is ordered by it. Leave the dates already written in the Due Date of existing projects as they are
- Why / Background: why the project is done, and what a reader needs to know as a premise

Each row of the Checklist is a child: a task, a child project, or an item with `parent: <project id>` in its task.yaml.

- A task: the row's task does the item. Usually one row per task
- A child project: an item too large for one task (see "Nested Projects")
- An item: work without a task, such as work a human does by hand or waiting for another team (see "Items")

The rows are ordered by `due_date`, the rows without it last, and then by the task id.

## Items

An item (`type: item` in task.yaml) is a row of a Checklist without a task.

- It has only task.yaml: no `README.md`, no details.md, no worktree, and no steps of this flow
- Create it with `saki task create <item id> --type item --parent <project id> --description '<what to do>' [--due-date <YYYY-MM-DD>] [--status-detail '<text>']`. Its `status` is one of "Project Status Values" (`not-started` by default), and is the row's status as it is
- The project's session or the human updates its `status` and `status_detail` with `saki task set`
- When the item's work is to be done as a task, turn the item into the task instead of creating another task, so that the row isn't doubled and keeps its place: `saki task set <item id> type implementation --status draft` (`investigation` for an investigation), and generate its documents from the templates as for a draft (see "Drafting a Task for Later" in topics/draft.md). Then run `saki task update-project <project id>`
- A session opened for an item only updates its `status` and `status_detail` as the human says. It's cleaned up as "Cleaning Up a Finished Task" in steps/cleanup.md says, reading `done` and `cancel` as `completed` and `cancelled`

## Project Status Values

A row's status and the project's overall status use these values. Projects and items have them in task.yaml's `status`. `blocked` is the same as the status of implementation and investigation tasks, so that `status:blocked` in `saki serve` lists everything stopped by a blocker; the other values don't overlap with the tasks' `status`.

| task.yaml | Emoji | Label |
|-----------|-------|-------|
| `not-started` | ⚪ | Not started |
| `in-progress` | 🏃 | In progress |
| `blocked` | 🚨 | Blocked |
| `waiting` | ⏳ | Waiting |
| `completed` | ✅ | Completed |
| `cancelled` | 🚫 | Cancelled |

The stages of a project and its `status`. Write the stage in the project's `status_detail` while the project isn't running, so that the row of a child project in its parent tells it:

| Stage | `status` |
|-------|----------|
| Writing the project, waiting for the human's approval, checking the premise, creating and linking the tasks of the Checklist | `not-started` |
| Running | generated from the Checklist (see "Updating the Project") |
| Every row is completed or cancelled | `waiting` (generated): the human decides whether the Goal is reached |
| Completed / Cancelled | `completed` / `cancelled` |

## Linking a Task to a Project

- Write `parent: <project id>` in the task's task.yaml (`saki task set <task id> parent <project id>`, or `--parent` of `saki task create`). A task has at most one parent. The project's task.yaml has no list of its tasks: the children are found by their `parent`. saki adds the row to the Checklist
- Write the project in `parent` only for a task that a row of the Checklist corresponds to
    - Not for its sub tasks: their `parent` is the task of the row, which stands for them, and saki counts them in the row
    - Setting `parent` replaces the current parent. Before linking an existing task to a project, check its `parent`: if it names a task which isn't a project (the task is a sub task), don't change it, and ask the human
    - A task split off during design from a task of the project: write the same project in `parent`
    - A derived task of an investigation task of the project: write the same project in `parent`, because it carries out the conclusion
    - A task created from Follow-ups: don't write the project, unless the human says to put it in the project when choosing the Follow-ups
    - A new task, child project, or item the human asks to create as part of the project, or an existing task or project the human asks to link: write the project
    - If the task is for the work of an item, turn the item into the task (see "Items")
- A review of pr-review doesn't belong to a project
- After creating a child as a draft and writing its documents, run `saki task update-project <project id>`, so that the check of its row has the title of its document (the document doesn't exist yet when its task.yaml is created)
- To remove a row, empty the child's `parent` (`saki task set <task id> parent ''`). For an item, delete its directory and run `saki task update-project <project id>` (a cancelled item stays as a 🚫 row)

## The Flow of a Project

1. When a human asks to create a project, create task.yaml with `saki task create <project id> --type project` (`status` is `not-started`) and generate `README.md` from the templates, and write the Goal, Due Date, Why, and Background, and the proposed Checklist. Write the proposed Checklist as a table in the Status section outside the markers, with the kind of each row (a task to create, a child project to create, an existing task to link, or an item), and record the kinds in details.md. saki writes a table with only the header between the markers; leave it. Ask the human for the due date and its reason: set the date with `saki task set <project id> due_date <YYYY-MM-DD>` (empty if undecided), and write the reason in Due Date. Don't write the project in `parent` of existing tasks yet: once linked, the project's `status` is generated from them before the approval. Name the herdr tab after the project as "Naming the herdr Tab" in steps/start.md says
    - Write it so that a human can read and explain it, without too much detail, with a Checklist enough to reach the Goal, and with the right kind for each row. Don't have an agent review it, as in step 1 of Steps
    - Write the stage in `status_detail` (e.g. "writing the project", "waiting for the approval of the project")
1. Get the human's approval of the Goal, Due Date, Why, the Checklist, and the kind of each row, showing the project id with them
1. Check the premise of the approved project once (see "Checking the Premise After Approval" in topics/premise-check.md)
1. Create and link the children as approved: write the project in `parent` of the existing tasks (see "Linking a Task to a Project"), create the tasks and child projects as drafts (see "Drafting a Task for Later" in topics/draft.md), and create the items. Then delete the proposed table, set the project's `status_detail` to a word on the whole or empty it, and run `saki task update-project <project id>`. Each task or child project is started by the human from `saki serve`
1. From here on, saki keeps the project up to date as the children are updated (see "Updating the Project"). Clean up the project's session as "Cleaning Up a Finished Task" in steps/cleanup.md says: it isn't needed while the project runs

When the human decides that the Goal is reached or that the project is cancelled, set `status` to `completed` or `cancelled`, update `status_detail`, and clean it up (see "Cleaning Up a Finished Task" in steps/cleanup.md).

When a question arises while working on a project (for example in "Checking the Premise After Approval" in topics/premise-check.md), ask the human directly in the session, and write it in the project's `status_detail` while waiting for the answer.

## Changing an Approved Project

- Changing the Goal, the due date, or Why needs the human's approval. Set the new date in `due_date`, and update the reason in Due Date if it changes. A due date the human changed in `saki serve` is already approved
- Ask the human before adding or removing a row of the Checklist, except for the rows added without asking in "Linking a Task to a Project"
- Updating statuses and status details needs no approval. Change due dates as the human says
- While the project runs, ask the human these questions directly in the session where they arise

## Updating the Project

saki generates the Checklist of a project and its `status` from the task.yaml of its children. When `saki task create`, `set`, `add`, or `remove` changes a task.yaml, saki follows `parent` up from the task, before and after the change, and regenerates the projects on the way, the deepest first. Don't write the rows or the project's `status` by hand.

- The agent of a row of the Checklist (a task whose `parent` is a project): whenever it changes the task's `status` or Next Action, it updates the task's `status_detail` with `saki task set <task id> status_detail '<text>'`
- The agent of a sub task: whenever it changes its `status`, it updates the `status_detail` of the parent if the parent's needs to change (saki adds the numbers of the sub tasks)
- The human or the project's session: updates the `status` and `status_detail` of items, and the `due_date` of the children as the human decides (`saki task set <task id> due_date <YYYY-MM-DD>`). The human may also edit the due dates of the rows in the project's Checklist in `saki serve`, which sets `due_date` as `saki task set` does

The status detail is the current situation in a few words, based on the task's Next Action, so that a reader sees whose turn it is and what it waits for, with links such as the pull requests in `pull_requests` (e.g. "waiting for the approval of the overview", "waiting for the review of [the PR](...)"). It is shown in the parent project's document, so write a link as an absolute URL or as `../<task id>/...`.

When a task.yaml or a document changes without `saki task`, the Checklist isn't regenerated. Run `saki task update-project <project id>` then: for example after deleting a task, changing a task.yaml by hand, resolving a conflict of tasks/ with git, or changing the title of a child's document.

### A Row's Status

saki decides a row's status from the child's `status`:

| The child's `status` | The row's status |
|----------------------|------------------|
| `draft` | Not started |
| `agent-overview`, `agent-design`, `agent-impl` | In progress |
| `human-overview`, `human-design`, `human-impl`, `human-pr`, `human-close`, `pending` | Waiting |
| `blocked` | Blocked |
| `done` | Completed |
| `cancel` | Cancelled |
| A value of "Project Status Values" (a child project or an item) | The same value |
| Anything else | ❓ with the value, combined as Blocked with a warning |

- A task with sub tasks (tasks naming it in `parent`) whose `status` is `agent-impl`: the statuses of its sub tasks combined (see "Combining Statuses"). Sub tasks of sub tasks are combined the same way
- A child project: its `status`. A child project which isn't running yet is Not started; its stage is in its `status_detail`

### Combining Statuses

To combine several statuses into one, saki takes the first of these that applies. The same rule is used for a row of a task with sub tasks and for the project's overall status.

1. None: Not started
1. Any Blocked: Blocked
1. Any In progress: In progress
1. Any Waiting: Waiting
1. All Cancelled: Cancelled
1. All Completed or Cancelled: Completed
1. Any Completed (the others are Not started or Cancelled): In progress
1. Otherwise (Not started or Cancelled only): Not started

The project's `status` is all the rows combined. If the result is Completed or Cancelled, it is `waiting`: whether the Goal is reached is the human's decision. saki doesn't change the `status` of a project without children (it isn't running yet) or of a completed or cancelled project.

## Nested Projects

A large project may have a child project for a row too large for one task.

- Write `parent: <parent project id>` in the child project's task.yaml. saki adds its row to the parent's Checklist, and regenerates the parent when the child project's Checklist changes. A project has at most one parent. There is no limit to the depth, but don't make a cycle
- A child project goes through its own flow (see "The Flow of a Project") and is approved in its own session
- When creating a child project as a draft, decide its id as "Task ID" in topics/create-task.md says, create task.yaml with `saki task create <project id> --type project --parent <parent project id> --status-detail '<the stage, e.g. an unreviewed draft exists>'` (`status` is `not-started`), record this session in its `parent_session` with `saki task set-session --parent-session <project id>` (see "Recording the Session" in steps/start.md), generate `README.md` from the templates (`templates/project.md`), and write only what the parent's row tells in the Goal, Why, and Background. Write the parent project in Background. The proposed Checklist may be empty. Create details.md, and record which project and row it came from, and what the human said about it. Then run `saki task update-project <parent project id>`. In the child project's session, start from step 1 of "The Flow of a Project", revising the draft
