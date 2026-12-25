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

## How to Read the Instructions

These core instructions are only what every task needs. The rest is in the files below, each printed by `saki skill show dev-flow <path>`. Always read the files that apply to the work before doing it.

- When you start working on a task in a session (creating it, starting a draft, or resuming it), read `steps/start.md` first
- Then read the file of the stage the task is at, and, as events and work come up, the files for them
- The files in `shared/` are shared with pr-review. The files below tell when to read them, and they are printed in the same way, such as `saki skill show dev-flow shared/worktree.md`
- Print one file per command. The output of several files can be too long for the Bash tool, and is cut off
- You don't need to read a file again in the same session. Read it again if the conversation was summarized and its contents are no longer in your context
- `saki task create` and `saki task set` print the file of the new stage when it changes. If you are following another file then, such as `topics/pr-event.md`, go on with it

### Files for Each Stage

"Steps" in these instructions means the four steps of an implementation task: `steps/overview.md` (step 1), `steps/design.md` (step 2), `steps/implement.md` (step 3), and `steps/decide.md` (step 4).

| `type` | `status` | File |
|--------|----------|------|
| `implementation` | `agent-overview`, `human-overview` | `steps/overview.md` |
| `implementation` | `agent-design`, `human-design` | `steps/design.md`. While bringing an existing pull request into the flow, `topics/existing-pr.md` instead |
| `implementation` | `agent-impl`, `human-impl` | `steps/implement.md`. For a parent task split into sub tasks, `topics/sub-tasks.md` instead |
| `implementation` | `human-pr`, `human-close` | `steps/decide.md` |
| `investigation` | `agent-overview`, `human-overview`, `agent-design`, `human-design`, `agent-impl`, `human-impl`, `human-pr`, `human-close` | `steps/investigation.md` |
| `implementation`, `investigation` | `done`, `cancel` | `steps/cleanup.md` |
| `project` | `not-started`, `in-progress`, `blocked`, `waiting` | `topics/project.md` |
| `project` | `completed`, `cancelled` | `steps/cleanup.md` |

`draft`, `blocked`, and `pending` of an implementation task and an investigation task don't tell the stage. Decide the stage to start or resume from as `steps/start.md` says, and read the file of that stage.

### Files for Each Event or Kind of Work

| When | File |
|------|------|
| You start working on a task in a session: creating it, starting a draft, or resuming it | `steps/start.md` |
| You create a task, including a sub task and a draft | `topics/create-task.md` |
| You create a task in another task's session, to be started later | `topics/draft.md` |
| You write or revise an overview at another stage, such as for a draft or an existing pull request | `steps/overview.md`, or `steps/investigation.md` for an investigation task |
| The overview was approved, and you check its premise | `topics/premise-check.md` |
| You write or rewrite the PR Explanation | `topics/pr-explanation.md` |
| You are told of an event of a pull request: an update, a comment, a review, a merge, or a close | `topics/pr-event.md` |
| You bring an existing pull request into the flow, until the overview and Behaviour are approved | `topics/existing-pr.md` |
| You split a task into sub tasks or split a task off, start such a task from `draft`, work on a parent task, or set a sub task to `done` or `cancel` | `topics/sub-tasks.md` |
| The human asks to change a task id | `topics/rename-task.md` |
| You create or work on a project or an item, or create or work on a task of a project | `topics/project.md` |
| A task is finished, and you clean it up | `steps/cleanup.md` |

## Local Supplements

Organizations and projects may add their own rules to this flow (e.g. the language of documents, pull request conventions).
Before starting, check for them and read them if they exist.

- A skill named `dev-flow-local`
- `.claude/dev-flow.md` in the repository

Where a supplement conflicts with this skill, follow the supplement.

## Document Layout

```
tasks/
  <task id>/
    task.yaml
    README.md
    details.md
    pr-explanation.md
```

- The agent decides `<task id>` without asking the human (see "Task ID" in topics/create-task.md)
- Create documents per task. If you decide to split a task during design, split the documents too. Scope / Out of Scope is the criterion for whether to accept review comments, so if it is not split per task, judgments become inconsistent
  - When creating multiple pull requests, create documents per pull request as sub tasks, and make each pull request's scope clear. Reduce rework by settling the pull requests needed for the whole parent task and each pull request's specification before creating any pull request
- `task.yaml`: the task's metadata, created with `saki task create` (see "task.yaml")
- `README.md`: the main document, which a human reads first, generated from `saki skill show dev-flow templates/design.md` (`saki skill show dev-flow templates/investigation.md` for investigation tasks, `saki skill show dev-flow templates/project.md` for projects). It has the same name in every task, so that it's clear which document to read first, and GitHub shows it when the task's directory is opened. It starts with a short description of the task and the Next Action (see "The Head of the Task Document"). A project's document has no Next Action (see "The Project Document" in topics/project.md). In this document, `README.md` means this file in the task's directory, not the README of a repository
- `details.md`: records what was discussed with the agent during design and the decisions made in review. Keeping it as primary information matters, but it grows large, is hard for humans to get the point of, and wastes context if the agent reads it all every time, so keep it separate from `README.md`
- `pr-explanation.md`: the PR Explanation (see topics/pr-explanation.md). Not created for investigation tasks and projects

### The Head of the Task Document

The task's `README.md` starts with a short description of the task and the Next Action, so that opening it tells at once what the task is and what to do next.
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
| Step 4 of Steps: the pull requests were merged or closed (see "When Notified of a Pull Request Event" in topics/pr-event.md), or the sub tasks all ended | `human-close` | Deciding whether to set the task to `done` or `cancel` (for a closed pull request, whether to redo it), and which Follow-ups become tasks if not decided yet ("Decide whether to finish the task") |
| Step 1 of investigation tasks: writing the investigation's direction | `agent-overview` | Writing the investigation's direction ("Write the investigation's direction") |
| Step 1 of investigation tasks: waiting for the human's approval | `human-overview` | Approving the investigation's direction ("Approve the investigation's direction") |
| Step 2 of investigation tasks: checking the premise, investigating, and the agent review | `agent-impl` | Investigating ("Investigate") |
| Step 3 of investigation tasks: waiting for the human's approval | `human-pr` | Approving the conclusion ("Approve the conclusion"). If there are Follow-ups, also list deciding which of them become tasks ("Decide which Follow-ups become tasks") |
| When a Pull Request Already Exists: writing the documents | `agent-design` | Writing the overview and the specification from the pull request ("Write the overview and the detailed design from the pull request") |
| When a Pull Request Already Exists: waiting for the human's approval | `human-design` | Approving the overview and Behaviour ("Approve the overview and the detailed design") |
| When a Pull Request Already Exists: after the approval, joining step 3 at the pull request review | `agent-impl` | Reviewing the pull request ("Review the pull request") |
| When Notified of a Pull Request Event: handling an update, a comment, or a review of the pull request, from step 4 | `agent-impl` | Handling the event ("Follow the update of the pull request", "Address the review comment") |
| A parent task split into sub tasks, while the sub tasks progress | `agent-impl` | The sub tasks left to do ("Proceed with sub tasks X and Y") |
| Not started yet (including drafts, see "Drafting a Task for Later" in topics/draft.md) | `draft` | The first work of the stage it starts from: designing the overview, or writing the investigation's direction for an investigation task, for a draft; for a sub task or a split-off task to be started later, the stage its documents have reached (e.g. implementing if Behaviour was approved in the parent's design) |
| Stopped by a blocker | `blocked` | The blocker and what is needed to resume ("Resolve X, then resume") |
| Stopped for another reason | `pending` | Why it stopped and what is needed to resume ("Wait for the release of X, then resume") |
| Cancelled | `cancel` | Nothing ("None (cancelled)") |
| Completed | `done` | Nothing ("None (done)") |

For the stages of a project, see "Project Status Values" in topics/project.md.

- While you wait for the human's answer to a question, write the question as the Next Action regardless of the table, and set `status` to the `human-` value of that stage (see "Whose Turn"). This covers blocking Open Questions, changes to approved sections in step 3, changes to an investigation's direction, review comments that go back and forth, and any other question. Once answered, go back to the Next Action of the step. A project has no Next Action (see "The Flow of a Project" in topics/project.md)
- While you do short work following the human's decision, such as creating tasks from the approved Next Tasks of an investigation task or from the Follow-ups chosen in step 4 of Steps or step 3 of "Investigation Tasks" in steps/investigation.md, write that work ("Create the derived tasks", "Create tasks from the Follow-ups"), and keep `status` at the value of that step

#### When to Update

- Update the Next Action whenever what to do next changes: when you change `status` in task.yaml, when you ask the human for approval or an answer, and when the human approves or answers
- Whenever you change `status` or the Next Action of a row of a project's Checklist (a task whose `parent` is a project), update the task's `status_detail` too. The agent of a sub task whose parent is such a row updates the parent's `status_detail` if needed. saki regenerates the project (see "Updating the Project" in topics/project.md). Tell whether a parent is a project by its `type`, e.g. with `saki task search --limit 0 parent:<parent id>`, whose result has the parent itself
- Change the Next Action at the same time as `status`, so that the two always match the table above (except while waiting for an answer, where `status` is the `human-` value of the stage, or doing short work following the human's decision, as described above)
- Write the short description and the Next Action when you create a task. This applies to every task you create: a sub task, a task created from an investigation task or from Follow-ups, and a task split off during design
- Leave existing documents without them as they are

### task.yaml

Write the task's metadata in `tasks/<task id>/task.yaml`. This lets tools (such as `yq`) list and search tasks. Keeping it separate from the documents lets you read and write only the metadata without reading the documents.

```yaml
name: aws-provider-v6 # same as the task id
description: Update the Terraform AWS Provider to v6 # the same text as the short description at the top of README.md
# implementation - a task that implements and creates a pull request
# investigation - a task that investigates and organizes information to decide what to do (see "Investigation Tasks" in steps/investigation.md)
# pr-review - a review of a pull request created by someone else. It is created and handled by the pr-review flow (`saki skill show pr-review`), not this flow
# project - a project that groups tasks for a goal (see "Projects" in topics/project.md)
# item - a row of a project's Checklist without a task (see "Items" in topics/project.md)
type: implementation
# See "Status Values". A review of pr-review and a project use their own values
status: agent-impl # draft, agent-overview, human-overview, agent-design, human-design, agent-impl, human-impl, human-pr, human-close, blocked, pending, cancel, done
status_detail: waiting for the review of [the PR](https://github.com/aquaproj/aqua-registry/pull/64947) # the current situation in a few words, shown in the project's Checklist (see "Updating the Project" in topics/project.md)
due_date: "2027-01-31" # the due date as YYYY-MM-DD, shown in the project's Checklist. Empty if not decided
tags:
  - terraform
assignees: # GitHub logins of the people in charge of the task
  - octocat
session: xxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx # the Claude Code session working on the task (see "Recording the Session" in steps/start.md)
parent_session: "" # the Claude Code session that only created the task for another task, such as from its Follow-ups
parent: "" # the task id of the parent: a project for a row of its Checklist (see "Projects" in topics/project.md), or a task for its sub task. The parent has no list of its children
derived_from: "" # for a task created from an investigation task's conclusion, the original investigation task's task id
derived_tasks: [] # task ids of tasks created from this investigation task's conclusion
repositories:
  - https://github.com/aquaproj/aqua-registry
issues:
  - https://github.com/aquaproj/aqua-registry/issues/64946
pull_requests:
  - https://github.com/aquaproj/aqua-registry/pull/64947
worktrees: # absolute paths of the git worktrees created for the task, removed when it's cleaned up (see "Recording the Worktree" in shared/worktree.md)
  - /src/github.com/aquaproj/aqua-registry+worktrees/aws-provider-v6
```

- Don't change `assignees` after creating the task, even when you resume a task created by someone else, and don't add it to a task.yaml that has none. The human edits it to add or change the people in charge
- Update `status` as the steps progress: on entering each step, and whenever the turn passes between the agent and the human, set the value "Status Values" and "Whose Turn" say. Set `done` or `cancel` only when the human says so. While waiting for the human, do not set `pending`; set the `human-` value of that stage. Update the Next Action at the top of `README.md` at the same time (see "The Head of the Task Document"), and `status_detail` if the task is a row of a project's Checklist (see "Updating the Project" in topics/project.md)
- Once a task is `done` or `cancel` and nothing is left for the human, clean it up (see "Cleaning Up a Finished Task" in steps/cleanup.md)
- When you create a pull request or issue, add it to `pull_requests` / `issues`

#### Status Values

The `status` of an implementation task and an investigation task tells the stage and whose turn it is. The prefix tells whose turn: `agent-` while the agent works, `human-` while the task waits for the human (an approval, a decision, a merge, or an answer to a question). So the tasks waiting for the human are listed by filtering `saki serve`'s list with `status:human-*`.

| `status` | Stage | Meaning |
|----------|-------|---------|
| `draft` | Not started | Not started in a session yet. Drafts (see "Drafting a Task for Later" in topics/draft.md) and sub tasks or split-off tasks to be started later in another session. The default of `saki task create` |
| `agent-overview` | Overview | The agent writes the overview (the investigation's direction for an investigation task) |
| `human-overview` | Overview | The human's turn: approving the overview, or answering a question in this stage |
| `agent-design` | Detailed design | The agent checks the premise, writes Behaviour and Implementation Plan, and runs the agent review |
| `human-design` | Detailed design | The human's turn: approving Behaviour, or answering a question in this stage |
| `agent-impl` | Implementation | The agent implements, creates the pull request, runs the agent review, writes the PR Explanation, or handles an event of the pull request. For an investigation task, it investigates and writes Findings and the Conclusion. A parent task while its sub tasks progress |
| `human-impl` | Implementation | The human's turn: answering a question asked during implementation (step 3, including handling an event from step 4), during an investigation, or at a parent task while its sub tasks progress |
| `human-pr` | Implementation | The human's turn: deciding on and merging the pull request, and choosing the Follow-ups that become tasks (step 4). Questions and review comments going back and forth in step 4 too. For an investigation task, approving the conclusion and choosing the Follow-ups (step 3 of "Investigation Tasks" in steps/investigation.md) |
| `human-close` | Close | The human's turn, implementation tasks only: after the pull requests were merged or closed, or after the sub tasks all ended, deciding whether to set the task to `done` or `cancel` (for a closed pull request, whether to redo it), and choosing the Follow-ups if not chosen yet |
| `blocked` | - | Stopped because a blocker was found |
| `pending` | - | Stopped for a reason other than a blocker, such as the priority dropped or waiting for something |
| `cancel` | - | Decided not to do it |
| `done` | - | Completed |

#### Whose Turn

- When you ask the human for an approval, a decision, or an answer, set the `human-` value of the stage. A question asked in step 3 or during an investigation is `human-impl`; one asked in step 4 stays `human-pr`
- When the human's reply (an answer, a request to fix something, an instruction other than an approval) makes you do a chunk of work (rewriting a document, an agent review, changing code), set the `agent-` value of the stage, and set the `human-` value again when you next ask the human. If you only answer in the conversation or fix a document slightly, keep the `human-` value. An answer to a question asked in step 3 or during an investigation (`human-impl`) goes back to `agent-impl` even if you only answered, except where "Sub Tasks and Parent Tasks" in topics/sub-tasks.md or "Checking the Premise After Approval" in topics/premise-check.md says otherwise (a parent whose sub tasks have all ended goes to `human-close`, and an investigation whose direction is to be revised goes to `agent-overview`)
- In step 4, when the human asks in the conversation to change the code, set `agent-impl` as for an event of the pull request, and set `human-pr` back after the agent review and rewriting the PR Explanation
- The close stage has no `agent-` value: when the human's instruction at `human-close` makes you do a chunk of work, set the `agent-` value of the work's stage: `agent-impl` for code or a pull request (redoing a closed pull request, an additional pull request), `agent-overview` or `agent-design` for rewriting the overview or the detailed design. Then follow the usual transitions
- When you resume a `blocked`, `pending`, or `cancel` task, or the human asks for more work on a `done` task, decide the stage and whose turn it is from the documents and the Next Action, and set that `agent-` or `human-` value. A task not started in a session yet goes back to `draft` if it isn't started now

#### Writing task.yaml

Create and update task.yaml only with `saki task`. Don't write it with sed, an editor, or a heredoc: a value such as a description with `: ` can break the YAML, and then `saki serve` silently drops the task from its list. sed also differs between GNU and BSD. `saki task` writes every value as valid YAML, rewrites only the lines of the key it changes, and writes nothing when nothing changes. Read task.yaml as you like (e.g. with `cat` or `yq`).

A task is given by its task id, without `tasks/`. The tasks directory is `./tasks`: when you have moved to another directory, such as a worktree, give its absolute path with `--tasks-dir`. Run `saki task <command> --help` for the details.

| What | Command |
|------|---------|
| Create task.yaml | `saki task create <task id> --description '<short description>' --type <type> --status <status> [--repository <URL>] [--tag <tag>] [--parent <id>] [--derived-from <id>] [--status-detail <text>] [--due-date <YYYY-MM-DD>]` |
| Set a single value (`name`, `description`, `type`, `status`, `status_detail`, `due_date`, `parent`, `derived_from`) | `saki task set <task id> <key> <value>` |
| Change `type` and `status` together | `saki task set <task id> type <type> --status <status>` |
| Add to a list (`tags`, `derived_tasks`, `repositories`, `issues`, `pull_requests`, `worktrees`) | `saki task add <task id> <key> <value>...` |
| Remove from a list | `saki task remove <task id> <key> <value>...` |
| Regenerate the Checklist and the `status` of a project and the projects above it (see "Updating the Project" in topics/project.md) | `saki task update-project <project id>` |
| Set `session` to this session (see "Recording the Session" in steps/start.md) | `saki task set-session <task id>` |
| Set `parent_session` to this session (not `parent`) | `saki task set-session --parent-session <task id>` |
| Empty `session` | `saki task set-session --clear <task id>` |
| Name your herdr tab after the task and move the pane (see "Setting the herdr Pane" in steps/start.md) | `saki task set-pane <task id> [--old-id <old task id>]` |
| Remove the worktrees of a finished task and close your pane (see steps/cleanup.md) | `saki task cleanup <task id> [--close-pane]` |

- Quote values for the shell, e.g. the description in single quotes. Put `--` before the arguments when a value starts with `-`, e.g. `saki task set -- <task id> description '-x ...'`, or it is read as a flag
- `status` must be one of the values of the task's type, and values with a control character, such as a tab or a line break, are rejected. If a command fails, fix the arguments as its error says; don't fall back to editing the file
- `assignees` can't be changed with `saki task`: it is set by `saki task create` and edited by humans afterwards
- `session` and `parent_session` are written only with `saki task set-session`, which takes the session from the environment variable `CLAUDE_CODE_SESSION_ID`

## Blocking Open Questions

Split Open Questions into two kinds.

- Blocking: questions whose answer changes the document under review. In step 1 that is the direction in What / Scope / Out of Scope (e.g. "automatic or an explicit setting?", "fall back or fail?"); in step 2 it is Behaviour
- Non-blocking: everything else. In step 1, questions that only change Behaviour (edge cases, exact failure conditions, which command or message) are non-blocking: write them down for step 2 instead of deciding them in the overview

Ask the human blocking questions as soon as they appear, regardless of how many there are. In step 1, don't ask for the approval while any remain. In step 2, don't enter or continue the agent review loop while any remain.
Reviewing a document with undecided directions makes the reviewer and the writer work out the consequences of every branch, which bloats the document with "if A ... if B ..." and produces rework once the answer comes.

1. Ask with the options and their trade-offs (use AskUserQuestion when available)
1. Reflect the answers in the body, record the decisions and their reasons in details.md, and remove the answered questions from Open Questions
1. If a review in step 2 raises a new blocking question, stop the loop there and ask, then resume

## Verify Before Writing

Before writing a claim about how code, a command, or a tool behaves (e.g. "X does not read tfvars", "Y fails on a syntax error", "Z runs in each directory"), confirm it yourself by reading the code or actually running the command, and record what you ran and its output in details.md.
If you cannot verify it, say so in the document instead of stating it as fact.
Unverified claims make the reviewer verify and correct them, which adds review rounds, and a wrong premise can lead the human to a wrong decision.

## Review Rules

- Have a subagent with a fresh context do the review, and pass it only the documents (the pull request, for pull request reviews). Passing the writer's context drags the reviewer toward the writer's conclusions
- Use the agent type `saki-reviewer` for that subagent if it's in the list of the agent types you can use. It has only the tools a review needs, so it starts with much fewer tokens. If it isn't in the list, use the usual subagent, without asking the human or telling them to install it
- Have the reviewer report only comments that need fixing in light of the document's purpose and scope. Do not have it report matters of taste or nits
- In reviews of Behaviour, also have it check that it follows "Writing the Overview" in steps/overview.md (premises are written, it is not written in terms of internal implementation)
- Write out-of-scope comments in Follow-ups
- Finish when no comments that need fixing remain. There is no upper limit on the number of rounds
- If the same point goes back and forth, stop the loop and ask the human
- If a comment's fix depends on an undecided blocking Open Question, do not write out every branch; stop the loop and ask the human (see "Blocking Open Questions")
