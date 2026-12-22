---
name: dev-flow
summary: Design, implement, review, and merge a change with human approval at fixed points
description: Defines how to go from design through implementation, pull request creation, review, and merge. Avoids problems common in AI-driven implementation and review, such as humans being unable to understand the changes, or pull requests drifting from their original scope and bloating. Use when a human asks for an implementation large enough to need design, when asked to investigate or organize information to decide what to do, when you created a pull request without design and want to bring it into the flow, or when asked to create or update a project that groups tasks for a goal. Do not use for small changes such as typo fixes, or for reviewing pull requests created by others (use the pr-review skill).
---

## Principles

- Design thoroughly before coding
  - Deepen the human's understanding
  - Document the design and have humans and AI review it, to reduce rework before implementation
- Define the pull request's scope in advance and do not stray from it
- Limit human decisions to three points: approving the overview (Background / What / Why / Scope), approving the specification (Behaviour), and deciding to merge. In between, the AI proceeds autonomously
  - What a human needs in order to apply the brakes is an understanding of the intent, scope, and specification, not of the implementation approach or details
  - The overview alone can leave specification-level misunderstandings, so the human checks the specification before implementation
  - Record decisions made along the way so the human can verify them at the end

## Starting the Flow

Start this flow when a human asks for an implementation, even if the skill is not explicitly invoked.

However, do not start it for small changes that need no design, such as typo fixes, dependency updates, or fixes of a few lines.
If a human judges it necessary and explicitly invokes the skill, start the flow regardless of the size of the change.

1. Look in tasks/ for a task corresponding to the request. Skip tasks whose `type` is `pr-review`: they are reviews of pull requests created by others, handled by the pr-review flow (`saki skill show pr-review`), not this flow. Also skip projects (`type: project`), unless the human asks about a project
1. If there is none, create task.yaml with `saki task create --status agent-overview`, record this session in its `session` if this pane is dedicated to the task (see "Recording the Session"), and generate the task documents from the templates before writing any code, write Background / What / Why / Scope / Out of Scope, and ask the human for a review (start from step 1 of Steps). If the request is too vague to write these, ask what they want implemented
    - If what to do (What) is not yet decided and investigation or organizing information is needed to decide it, start an investigation task (see "Investigation Tasks")
    - If the human asks to create a project, follow "Projects" instead
1. If there is one, determine the progress from task.yaml's `type` and `status`, the Next Action at the top of `<task id>.md`, which sections are filled in, and the decision log in details.md, and resume from the next step. A project and an item have no Next Action: use `status`, `status_detail`, and details.md instead. Name the herdr tab after the task (see "Naming the herdr Tab"). If this pane is dedicated to the task, record this session in its `session` unless it is already there (see "Recording the Session"): this also covers resuming the task after the human ran `/clear` in the pane
    - If the work needs the task's worktree and it no longer exists (it was removed by "Cleaning Up a Finished Task", for example when a cancelled task is resumed), create it again from the task's branch and record its path in details.md (see "Recording the Worktree")

Work on each task in its own herdr pane.

- If your prompt contains "This pane is dedicated to this task. Don't open another pane.", you are already in that pane: proceed here without opening another pane
- Otherwise, open a new pane in herdr, start Claude Code there, and give it the prompt `Run "saki skill show dev-flow" and follow the instructions. This pane is dedicated to this task. Don't open another pane.` followed by the request

### Naming the herdr Tab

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

#### Moving the Pane to the Repository's Workspace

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

### Drafting a Task for Later

When you create a task from the approved Next Tasks of an investigation task, from the Follow-ups chosen in step 3 of "Investigation Tasks" or in step 4 of Steps, or for a row of a project's Checklist (step 4 of "The Flow of a Project"), you are in another task's session.
Create the task as a draft and stop there: writing the overview's review and approval into this session would leave the new task's design in another task's session, and the new task's own session would lack it.
The new task is started later in its own session.

This doesn't apply to sub tasks or to a task split off during design (see "Document Layout").

In the original task's session (for a child project, follow "Nested Projects" instead of steps 1 to 3 below, and then steps 4 and 5):

1. Decide the task id as "Task ID" says, create task.yaml with `saki task create` (see "Writing task.yaml"), and generate the documents from the templates
    - Set `type` to `implementation`, or to `investigation` if deciding what to do needs investigation, whichever way the task is created
    - For a row of a project's Checklist, set `parent` to the project id, and write the project in Background. After writing the documents, run `saki task update-project <project id>` (see "Linking a Task to a Project")
    - Record this session in the draft's `parent_session` with `saki task set-session --parent-session <task id>` (see "Recording the Session"). Leave its `session` empty: it is the session the draft is started in later
    - Set `status` to `draft` (the default of `saki task create`): nobody works on it until it is started in its own session
    - Write the short description, `assignees`, and the other fields as "The Head of the Task Document" and "task.yaml" say
1. Write only what is known in this session in the overview: Background / What / Why / Scope / Out of Scope, and for an investigation task the Questions and Done When in What. Leave a section empty rather than guess
    - In Background, write which task it came from
    - Write the open questions known in this session in Open Questions for an implementation task. An investigation task's template has no Open Questions, so write them as candidate Questions
    - Create details.md, and record how the task came about (which task and which Next Task or Follow-up it came from, what the human said or decided about it) and what you ran to verify the claims you wrote (see "Verify Before Writing")
    - Don't write Behaviour and the sections after it (Findings and after for an investigation task)
1. Write the Next Action as the first work of step 1 for its `type`, saying that an unreviewed draft exists (e.g. "Write the overview (an unreviewed draft exists)", or "Write the investigation's direction (an unreviewed draft exists)" for an investigation task)
1. Don't ask the human to approve the draft, and don't open a pane for it. "Work on each task in its own herdr pane" is about starting work on a task, and creating a draft is not starting it. Leave the herdr tab alone (see "Naming the herdr Tab")
1. Tell the human the ids of the tasks you created, and that each is started by opening its session from `saki serve`

Then the original task continues its own flow: an investigation task is set to `done`, and a task in step 4 continues to the merge.

A draft of a child project starts from step 1 of "The Flow of a Project" in its own session (see "Nested Projects").

In the draft task's session, `status` (`draft`) and the Next Action tell that step 1 starts from writing the overview, or the investigation's direction for an investigation task. Follow step 1 of Steps for an implementation task, and step 1 of "Investigation Tasks" for an investigation task.

1. Set `status` to `agent-overview`
1. Don't generate task.yaml and the documents again: they already exist
1. Read the draft, write the empty sections, and revise the written ones. The draft has been neither reviewed nor approved. For an implementation task, judge again whether each Open Question is blocking
1. Continue with the rest of that step 1

### Local Supplements

Organizations and projects may add their own rules to this flow (e.g. the language of documents, pull request conventions).
Before starting, check for them and read them if they exist.

- A skill named `dev-flow-local`
- `.claude/dev-flow.md` in the repository

Where a supplement conflicts with this skill, follow the supplement.

### When a Pull Request Already Exists

Normally the flow starts before the pull request is created, but sometimes design and other steps were skipped and a pull request already exists.
This only covers pull requests you (a human or an agent) created and will fix and manage with this flow from now on. If asked to review a pull request created by someone else, follow the pr-review flow (`saki skill show pr-review`) instead of this flow.
In that case too, generate documents from the pull request and bring it into the flow, so that the human can understand the pull request and review and fix it properly.

1. Write Background / What / Why / Scope / Out of Scope / Behaviour / Implementation Plan / PR Explanation from the pull request's contents, and add the pull request's URL to `pull_requests` in task.yaml. Once the task id is decided, name the herdr tab after the task (see "Naming the herdr Tab")
1. Get the human's approval of Background / What / Why / Scope / Out of Scope and Behaviour, showing the task id with them (see "Task ID"). If the pull request contains out-of-scope changes, point them out at this time
1. Join step 3 of Steps at the pull request review. If the code changes during review, rewrite the PR Explanation at the end

Writing the documents and getting them approved are one stage, the detailed design's: create task.yaml with `saki task create --status agent-design`, keep `status` at `agent-design` while writing the documents, set `human-design` while waiting for the approval, and set `agent-impl` on joining step 3 (see "The Head of the Task Document").

## Document Layout

```
tasks/
  <task id>/
    task.yaml
    <task id>.md
    details.md
    pr-explanation.md
```

- The agent decides `<task id>` without asking the human (see "Task ID")
- Create documents per task. If you decide to split a task during design, split the documents too. Scope / Out of Scope is the criterion for whether to accept review comments, so if it is not split per task, judgments become inconsistent
  - When creating multiple pull requests, create documents per pull request as sub tasks, and make each pull request's scope clear. Reduce rework by settling the pull requests needed for the whole parent task and each pull request's specification before creating any pull request
- `task.yaml`: the task's metadata, created with `saki task create` (see "task.yaml")
- `<task id>.md`: the README-equivalent document, generated from `saki skill show dev-flow templates/design.md` (`saki skill show dev-flow templates/investigation.md` for investigation tasks, `saki skill show dev-flow templates/project.md` for projects). Give it a unique name rather than something like README.md so it is distinguishable by file name. It starts with a short description of the task and the Next Action (see "The Head of the Task Document"). A project's document has no Next Action (see "The Project Document")
- `details.md`: records what was discussed with the agent during design and the decisions made in review. Keeping it as primary information matters, but it grows large, is hard for humans to get the point of, and wastes context if the agent reads it all every time, so keep it separate from `<task id>.md`
- `pr-explanation.md`: the PR Explanation (see "PR Explanation Format"). Not created for investigation tasks and projects

### Task ID

When you create a task, decide its task id yourself and create `tasks/<task id>/` without asking the human to confirm it.
Humans almost always accepted the proposed id as it was, and asking only made the agent stop before writing the overview.
This applies to every task you create: a new task, a sub task, an investigation task, a task created from an investigation task or from Follow-ups, a task split off during design, and a task for a pull request that already exists.

- Choose an id that no directory in tasks/ already uses
- Keep it short and make it tell what the task is
- Follow the naming of the existing tasks in tasks/ (e.g. a prefix with the product name, the separator)
- When you ask the human to approve the overview, show the task id with it, so that the human can ask for another id there. That is the approval in step 1 of Steps, in step 1 of investigation tasks, and in step 2 of "When a Pull Request Already Exists"

#### Renaming a Task

The human may ask to change a task id at any time. When asked:

1. Confirm that no directory in tasks/ uses the new id
1. Rename `tasks/<old id>/` to `tasks/<new id>/` and `<old id>.md` to `<new id>.md`, and set `name` in task.yaml to the new id (`saki task set <new id> name <new id>`)
1. Search tasks/ for the old id and replace the references to it with the new id
    - In task.yaml: `parent` of the children (the tasks and child projects of a project, and the sub tasks of a task), the investigation task's `derived_tasks`, and the derived task's `derived_from`. Find the children with `saki task search --limit 0 parent:<old id>`: the result has the task itself too, so take only the tasks whose `parent` is the old id. Replace an id in a list with `saki task remove` and then `saki task add`, and a single value with `saki task set`
    - In a project's Checklist: don't edit it. After the rename, run `saki task update-project <project id>` for the project above the task, so that saki regenerates its row
    - In documents: ids written in other tasks' Follow-ups, and the original task's id and links to its documents in the Background of tasks created from Follow-ups or from an investigation task
1. Rename the herdr tab as "Naming the herdr Tab" says

Don't change anything outside tasks/, such as the branch, the worktree, or the pull request's title and body.

### The Head of the Task Document

`<task id>.md` starts with a short description of the task and the Next Action, so that opening it tells at once what the task is and what to do next.
`status` in task.yaml tells the stage and whose turn it is (see "Status Values"), but not what to do next.

```markdown
# <title>

<a short description of the task>

## Next Action

<what to do next>

## Background
...
```

#### Short Description

- Write it right after the title, without a heading. Aim for 200 characters or fewer
- Use the same text as `description` in task.yaml. When you change one, change the other to match

#### Next Action

- Write what to do next. Don't write who does it: approving, deciding, and merging are the human's, and everything else is the agent's, so the verb tells who
- Usually write it in one line
- When the human has several things to decide, list them as bullets, one line each (e.g. for two blocking Open Questions, "Decide whether X is A or B" and "Decide Y"). Leave the options and trade-offs to Open Questions
- The wording is not fixed. Write it in the document's language (the one a local supplement sets, if any) so that it conveys what the table below says: which work comes next, and whether it is waiting for the human. The examples are only examples

| Stage | `status` | What the Next Action conveys (example) |
|-------|----------|-----------------------------------------|
| Step 1 of Steps: writing the overview | `agent-overview` | Designing the overview ("Write the overview") |
| Step 1 of Steps: waiting for the human's approval | `human-overview` | Approving the overview ("Approve the overview") |
| Step 2 of Steps: checking the premise, writing the specification, and the agent review | `agent-design` | Designing the details ("Write the detailed design") |
| Step 2 of Steps: waiting for the human's approval | `human-design` | Approving Behaviour ("Approve the detailed design") |
| Step 3 of Steps: implementing, creating the pull request, the agent review, and the PR Explanation | `agent-impl` | Implementing ("Implement") |
| Step 4 of Steps: waiting for the human's decision | `human-pr` | Deciding on and merging the pull request ("Decide on and merge the pull request"). If there are Follow-ups, also list deciding which of them become tasks ("Decide which Follow-ups become tasks") |
| Step 4 of Steps: the pull requests were merged or closed (see "When Notified of a Pull Request Event"), or the sub tasks all ended | `human-close` | Deciding whether to set the task to `done` or `cancel` (for a closed pull request, whether to redo it), and which Follow-ups become tasks if not decided yet ("Decide whether to finish the task") |
| Step 1 of investigation tasks: writing the investigation's direction | `agent-overview` | Writing the investigation's direction ("Write the investigation's direction") |
| Step 1 of investigation tasks: waiting for the human's approval | `human-overview` | Approving the investigation's direction ("Approve the investigation's direction") |
| Step 2 of investigation tasks: checking the premise, investigating, and the agent review | `agent-impl` | Investigating ("Investigate") |
| Step 3 of investigation tasks: waiting for the human's approval | `human-pr` | Approving the conclusion ("Approve the conclusion"). If there are Follow-ups, also list deciding which of them become tasks ("Decide which Follow-ups become tasks") |
| When a Pull Request Already Exists: writing the documents | `agent-design` | Writing the overview and the specification from the pull request ("Write the overview and the detailed design from the pull request") |
| When a Pull Request Already Exists: waiting for the human's approval | `human-design` | Approving the overview and Behaviour ("Approve the overview and the detailed design") |
| When a Pull Request Already Exists: after the approval, joining step 3 at the pull request review | `agent-impl` | Reviewing the pull request ("Review the pull request") |
| When Notified of a Pull Request Event: handling an update, a comment, or a review of the pull request, from step 4 | `agent-impl` | Handling the event ("Follow the update of the pull request", "Address the review comment") |
| A parent task split into sub tasks, while the sub tasks progress | `agent-impl` | The sub tasks left to do ("Proceed with sub tasks X and Y") |
| Not started yet (including drafts, see "Drafting a Task for Later") | `draft` | The first work of the stage it starts from: designing the overview, or writing the investigation's direction for an investigation task, for a draft; for a sub task or a split-off task to be started later, the stage its documents have reached (e.g. implementing if Behaviour was approved in the parent's design) |
| Stopped by a blocker | `blocked` | The blocker and what is needed to resume ("Resolve X, then resume") |
| Stopped for another reason | `pending` | Why it stopped and what is needed to resume ("Wait for the release of X, then resume") |
| Cancelled | `cancel` | Nothing ("None (cancelled)") |
| Completed | `done` | Nothing ("None (done)") |

For the stages of a project, see "Project Status Values".

- While you wait for the human's answer to a question, write the question as the Next Action regardless of the table, and set `status` to the `human-` value of that stage (see "Whose Turn"). This covers blocking Open Questions, changes to approved sections in step 3, changes to an investigation's direction, review comments that go back and forth, and any other question. Once answered, go back to the Next Action of the step. A project has no Next Action (see "The Flow of a Project")
- While you do short work following the human's decision, such as creating tasks from the approved Next Tasks of an investigation task or from the Follow-ups chosen in step 4 of Steps or step 3 of "Investigation Tasks", write that work ("Create the derived tasks", "Create tasks from the Follow-ups"), and keep `status` at the value of that step

#### When to Update

- Update the Next Action whenever what to do next changes: when you change `status` in task.yaml, when you ask the human for approval or an answer, and when the human approves or answers
- Whenever you change `status` or the Next Action of a row of a project's Checklist (a task whose `parent` is a project), update the task's `status_detail` too. The agent of a sub task whose parent is such a row updates the parent's `status_detail` if needed. saki regenerates the project (see "Updating the Project"). Tell whether a parent is a project by its `type`, e.g. with `saki task search --limit 0 parent:<parent id>`, whose result has the parent itself
- Change the Next Action at the same time as `status`, so that the two always match the table above (except while waiting for an answer, where `status` is the `human-` value of the stage, or doing short work following the human's decision, as described above)
- Write the short description and the Next Action when you create a task. This applies to every task you create: a sub task, a task created from an investigation task or from Follow-ups, and a task split off during design
- Leave existing documents without them as they are

### task.yaml

Write the task's metadata in `tasks/<task id>/task.yaml`. This lets tools (such as `yq`) list and search tasks. Keeping it separate from the documents lets you read and write only the metadata without reading the documents.

```yaml
name: aws-provider-v6 # same as the task id
description: Update the Terraform AWS Provider to v6 # the same text as the short description at the top of <task id>.md
# implementation - a task that implements and creates a pull request
# investigation - a task that investigates and organizes information to decide what to do (see "Investigation Tasks")
# pr-review - a review of a pull request created by someone else. It is created and handled by the pr-review flow (`saki skill show pr-review`), not this flow
# project - a project that groups tasks for a goal (see "Projects")
# item - a row of a project's Checklist without a task (see "Items")
type: implementation
# See "Status Values". A review of pr-review and a project use their own values
status: agent-impl # draft, agent-overview, human-overview, agent-design, human-design, agent-impl, human-impl, human-pr, human-close, blocked, pending, cancel, done
status_detail: waiting for the review of [the PR](https://github.com/aquaproj/aqua-registry/pull/64947) # the current situation in a few words, shown in the project's Checklist (see "Updating the Project")
due_date: "2027-01-31" # the due date as YYYY-MM-DD, shown in the project's Checklist. Empty if not decided
tags:
  - terraform
assignees: # GitHub logins of the people in charge of the task
  - octocat
session: xxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx # the Claude Code session working on the task (see "Recording the Session")
parent_session: "" # the Claude Code session that only created the task for another task, such as from its Follow-ups
parent: "" # the task id of the parent: a project for a row of its Checklist (see "Projects"), or a task for its sub task. The parent has no list of its children
derived_from: "" # for a task created from an investigation task's conclusion, the original investigation task's task id
derived_tasks: [] # task ids of tasks created from this investigation task's conclusion
repositories:
  - https://github.com/aquaproj/aqua-registry
issues:
  - https://github.com/aquaproj/aqua-registry/issues/64946
pull_requests:
  - https://github.com/aquaproj/aqua-registry/pull/64947
```

- `saki task create` sets `assignees` to a list of the one login `saki assignee` prints. This tells whose task a task is when tasks/ is shared with git. It applies to every task you create: a new task, a sub task, an investigation task, a task created from an investigation task or from Follow-ups, a task split off during design, and a task for a pull request that already exists
    - If the login can't be decided, `saki task create` leaves `assignees` empty with a warning. Tell the human in a sentence with the warning, and continue. Don't retry
    - Don't change `assignees` after creating the task, even when you resume a task created by someone else, and don't add it to a task.yaml that has none. The human edits it to add or change the people in charge
- Update `status` as the steps progress: on entering each step, and whenever the turn passes between the agent and the human, set the value "Status Values" and "Whose Turn" say. Set `done` or `cancel` only when the human says so. While waiting for the human, do not set `pending`; set the `human-` value of that stage. Update the Next Action at the top of `<task id>.md` at the same time (see "The Head of the Task Document"), and `status_detail` if the task is a row of a project's Checklist (see "Updating the Project")
- Once a task is `done` or `cancel` and nothing is left for the human, clean it up (see "Cleaning Up a Finished Task")
- When you create a pull request or issue, add it to `pull_requests` / `issues`
- When you create a sub task, set the child's `parent` to the parent's task id (`--parent` of `saki task create`). The parent has no list of its children: they are found by their `parent`. Setting `parent` replaces the current parent
- When you create a task from an investigation task's Next Tasks, set both the investigation task's `derived_tasks` and the new task's `derived_from`. Distinguish these from sub tasks (one task split per pull request). Don't set them for a task created from an investigation task's Follow-ups: like a task created from an implementation task's Follow-ups, it is linked by the id written in the original task's Follow-ups and by the original task written in its Background

#### Status Values

The `status` of an implementation task and an investigation task tells the stage and whose turn it is. The prefix tells whose turn: `agent-` while the agent works, `human-` while the task waits for the human (an approval, a decision, a merge, or an answer to a question). So the tasks waiting for the human are listed by filtering `saki serve`'s list with `status:human-*`.

| `status` | Stage | Meaning |
|----------|-------|---------|
| `draft` | Not started | Not started in a session yet. Drafts (see "Drafting a Task for Later") and sub tasks or split-off tasks to be started later in another session. The default of `saki task create` |
| `agent-overview` | Overview | The agent writes the overview (the investigation's direction for an investigation task) |
| `human-overview` | Overview | The human's turn: approving the overview, or answering a question in this stage |
| `agent-design` | Detailed design | The agent checks the premise, writes Behaviour and Implementation Plan, and runs the agent review |
| `human-design` | Detailed design | The human's turn: approving Behaviour, or answering a question in this stage |
| `agent-impl` | Implementation | The agent implements, creates the pull request, runs the agent review, writes the PR Explanation, or handles an event of the pull request. For an investigation task, it investigates and writes Findings and the Conclusion. A parent task while its sub tasks progress |
| `human-impl` | Implementation | The human's turn: answering a question asked during implementation (step 3, including handling an event from step 4), during an investigation, or at a parent task while its sub tasks progress |
| `human-pr` | Implementation | The human's turn: deciding on and merging the pull request, and choosing the Follow-ups that become tasks (step 4). Questions and review comments going back and forth in step 4 too. For an investigation task, approving the conclusion and choosing the Follow-ups (step 3 of "Investigation Tasks") |
| `human-close` | Close | The human's turn, implementation tasks only: after the pull requests were merged or closed, or after the sub tasks all ended, deciding whether to set the task to `done` or `cancel` (for a closed pull request, whether to redo it), and choosing the Follow-ups if not chosen yet |
| `blocked` | - | Stopped because a blocker was found |
| `pending` | - | Stopped for a reason other than a blocker, such as the priority dropped or waiting for something |
| `cancel` | - | Decided not to do it |
| `done` | - | Completed |

#### Whose Turn

- When you ask the human for an approval, a decision, or an answer, set the `human-` value of the stage. A question asked in step 3 or during an investigation is `human-impl`; one asked in step 4 stays `human-pr`
- When the human's reply (an answer, a request to fix something, an instruction other than an approval) makes you do a chunk of work (rewriting a document, an agent review, changing code), set the `agent-` value of the stage, and set the `human-` value again when you next ask the human. If you only answer in the conversation or fix a document slightly, keep the `human-` value. An answer to a question asked in step 3 or during an investigation (`human-impl`) goes back to `agent-impl` even if you only answered, except where this section or "Checking the Premise After Approval" says otherwise (a parent whose sub tasks have all ended goes to `human-close`, and an investigation whose direction is to be revised goes to `agent-overview`)
- In step 4, when the human asks in the conversation to change the code, set `agent-impl` as for an event of the pull request, and set `human-pr` back after the agent review and rewriting the PR Explanation
- The close stage has no `agent-` value: when the human's instruction at `human-close` makes you do a chunk of work, set the `agent-` value of the work's stage: `agent-impl` for code or a pull request (redoing a closed pull request, an additional pull request), `agent-overview` or `agent-design` for rewriting the overview or the detailed design. Then follow the usual transitions
- When you resume a `blocked`, `pending`, or `cancel` task, or the human asks for more work on a `done` task, decide the stage and whose turn it is from the documents and the Next Action, and set that `agent-` or `human-` value. A task not started in a session yet goes back to `draft` if it isn't started now
- A sub task or a task split off during design is created with the value of the stage it starts from when this session goes on to work on it: `agent-impl` if Behaviour was approved in the parent's design, `agent-design` if the detailed design is left, `agent-overview` if the overview is to be written. One to be started later in another session is created as `draft`, and its session sets the value of the stage it starts from, judged from its documents and Next Action (not necessarily the overview)
- A parent task whose sub tasks progress is `agent-impl`. List the sub tasks with `saki task search --limit 0 parent:<parent id>`: the result has the parent itself too, so take only the tasks whose `parent` is the parent's id. When the sub tasks are all `done` or `cancel` and the parent is `agent-impl`, the agent that set the last sub task to `done` or `cancel` sets the parent to `human-close`, and its Next Action to deciding whether to set the parent to `done` and which Follow-ups become tasks. If the parent has another value (such as `pending`, or `human-impl` for a question), that agent changes neither the parent's `status` nor its Next Action, and tells the human that the sub tasks have all ended. When the human answers a question asked at the parent (`human-impl`), set the parent back to `agent-impl` if sub tasks are left (the Next Action is the sub tasks left), or to `human-close` if they have all ended, even if you only answered

#### Writing task.yaml

Create and update task.yaml only with `saki task`. Don't write it with sed, an editor, or a heredoc: a value such as a description with `: ` can break the YAML, and then `saki serve` silently drops the task from its list. sed also differs between GNU and BSD. `saki task` writes every value as valid YAML, rewrites only the lines of the key it changes, and writes nothing when nothing changes. Read task.yaml as you like (e.g. with `cat` or `yq`).

A task is given by its task id, without `tasks/`. The tasks directory is `./tasks`: when you have moved to another directory, such as a worktree, give its absolute path with `--tasks-dir`. Run `saki task <command> --help` for the details.

| What | Command |
|------|---------|
| Create task.yaml | `saki task create <task id> --description '<short description>' --type <type> --status <status> [--repository <URL>] [--tag <tag>] [--parent <id>] [--derived-from <id>] [--status-detail <text>] [--due-date <YYYY-MM-DD>]` |
| Set a single value (`name`, `description`, `type`, `status`, `status_detail`, `due_date`, `parent`, `derived_from`) | `saki task set <task id> <key> <value>` |
| Change `type` and `status` together | `saki task set <task id> type <type> --status <status>` |
| Add to a list (`tags`, `derived_tasks`, `repositories`, `issues`, `pull_requests`) | `saki task add <task id> <key> <value>...` |
| Remove from a list | `saki task remove <task id> <key> <value>...` |
| Regenerate the Checklist and the `status` of a project and the projects above it (see "Updating the Project") | `saki task update-project <project id>` |
| Set `session` to this session (see "Recording the Session") | `saki task set-session <task id>` |
| Set `parent_session` to this session (not `parent`) | `saki task set-session --parent-session <task id>` |
| Empty `session` | `saki task set-session --clear <task id>` |

- Quote values for the shell, e.g. the description in single quotes. Put `--` before the arguments when a value starts with `-`, e.g. `saki task set -- <task id> description '-x ...'`, or it is read as a flag
- `status` must be one of the values of the task's type, and values with a control character, such as a tab or a line break, are rejected. If a command fails, fix the arguments as its error says; don't fall back to editing the file
- `assignees` can't be changed with `saki task`: it is set by `saki task create` and edited by humans afterwards
- `session` and `parent_session` are written only with `saki task set-session`, which takes the session from the environment variable `CLAUDE_CODE_SESSION_ID`

#### Recording the Session

task.yaml records two Claude Code sessions, so that `saki serve` opens the right one:

- `session`: the session working on the task. The task's open button in `saki serve` focuses or resumes it, and the events of its pull requests are sent to it
- `parent_session`: the session that only created the task for another task, to be worked on later in another session. It is a record to trace how the task came about: the task's parent button in `saki serve` opens it, but its open button doesn't, and no events are sent to it

The session that works on a task writes itself in `session`, and the session that only creates a task writes itself in `parent_session`:

- In a pane dedicated to the task (your prompt contains "This pane is dedicated to this task. Don't open another pane."), run `saki task set-session <task id>` when you start working on the task, unless `session` is already this session: when you create the task (including a session started from the new task form of `saki serve`) and when you resume it. A session already there is replaced. This covers a human running `/clear` in the pane and asking you to resume the task: the session ID changes, and you write the new one
- When this session goes on to work on a task it created for another task, such as a sub task, a task split off during design, or a task derived from an investigation task, run `saki task set-session <task id>` when you start working on it, but only if its `session` is empty or already this session. If another session is there, the task already has its own session: don't work on it here, and tell the human. Replacing a session is only for a pane dedicated to the task, not for taking a task from another live session
- When you create a task to be worked on later in another session, run `saki task set-session --parent-session <task id>` right after creating its task.yaml. This covers drafts (see "Drafting a Task for Later") and sub tasks or split-off tasks you don't go on to work on in this session
- A session that isn't dedicated to the task and doesn't work on it, such as one that opens a new pane for the task (see "Starting the Flow"), doesn't write `session`. It writes `parent_session` only when it created the task to be worked on later, as above

If `saki task add-session` is mentioned somewhere, it was removed: use `saki task set-session` as above.

## Steps

### 1. Settle the Direction (Human Approves)

1. Create task.yaml with `saki task create --status agent-overview` and generate the documents from the templates. Skip if they already exist. Once the task id is decided, name the herdr tab after the task (see "Naming the herdr Tab")
1. Write Background / What / Why / Scope / Out of Scope
    - This stage confirms that the problem being solved and the direction are right before thinking about details
    - See "Writing the Overview" for how to write it
    - Don't have an agent review it. The overview is for making sure the human and the agent agree on what to do, and the human's review is enough for that. Repeating an agent review until it converges costs time and tokens for little gain at this stage
1. If there are blocking Open Questions, ask the human before asking for the approval (see "Blocking Open Questions")
1. Get the human's approval of Background / What / Why / Scope / Out of Scope, showing the task id with them (see "Task ID"). This becomes the basis for every later decision

#### Blocking Open Questions

Split Open Questions into two kinds.

- Blocking: questions whose answer changes the document under review. In step 1 that is the direction in What / Scope / Out of Scope (e.g. "automatic or an explicit setting?", "fall back or fail?"); in step 2 it is Behaviour
- Non-blocking: everything else. In step 1, questions that only change Behaviour (edge cases, exact failure conditions, which command or message) are non-blocking: write them down for step 2 instead of deciding them in the overview

Ask the human blocking questions as soon as they appear, regardless of how many there are. In step 1, don't ask for the approval while any remain. In step 2, don't enter or continue the agent review loop while any remain.
Reviewing a document with undecided directions makes the reviewer and the writer work out the consequences of every branch, which bloats the document with "if A ... if B ..." and produces rework once the answer comes.

1. Ask with the options and their trade-offs (use AskUserQuestion when available)
1. Reflect the answers in the body, record the decisions and their reasons in details.md, and remove the answered questions from Open Questions
1. If a review in step 2 raises a new blocking question, stop the loop there and ask, then resume

#### Writing the Overview

The overview lets a reader judge the problem and direction without reading code.

Before writing it, look for related tasks with `saki task search` (see "Finding Related Tasks"), and write in Background what they decided or rejected.

- Background: write what the reader needs to know as a premise. What the related features or commands do (e.g. what `aqua vacuum` is, what `--init` is for), the history so far, and so on. Make sure the human never wonders "what was this again?"
- What / Why: write in terms of behaviour as seen by users. Do not write about internal implementation such as function or type names. If needed, write those in Implementation Plan or details.md
  - When the change itself is about internal implementation, such as refactoring, it may talk about internal implementation. Even then, make sure the reader can grasp the premises from Background
- For changes that alter behaviour, write Before / After in What, showing what changes and how by contrast (e.g. the current result and the result after the change when running the same command)
- Where possible, write the current problem in Why as bug reproduction steps to make it easy to picture
  - How To Reproduce: steps (example configuration files and commands)
  - Expected Behaviour: the expected behaviour
  - Actual Behaviour: the actual behaviour
  - This may be omitted for changes it does not fit, such as new features or improvements
- Write Scope / Out of Scope / Open Questions in terms of behaviour as much as possible too
- Write the direction, not the specification. Leave edge cases, exact conditions, and error handling details to Behaviour in step 2: record them in details.md or as non-blocking Open Questions instead of growing What into a specification
- Verify claims about behaviour before writing them (see "Verify Before Writing")

#### Finding Related Tasks

Past tasks hold discussions, decisions, rejected options, and Follow-ups that the current task should build on.
Find them with `saki task search`, which searches the name, the description, and the documents of the tasks, and prints the matched tasks as JSON, the most relevant first.

```sh
saki task search herdr tab
saki task search herdr -status:cancel type:implementation
saki task search https://github.com/suzuki-shunsuke/saki/pull/53
```

- The query has the syntax of `saki serve`'s search box: words (all must match), and `<key>:<values>` / `-<key>:<values>` for `type`, `status`, `assignee`, `parent`, `tag`, `repo`, `issue`, and `pr`. A value ending with `*` matches by prefix (e.g. `status:human-*`). `parent:<id>` matches the children of `<id>` and `<id>` itself, and `parent:*` the tasks with a parent. `saki task search` prints at most 20 tasks unless `--limit` is given: give `--limit 0` to list every child. `-word` doesn't exclude a word. Run `saki task search --help` for the details
- Each task in the output has `path` and `documents`, and `matches`, the lines of the documents containing a word. Read `matches` first, and read the documents of the tasks that look related
- Give the tasks directory's absolute path with `--tasks-dir` when you have moved to another directory, such as a worktree

#### Verify Before Writing

Before writing a claim about how code, a command, or a tool behaves (e.g. "X does not read tfvars", "Y fails on a syntax error", "Z runs in each directory"), confirm it yourself by reading the code or actually running the command, and record what you ran and its output in details.md.
If you cannot verify it, say so in the document instead of stating it as fact.
Unverified claims make the reviewer verify and correct them, which adds review rounds, and a wrong premise can lead the human to a wrong decision.

### 2. Settle the Specification (Human Approves)

1. Check the premise of the approved overview once (see "Checking the Premise After Approval")
1. Design the details for implementation, and write the discussion in details.md
1. Write the specification and behaviour the implementation must satisfy in Behaviour, and the implementation approach in Implementation Plan. Like the overview, write Behaviour in terms of behaviour as seen by users, and put function names and the like in Implementation Plan
1. If there are blocking Open Questions, ask the human before the agent review (see "Blocking Open Questions")
1. Have an agent review the specification and implementation approach together, and repeat until it converges
1. Get the human's approval of Behaviour. Implementation Plan is not subject to approval

#### Checking the Premise After Approval

Right after the human approves the overview, before starting the next work, check once yourself whether the task is still worth doing and whether its premises are right.
No agent reviews the overview before the approval, and rejecting a task before the human and the agent agree on what it is would be too early. After the approval, what the task is has been settled, so this is the time to check it.

This check is done at these points:

- An implementation task: at the start of step 2 of Steps, before designing the details
- An investigation task: at the start of step 2 of "Investigation Tasks", before investigating
- A project: in step 3 of "The Flow of a Project", after the approval and before creating and linking the tasks

Check the following:

- Whether the task is still needed. For example, it may already be solved by another change, or its goal may be reached in another way
- Whether the premises written in Background and Why are right. For example, whether the behaviour they describe is still so on the latest default branch, and whether the problem still reproduces

Do it yourself, not with a subagent, and only once: this is not a review loop. Record what you checked (the commands you ran and the code you read) and the results in details.md.

- If you find no problem, go on to the next work without asking the human
- If you find a problem, don't go on. Tell the human what the problem is, and ask what to do (e.g. revise the overview, cancel the task, or go on as it is). Write the question as the Next Action, and set `status` to `human-design` for an implementation task and `human-impl` for an investigation task. A project has no Next Action: write the question in its `status_detail`, and its `status` stays `not-started`
- If the human chooses to revise the overview, set `status` back to the value of the overview's stage (`agent-overview` for an implementation task and an investigation task, and `human-overview` when asking for the approval again; a project stays `not-started`), set the Next Action to that of writing the overview (for a project, `status_detail`), revise it, and ask for the approval again. After the approval, don't repeat this check: go on to the next work, because the human approved the revised overview knowing the problem

A task brought into the flow from an existing pull request (see "When a Pull Request Already Exists") skips this check: the change already exists, and the human approves the overview and Behaviour together.

### 3. Proceed Autonomously (AI Runs)

1. Implement
1. Create the pull request, and add its URL to `pull_requests` in task.yaml at once. `saki serve` finds the sessions to notify of the pull request's events by `pull_requests` (see "When Notified of a Pull Request Event")
1. Have an agent review the pull request, and repeat until it converges
1. Write the PR Explanation (see "PR Explanation Format"). It is a document for humans, so write it against the code as it stands after review has finished changing it

Create a dedicated git worktree for implementation, and record its path in details.md (see "Recording the Worktree"). Don't delete it when the pull request is merged: it is removed when the task is cleaned up (see "Cleaning Up a Finished Task").

At this stage, follow these rules.

- If the approved Background / What / Why / Scope / Out of Scope / Behaviour needs to change, do not decide on your own; ask the human, update the documents, then proceed
- If a problem with the implementation approach is found, fix the Implementation Plan before implementing
- Do not include out-of-scope comments or improvements in the pull request; write them in Follow-ups. Do not create issues
- For each review comment, record in details.md whether it was accepted or rejected and why

### 4. The Human Decides

1. Tell the human that the final documents and the PR Explanation are ready, and that they can be read with the task's `docs` button in `saki serve`, giving the URL of the task's panel: `http://127.0.0.1:8080/?task=<task id>`. Don't open a browser. Write the default port 8080: when the human runs `saki serve` on another port (`--port` or `SAKI_PORT`), the human reads it as theirs. Don't check whether `saki serve` is running; the human starts it if it isn't. The human reads the final documents, the decision log in details.md, and the PR Explanation, and asks questions in conversation with the agent. The agent answers and, if needed, reflects the answers in the documents and the PR Explanation (the panel of `saki serve` shows the saved documents automatically)
1. Set `status` to `human-pr`. The human decides on the pull request
1. The human decides which Follow-ups become tasks, and the agent creates them. The human may decide them before or after the merge
    - Create each as a draft (see "Drafting a Task for Later"). Its overview is reviewed and approved in its own session when it is started
    - In the original task's Follow-ups, write the task id next to each item
1. The human merges. Once the pull requests are merged or closed, set `status` to `human-close` (see "When Notified of a Pull Request Event"), and the human decides whether to set the task to `done` or `cancel`. Set it as the human says
1. Once the task is `done` and nothing is left for the human, clean it up (see "Cleaning Up a Finished Task")

## When Notified of a Pull Request Event

Follow this when told of an event of a pull request in `pull_requests` of the task: by a prompt from `saki serve` (`saki serve: pull request event: <event> <URL>. ...`), sent when the human pastes `notify <URL>` into its form or when `saki serve` finds the event by fetching the pull requests of the tasks from GitHub at an interval, or by the human. A prompt from the interval may list several events, separated by `; ` (`<event> <URL>; <event> <URL>. ...`): follow this section for each of them, in the order the prompt lists them.
The events are `updated` (commits were added; the URL is the pull request's), `comment`, `review`, and `review comment` (the URL is the comment's or the review's), and `merged` and `closed` (the pull request was merged, or closed without being merged; the URL is the pull request's). `merged` and `closed` come only from the interval, not from `notify <URL>`, and come whoever merged or closed the pull request, including the human.
In every case, record in details.md the event, the `status` when it came, and what you did.

- `merged`, `closed`
    - An implementation task whose `status` is `agent-impl`, `human-impl`, or `human-pr`, or `agent-design` or `human-design` while bringing an existing pull request into the flow: if no pull request in `pull_requests` is still open, set `status` to `human-close`, stopping the work if it was `agent-impl`. Set the Next Action to deciding whether to set the task to `done` or `cancel` (for a closed pull request, whether to redo it), and which Follow-ups become tasks if not decided yet. If another pull request is still open, don't change `status`
    - Any other `type` and `status` (an investigation task, `draft`, `pending`, `agent-overview`, and so on): don't change `status`
    - In either case, don't change the documents, and don't set `done` or `cancel` or clean the task up on your own. Tell the human which pull request was merged or closed, adding the other pull requests in `pull_requests` still open if any, and ask what to do next. Do the same when you already know of it, such as right after merging it as the human told you: set `human-close` then without waiting for the event, or `done` if the human told you to finish the task at the same time
- Investigation task (`type: investigation`): don't change `status`. Record the event in details.md: the new commits for `updated`, and the contents read with `gh` for the others. If it bears on the Findings or the Conclusion, tell the human and ask whether to reflect it; otherwise just tell the human it was recorded
- Bringing an existing pull request into the flow (`agent-design` or `human-design` with the pull request in `pull_requests`, before the overview and Behaviour are approved, see "When a Pull Request Already Exists"): don't compare heads. Revise the documents being written to match the pull request's current head, comment, or review. At `human-design`, set `agent-design` while revising, then set `human-design` back and ask for the approval again with what changed
- Step 3 (`agent-impl` and `human-impl`) and step 4 (`human-pr`) of Steps. `status` tells the step
    - `updated`
        - First compare the pull request's current head with the head the PR Explanation describes (`head:` in pr-explanation.md), or with the worktree's head when there is no PR Explanation yet. If they are the same, don't change `status`; tell the human there is no new commit, and stop
        - In step 3 at `agent-impl`: bring the new commits into the worktree (e.g. `git pull`) and go on. The agent review and the PR Explanation that follow are done against the new head
        - In step 3 at `human-impl`: keep `human-impl` until the human answers. Bring the new commits into the worktree and record them in details.md. Once the answer comes and `status` is back to `agent-impl`, go on against the new head
        - In step 4: set `status` to `agent-impl`. Check the diff from the head the PR Explanation describes to the new head, have an agent review the diff under the same rules as step 3, rewrite the PR Explanation against the new head, and set `status` back to `human-pr`. If a question to the human was open in step 4, do the same, and keep the question as the Next Action
    - `comment`, `review`, `review comment`
        - Read the comment or the review of the URL with `gh`
        - Handle it as the review comments of step 3: fix it if it is within Scope, write it in Follow-ups if it is out of scope, and ask the human if an approved section needs to change. Record in details.md whether it was accepted and why
        - In step 3 at `human-impl`: keep `human-impl` until the human answers. Record the comment or the review in details.md without handling it yet, and tell the human if it bears on the question. Once the answer comes and `status` is back to `agent-impl`, handle the recorded ones as above
        - Post replies or comments to GitHub only when the human tells you to
        - In step 4, to change the code, set `status` to `agent-impl` as for `updated`, have an agent review the change under the same rules as step 3, rewrite the PR Explanation, and set `status` back to `human-pr`
- Any other `status` (`done`, `cancel`, `pending`, `human-close`, and so on): do nothing; tell the human the event came, and ask whether to go on. If the human tells you to redo a closed pull request at `human-close`, set `agent-impl`

Update the Next Action along with `status` (see "The Head of the Task Document").

## Investigation Tasks

If what to do (What) is not yet clear and investigation or organizing information is needed to decide it, create an investigation task.
An investigation task's What is "investigating and organizing information" itself. Once what to do concretely is decided, create a separate task to implement it.

Proceeding as an implementation task with a vague What leaves Scope / Out of Scope unsettled, so they cannot serve as review criteria.
Separating investigation from implementation lets the human approve the investigation's conclusion (what to do) before the implementation task starts through the normal flow.

- Set `type` in task.yaml to `investigation`, and generate the document from `saki skill show dev-flow templates/investigation.md`
- Do not change code or create pull requests. Even if you write code experimentally for verification, do not turn it into a pull request
- Even if What becomes clear during the investigation, do not proceed directly to implementation. Have the human approve the conclusion, and create an implementation task

### 1. Settle the Investigation's Direction (Human Approves)

1. Create task.yaml with `saki task create --type investigation --status agent-overview` and generate the document from the templates. Skip if they already exist. Once the task id is decided, name the herdr tab after the task (see "Naming the herdr Tab")
1. Write Background / What / Why / Scope / Out of Scope
    - Background: what is already known and the history, as premises for the investigation
    - What: what to investigate and organize
      - Questions: the questions the investigation should answer. Write them concretely as a bullet list (e.g. "Which job is hitting X's rate limit?", "Should we choose option A or option B?")
      - Done When: the condition for ending the investigation (e.g. "All Questions are answered and one option to implement has been chosen")
    - Why: why the investigation is needed. What is undecided, and what will be decided from the investigation's conclusion
    - Scope / Out of Scope: what is and is not investigated
1. Get the human's approval, showing the task id with it (see "Task ID"). Don't have an agent review it, as in step 1 of Steps. If there are blocking questions about the direction, ask them before asking for the approval

### 2. Investigate (AI Runs)

1. Check the premise of the approved direction once (see "Checking the Premise After Approval")
1. Investigate. Look for related tasks too (see "Finding Related Tasks"). Record what you looked into, what you tried, and the sources (URLs, commands and their output, etc.) in details.md as primary information
1. In Findings, summarize what was learned for each Question. Show the evidence with links to details.md or the sources
1. In Conclusion, write the investigation's conclusion (what to do and not do). If there are multiple options, write a comparison and the recommended option
1. In Next Tasks, write candidate tasks to create from the conclusion. Write each in enough detail to convey an outline of its What / Why / Scope
    - Next Tasks are the tasks needed to carry out the conclusion. Write out-of-scope improvements found along the way in Follow-ups instead. Don't write the same item in both
1. Have an agent review it, and repeat until it converges. Have it check that the Questions are answered, that the Findings are based on evidence, and that the Conclusion follows from the Findings

If the approved Questions / Scope cannot produce an answer, or the investigation's direction needs to change, do not decide on your own; ask the human, update the document, then proceed.

### 3. Decide on the Conclusion (Human Approves)

1. Get the human's approval of Findings / Conclusion / Next Tasks. If there are Follow-ups, the human also decides which of them become tasks
1. Create a new task for each approved Next Task (`type: implementation`, or `type: investigation` if further investigation is needed)
    - In the new task's Background, write the investigation task's conclusion and a link to the investigation task's document
    - Set both `derived_from` / `derived_tasks` in task.yaml
    - Create each as a draft (see "Drafting a Task for Later"). Its overview is written from the investigation's conclusion, and reviewed and approved in its own session when it is started
1. Create a new task for each Follow-up the human chose
    - Create each as a draft (see "Drafting a Task for Later"). Its overview is reviewed and approved in its own session when it is started
    - In the investigation task's Follow-ups, write the task id next to each item
    - Don't set `derived_from` / `derived_tasks` (see "task.yaml")
1. Set the investigation task's `status` to `done`
1. Once nothing is left for the human, clean the investigation task up (see "Cleaning Up a Finished Task")

## Projects

A project (`type: project` in task.yaml) is a unit above tasks: it groups the tasks done for one goal, so that a human can see where the whole stands and explain it to others.
As tasks run in parallel with AI, each task moves fast, but the overall picture gets lost. A project fills that gap.

- A project's document is for humans to read and explain to others. Don't write details such as Behaviour or Implementation Plan: link to each task's document instead
- A project creates no pull request, so it has no `pr-explanation.md`
- A task may belong to no project. Nothing changes for such tasks
- saki generates the project's Checklist and `status` from the task.yaml of its children (see "Updating the Project"). Nobody writes them by hand

### The Project Document

Generate `<project id>.md` from `saki skill show dev-flow templates/project.md`. It starts with the title and the short description, followed by Status, Goal, Due Date, Why, and Background. Status comes first because it changes most often.
Unlike other tasks, a project's document has no Next Action: the Checklist tells what is going on and what waits for whom.

- Status: holds the Checklist, a table of what to do to reach the Goal, one item per row. "The Checklist" in this section means this table. saki generates it between the two marker lines of the template (`<!-- saki:checklist:start -->` and `<!-- saki:checklist:end -->`). Don't write between them by hand: it's overwritten. The project's overall status isn't written in the document: it is in task.yaml's `status`, shown in `saki serve`'s list
    - status: the row's status, as `<emoji> <label>` (see "Project Status Values")
    - due date: the child's `due_date`
    - check: a link to the child's document, with the title of the document. An item's description, without a link
    - status detail: the child's `status_detail`. For a task with sub tasks and a child project, saki adds the numbers of their statuses (e.g. `implementing X (sub tasks: 🏃 1 ✅ 2)`, `waiting for the review of [the PR](...) (⏳ 1 ⚪ 3 ✅ 2)`)
    - The labels are in English. When you write the document in another language, write it in the start marker as `lang=<language>`, e.g. `<!-- saki:checklist:start lang=ja -->`. `en` and `ja` are supported
    - You may write text outside the markers, such as a note before the table
- Goal: the ideal state the project reaches
- Due Date: why the project's target date is that date, with links (OKRs, announced deadlines, and so on) if any. Write "Undecided" if not decided. Don't write the date itself here: it is kept only in `due_date` of the project's task.yaml, so that it isn't written in two places which can differ. The human decides the date: set it with `saki task set <project id> due_date <YYYY-MM-DD>` (empty if undecided), or the human edits it in the parent project's Checklist in `saki serve`. The date is shown in the `due_date` column of `saki serve`'s list and in the parent project's Checklist, which is ordered by it. Leave the dates already written in the Due Date of existing projects as they are
- Why / Background: why the project is done, and what a reader needs to know as a premise

Each row of the Checklist is a child: a task, a child project, or an item with `parent: <project id>` in its task.yaml.

- A task: the row's task does the item. Usually one row per task
- A child project: an item too large for one task (see "Nested Projects")
- An item: work without a task, such as work a human does by hand or waiting for another team (see "Items")

The rows are ordered by `due_date`, the rows without it last, and then by the task id.

### Items

An item (`type: item` in task.yaml) is a row of a Checklist without a task.

- It has only task.yaml: no `<task id>.md`, no details.md, no worktree, and no steps of this flow
- Create it with `saki task create <item id> --type item --parent <project id> --description '<what to do>' [--due-date <YYYY-MM-DD>] [--status-detail '<text>']`. Its `status` is one of "Project Status Values" (`not-started` by default), and is the row's status as it is
- The project's session or the human updates its `status` and `status_detail` with `saki task set`
- When the item's work is to be done as a task, turn the item into the task instead of creating another task, so that the row isn't doubled and keeps its place: `saki task set <item id> type implementation --status draft` (`investigation` for an investigation), and generate its documents from the templates as for a draft (see "Drafting a Task for Later"). Then run `saki task update-project <project id>`
- A session opened for an item only updates its `status` and `status_detail` as the human says. It's cleaned up as "Cleaning Up a Finished Task" says, reading `done` and `cancel` as `completed` and `cancelled`

### Project Status Values

A row's status and the project's overall status use these values. Projects and items have them in task.yaml's `status`. `blocked` is the same as the status of implementation and investigation tasks, so that `status:blocked` in `saki serve` lists everything stopped by a blocker; the other values don't overlap with the tasks' `status`.

| task.yaml | Emoji | Label (en) | Label (ja) |
|-----------|-------|------------|------------|
| `not-started` | ⚪ | Not started | 未着手 |
| `in-progress` | 🏃 | In progress | 進行中 |
| `blocked` | 🚨 | Blocked | 問題あり |
| `waiting` | ⏳ | Waiting | 待ち |
| `completed` | ✅ | Completed | 完了 |
| `cancelled` | 🚫 | Cancelled | 中止 |

The stages of a project and its `status`. Write the stage in the project's `status_detail` while the project isn't running, so that the row of a child project in its parent tells it:

| Stage | `status` |
|-------|----------|
| Writing the project, waiting for the human's approval, checking the premise, creating and linking the tasks of the Checklist | `not-started` |
| Running | generated from the Checklist (see "Updating the Project") |
| Every row is completed or cancelled | `waiting` (generated): the human decides whether the Goal is reached |
| Completed / Cancelled | `completed` / `cancelled` |

### Linking a Task to a Project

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

### The Flow of a Project

1. When a human asks to create a project, create task.yaml with `saki task create <project id> --type project` (`status` is `not-started`) and generate `<project id>.md` from the templates, and write the Goal, Due Date, Why, and Background, and the proposed Checklist. Write the proposed Checklist as a table in the Status section outside the markers, with the kind of each row (a task to create, a child project to create, an existing task to link, or an item), and record the kinds in details.md. saki writes a table with only the header between the markers; leave it. Ask the human for the due date and its reason: set the date with `saki task set <project id> due_date <YYYY-MM-DD>` (empty if undecided), and write the reason in Due Date. Don't write the project in `parent` of existing tasks yet: once linked, the project's `status` is generated from them before the approval. Name the herdr tab after the project as "Naming the herdr Tab" says
    - Write it so that a human can read and explain it, without too much detail, with a Checklist enough to reach the Goal, and with the right kind for each row. Don't have an agent review it, as in step 1 of Steps
    - Write the stage in `status_detail` (e.g. "writing the project", "waiting for the approval of the project")
1. Get the human's approval of the Goal, Due Date, Why, the Checklist, and the kind of each row, showing the project id with them
1. Check the premise of the approved project once (see "Checking the Premise After Approval")
1. Create and link the children as approved: write the project in `parent` of the existing tasks (see "Linking a Task to a Project"), create the tasks and child projects as drafts (see "Drafting a Task for Later"), and create the items. Then delete the proposed table, set the project's `status_detail` to a word on the whole or empty it, and run `saki task update-project <project id>`. Each task or child project is started by the human from `saki serve`
1. From here on, saki keeps the project up to date as the children are updated (see "Updating the Project"). Clean up the project's session as "Cleaning Up a Finished Task" says: it isn't needed while the project runs

When the human decides that the Goal is reached or that the project is cancelled, set `status` to `completed` or `cancelled`, update `status_detail`, and clean it up (see "Cleaning Up a Finished Task").

When a question arises while working on a project (for example in "Checking the Premise After Approval"), ask the human directly in the session, and write it in the project's `status_detail` while waiting for the answer.

### Changing an Approved Project

- Changing the Goal, the due date, or Why needs the human's approval. Set the new date in `due_date`, and update the reason in Due Date if it changes. A due date the human changed in `saki serve` is already approved
- Ask the human before adding or removing a row of the Checklist, except for the rows added without asking in "Linking a Task to a Project"
- Updating statuses and status details needs no approval. Change due dates as the human says
- While the project runs, ask the human these questions directly in the session where they arise

### Updating the Project

saki generates the Checklist of a project and its `status` from the task.yaml of its children. When `saki task create`, `set`, `add`, or `remove` changes a task.yaml, saki follows `parent` up from the task, before and after the change, and regenerates the projects on the way, the deepest first. Don't write the rows or the project's `status` by hand.

- The agent of a row of the Checklist (a task whose `parent` is a project): whenever it changes the task's `status` or Next Action, it updates the task's `status_detail` with `saki task set <task id> status_detail '<text>'`
- The agent of a sub task: whenever it changes its `status`, it updates the `status_detail` of the parent if the parent's needs to change (saki adds the numbers of the sub tasks)
- The human or the project's session: updates the `status` and `status_detail` of items, and the `due_date` of the children as the human decides (`saki task set <task id> due_date <YYYY-MM-DD>`). The human may also edit the due dates of the rows in the project's Checklist in `saki serve`, which sets `due_date` as `saki task set` does

The status detail is the current situation in a few words, based on the task's Next Action, so that a reader sees whose turn it is and what it waits for, with links such as the pull requests in `pull_requests` (e.g. "waiting for the approval of the overview", "waiting for the review of [the PR](...)"). It is shown in the parent project's document, so write a link as an absolute URL or as `../<task id>/...`.

When a task.yaml or a document changes without `saki task`, the Checklist isn't regenerated. Run `saki task update-project <project id>` then: for example after deleting a task, changing a task.yaml by hand, resolving a conflict of tasks/ with git, or changing the title of a child's document.

#### A Row's Status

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

#### Combining Statuses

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

### Nested Projects

A large project may have a child project for a row too large for one task.

- Write `parent: <parent project id>` in the child project's task.yaml. saki adds its row to the parent's Checklist, and regenerates the parent when the child project's Checklist changes. A project has at most one parent. There is no limit to the depth, but don't make a cycle
- A child project goes through its own flow (see "The Flow of a Project") and is approved in its own session
- When creating a child project as a draft, decide its id as "Task ID" says, create task.yaml with `saki task create <project id> --type project --parent <parent project id> --status-detail '<the stage, e.g. an unreviewed draft exists>'` (`status` is `not-started`), record this session in its `parent_session` with `saki task set-session --parent-session <project id>` (see "Recording the Session"), generate `<project id>.md` from the templates (`templates/project.md`), and write only what the parent's row tells in the Goal, Why, and Background. Write the parent project in Background. The proposed Checklist may be empty. Create details.md, and record which project and row it came from, and what the human said about it. Then run `saki task update-project <parent project id>`. In the child project's session, start from step 1 of "The Flow of a Project", revising the draft

## Cleaning Up a Finished Task

When a task is finished, remove its worktrees and close the herdr pane the session runs in, so that finished tasks don't pile up as panes and tabs in herdr and as worktrees on disk.
This applies to implementation tasks, investigation tasks, and projects alike.
For a project and an item, read `done` and `cancel` below as `completed` and `cancelled`, and read the condition on the Next Action as "nothing is left for the human to decide or answer in this session", because they have no Next Action. A project's session is also cleaned up once it has created and linked the children of the Checklist (step 4 of "The Flow of a Project"), with the same conditions except the first. While the project runs, saki regenerates it as its children are updated. A project and an item create no worktree.

### When to Clean Up

At the end of a turn responding to a human message, clean up only when all of the following hold. Otherwise don't, and wait for the human's next message as usual.

1. The task's `status` is `done` or `cancel`
1. Nothing is left for the human to decide or answer: the Next Action is "None (done)" or "None (cancelled)", and deciding which Follow-ups become tasks and creating them are finished
1. This turn's reply has nothing the human needs to read, such as an answer to a question, material for a decision, or a report of a failure. If it has, don't clean up in this turn (don't remove the worktrees either): reply, end the reply with a sentence saying that sending any message will clean the task up, and wait. Clean up in a later turn whose reply has nothing to read (a short reply such as "ok" from the human is enough)
    - Things already recorded in the documents, such as a report that the task was set to `done` or `cancel` or the ids of tasks created from Follow-ups, don't count as something to read
1. This session won't go on to work on another task afterwards (for example writing the overview of a task derived from an investigation task)

This is not limited to the session that set `done` or `cancel`. A session that reopens a finished task to reread documents or ask questions follows the same conditions: it doesn't clean up in a turn that answers a question, and cleans up in a turn with nothing to read.

However, don't clean up in the turn responding to the prompt that starts the session (the prompt sent by `saki serve`'s open button or its new task form, or the human's first request), because the human may have opened the task to reread it or ask questions. Clean up only in a turn after the human has sent another message in the session.
When a session that cleaned up is resumed (for example by `saki serve`'s open button, which sends no prompt), treat the human's first message after the resume the same as a prompt that starts the session, and don't clean up in the turn responding to it. You can tell such a session because its last turn ended by closing the pane, or because details.md records that the task was cleaned up and the pane closed.

### What to Do

Do the following in this order.

1. Remove every worktree whose path is recorded in details.md (see "Recording the Worktree"). Pass the worktree to `-C`, because tasks/ and the worktree are usually in different repositories and the command must work whatever the current directory is. Don't pass `--force`

    ```sh
    test -d <path> && git -C <path> worktree remove <path>
    ```

    - If the directory no longer exists (`test -d <path>` is false), skip that path. It doesn't count as a failure
    - Don't remove worktrees that aren't recorded in details.md, such as those of tasks started before this rule: the agent didn't necessarily create them, and they may be the human's. Say nothing about them
    - A task that created no worktree (such as a usual investigation task) skips this step
    - If any worktree can't be removed (git refuses because of uncommitted changes or untracked files, for example), don't go on to step 3 (don't close the pane). Record in details.md the worktrees removed so far, tell the human which worktree couldn't be removed and why, and wait. Don't pass `--force` or discard the changes on your own judgment. After handling the human's instruction, follow "When to Clean Up" again
    - Don't delete branches. Unpushed commits of a cancelled task stay on its branch
1. Record the cleanup in details.md: the date, the paths of the removed worktrees, and, if step 3 will close the pane, that the pane is closed. The human can't read your last message once the pane is closed, so the record is kept in the document
1. Last, close your herdr pane. If the tab has no other pane, herdr closes the tab too; otherwise the tab stays. Closing the pane stops you, so put nothing after it

    ```sh
    herdr pane close "$HERDR_PANE_ID"
    ```

    - Only an agent whose prompt contains "This pane is dedicated to this task. Don't open another pane." closes its pane. An agent without that sentence, or without the environment variable `HERDR_PANE_ID` (running outside herdr), doesn't close any pane, and says nothing about it
    - If `herdr` isn't found or returns an error and the pane isn't closed, you are still running: add to details.md that the pane wasn't closed, so that the record matches what happened, and tell the human in a sentence. Don't retry

### Recording the Worktree

- When you create a worktree for the task (step 3 of Steps, or when recreating one on resuming a task), record its absolute path in details.md, so that `git -C <path>` points at the same worktree whatever the current directory is
- If a task creates more than one worktree (in several repositories, or recreated on resuming), record each of them

## Review Rules

- Have a subagent with a fresh context do the review, and pass it only the documents (the pull request, for pull request reviews). Passing the writer's context drags the reviewer toward the writer's conclusions
- Have the reviewer report only comments that need fixing in light of the document's purpose and scope. Do not have it report matters of taste or nits
- In reviews of Behaviour, also have it check that it follows "Writing the Overview" (premises are written, it is not written in terms of internal implementation)
- Write out-of-scope comments in Follow-ups
- Finish when no comments that need fixing remain. There is no upper limit on the number of rounds
- If the same point goes back and forth, stop the loop and ask the human
- If a comment's fix depends on an undecided blocking Open Question, do not write out every branch; stop the loop and ask the human (see "Blocking Open Questions")

## PR Explanation: Purpose and Contents

Purpose:

- A document to assist human review

What to write:

How to write it depends on the pull request, but code changes generally include the following.

- At the top, write a short summary of the changes per module unit (Package in Go)
- Structure the body around the order in which the code is read (the execution flow), and in that order describe the role, callers, and changes of each changed function, type, etc.

The following is an example for a change to code written in Go.

- At the top, write a short summary of the changes per Package
- Structure the body around the order in which the code is read (the execution flow), and in that order describe what each changed function does, where it is called from, and what changed

What to write in every pull request:

- Places you want the human to look at. In step 3 the AI decides autonomously, so let the human verify those decisions
  - Places where the implementation differs from the Implementation Plan, and why
  - Places with side effects or risks that you especially want checked
  - What tests confirm and what they do not

How to write:

- Only refer to Behaviour for the specification and Implementation Plan for the implementation approach; do not duplicate them. Focus on explaining the code
- Point to code locations with GitHub links pinned to a commit SHA (`https://github.com/<owner>/<repo>/blob/<commit SHA>/<path>#L<start>-L<end>`), so the links do not drift when the pull request is updated
- Attach the corresponding code snippet to each item of the explanation

## PR Explanation Format

Write the PR Explanation in Markdown in `tasks/<task id>/pr-explanation.md`. Order each step as "explanation → link → code snippet", so reading from top to bottom follows the order in which the code is read.

````markdown
# PR Explanation: <pull request title>

<pull request URL> head: <commit SHA>

## TL;DR

<a few lines>

## Summary of Changes

| Module | Changes |
|--------|---------|
| pkg/foo | ... |

## Places to Look At

- ⚠️ <something that needs a decision>: <details>
- <something to check>: <details>

## Tests

- Confirmed: ...
- Not confirmed: ...

## Code Walkthrough

### 1. <step heading> (pkg/foo)

<the role of this function, where it is called from, what changed>

[pkg/foo/foo.go#L40-L44](https://github.com/<owner>/<repo>/blob/<commit SHA>/pkg/foo/foo.go#L40-L44)

```diff
 func Foo() error {
-	return bar()
+	if err := bar(); err != nil {
+		return fmt.Errorf("bar: %w", err)
+	}
+	return nil
 }
```

### 2. ...
````

- Limit snippets to the range needed for the explanation. Do not paste whole files or whole hunks
- Use `diff` to show changes, and a code block in the relevant language to show new code or surrounding context
- In the PR Explanation section of `<task id>.md`, write only the TL;DR and a link to `pr-explanation.md`; do not write the same content twice

For pull requests whose diff is too long to read comfortably in Markdown, you may generate HTML with the code on the left and the explanation on the right. See `saki skill show dev-flow references/pr-explanation-html.md` for the steps.
