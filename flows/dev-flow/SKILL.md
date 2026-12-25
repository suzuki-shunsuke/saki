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
- Limit human decisions to three points: approving the overview (What / Why / Out of Scope / Background), approving the detailed design (User-Facing Changes / Internal Details), and deciding to merge. In between, the AI proceeds autonomously
  - What a human needs in order to apply the brakes is an understanding of the intent, the scope, the specification, and the design decisions that had alternatives or set conditions to keep, not of how each file is changed (Code Changes)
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
| You have an agent review a design, the results of an investigation, a pull request, or a change of a pull request | `topics/agent-review.md` |
| The human asks for the PR Explanation. Never write or rewrite it on your own | Run `saki skill show pr-explanation`, and follow it |
| You are told of an event of a pull request: an update, a comment, a review, a merge, or a close | `topics/pr-event.md` |
| You bring an existing pull request into the flow, until the overview and the detailed design are approved | `topics/existing-pr.md` |
| You split a task into sub tasks or split a task off, start such a task from `draft`, work on a parent task, or set a sub task to `done` or `cancel` | `topics/sub-tasks.md` |
| The human asks to change a task id | `topics/rename-task.md` |
| You create or work on a project or an item, or create or work on a task of a project | `topics/project.md` |
| A task is finished, and you clean it up | `steps/cleanup.md` |

## Local Supplements

Organizations and projects may add their own rules to this flow (e.g. the language of documents, pull request conventions).
Before starting, check for them and read them if they exist. They usually don't exist, so check in ways that succeed either way: a failed command looks like a bug to the human watching the session.

- A skill named `dev-flow-local`. Look for it in the list of the skills available to you, not with a command, and don't invoke it if it isn't there
- `.claude/dev-flow.md` in the repository: `if [ -f <path> ]; then cat <path>; fi`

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
- Create documents per task. If you decide to split a task during design, split the documents too. What / Out of Scope is the criterion for whether to accept review comments, so if it is not split per task, judgments become inconsistent
  - When creating multiple pull requests, create documents per pull request as sub tasks, and make each pull request's scope clear. Reduce rework by settling the pull requests needed for the whole parent task and each pull request's specification before creating any pull request
- `task.yaml`: the task's metadata, created with `saki task create` (see "task.yaml")
- `README.md`: the main document, which a human reads first, generated from `saki skill show dev-flow templates/design.md` (`saki skill show dev-flow templates/investigation.md` for investigation tasks, `saki skill show dev-flow templates/project.md` for projects). It has the same name in every task, so that it's clear which document to read first, and GitHub shows it when the task's directory is opened. It starts with a short description of the task (see "Short Description"). For the sections of an implementation task, see "Sections of an Implementation Task". In this document, `README.md` means this file in the task's directory, not the README of a repository
- `details.md`: records what was discussed with the agent during design and the decisions made in review. Keeping it as primary information matters, but it grows large, is hard for humans to get the point of, and wastes context if the agent reads it all every time, so keep it separate from `README.md`
    - Its section `Places to Look At` is what you want the human to look at in a pull request (see "Places to Look At")
- `pr-explanation.md`: the PR Explanation, a document explaining the code of the pull request. It is written only when the human asks for it, with the skill pr-explanation (`saki skill show pr-explanation`). If the task has two or more pull requests, they are `pr-explanation-<owner>-<repo>-<number>.md`

### Places to Look At

Write this section in details.md for each pull request at the end of its agent review, and update it at the end of every later one, so that it always tells the current state.

```markdown
## Places to Look At

### <pull request title>

<pull request URL> · head: <the last commit whose agent review finished>

- <a place where the implementation differs from Code Changes, and why>
- <a place with side effects or risks that you especially want checked>
- Tests: <what they confirm, and what they don't>
```

- Write it even if there is nothing to look at, saying so: `head:` is what the pull request is compared with to find commits not reviewed yet. `head:` of a PR Explanation can't be used for that, because it may be written at a commit you haven't reviewed
- If a PR Explanation of the pull request exists and its `head:` is older than the pull request's, tell the human in your report that it explains an older commit. Don't rewrite it unless the human asks

### Short Description

The task's `README.md` starts with a short description of the task, right after the title and without a heading, so that opening it tells at once what the task is.

- Aim for 200 characters or fewer
- Use the same text as `description` in task.yaml. When you change one, change the other to match

What to do next isn't written in the document: `status` in task.yaml tells the stage and whose turn it is, and `status_detail` tells what `status` doesn't (see "Status Detail"). The panel of `saki serve` shows both above the document.

### Sections of an Implementation Task

The template has only What and Why. Add the other sections when they are needed, in the order of this table, which is the same in every task. Don't fill in a form: use the sections that fit the task.

| Section | When to add it | What to write | Approved by the human |
|---------|----------------|---------------|-----------------------|
| `## What` | Always | What to do: only an outline of the changes as seen by users. If nothing changes for users, such as in refactoring, say so | In the overview |
| `## Why` | Always | Why it is done, and the problem to solve | In the overview |
| `## Out of Scope` | When there is something to write | What is not done | In the overview |
| `## Follow-ups` | When there is something to write | What is left to other tasks. Once an item becomes a task, link the task | No |
| `## Open Questions` | When there is something to write | Questions raised in the overview, to be settled in the detailed design | No |
| `## User-Facing Changes` | When there is more to write than What | The details of what changes as seen by users | In the detailed design |
| `## Internal Details` | When there is something to write | How it is realized: decisions that had alternatives, and conditions to keep | In the detailed design |
| `## Code Changes` | Always, in the detailed design | Which files to change and how. It is written so that an agent reviews it before the code is changed, which costs less than fixing the code afterwards | No |
| `## Background` | When there is something to write | What the reader needs to know as a premise, and the history | In the overview |

- Write the same thing in one place only. When in doubt, write what affects users in User-Facing Changes
- Keep What short: about 5 bullets or 100 words (300 characters in Japanese). Exceed it only when a shorter What wouldn't tell what is done. Write details decided while writing the overview in User-Facing Changes or Internal Details at once, adding the section, and undecided ones in Open Questions. They are approved in the detailed design even if written earlier
- When a section becomes empty, such as Open Questions after all of them were answered, delete its heading. Don't delete What and Why
- When you omit Out of Scope, say so when you ask for the approval of the overview, so that the human can tell that you considered it
- Adding a section the human approves after its approval is a change to what was approved: ask the human
- There is no section for the PR Explanation: it is in its own file

#### Documents Made from an Older Template

Older documents have other sections. Don't rename their headings. When you go on with such a task:

- Read Behaviour as User-Facing Changes and Internal Details, Implementation Plan as Code Changes, and Scope as a part of What
- In an implementation task, delete the empty headings with nothing to write, except What and Why
- If there is a `## Next Action` section, of an investigation task too, read it to decide the stage, move what "Status Detail" says to write to `status_detail`, and delete the section. If it tells that an existing pull request is being brought into the flow and the overview isn't approved yet, record that in details.md before deleting it
- If there is a `## PR Explanation` section, delete it, so that an old summary isn't left

Leave the document of a `done` or `cancel` task as it is when you only read it. Follow the rules above when you resume the work.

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
status_detail: waiting for the review of [the PR](https://github.com/aquaproj/aqua-registry/pull/64947) # what `status` doesn't tell, in a few words, shown in the panel of `saki serve` and in the project's Checklist (see "Status Detail")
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
- Update `status` as the steps progress: on entering each step, and whenever the turn passes between the agent and the human, set the value "Status Values" and "Whose Turn" say. Set `done` or `cancel` only when the human says so. While waiting for the human, do not set `pending`; set the `human-` value of that stage. Update `status_detail` at the same time if needed (see "Status Detail")
- Once a task is `done` or `cancel` and nothing is left for the human, clean it up (see "Cleaning Up a Finished Task" in steps/cleanup.md)
- When you create a pull request or issue, add it to `pull_requests` / `issues`

#### Status Values

The `status` of an implementation task and an investigation task tells the stage and whose turn it is. The prefix tells whose turn: `agent-` while the agent works, `human-` while the task waits for the human (an approval, a decision, a merge, or an answer to a question). So the tasks waiting for the human are listed by filtering `saki serve`'s list with `status:human-*`.

| `status` | Stage | Meaning |
|----------|-------|---------|
| `draft` | Not started | Not started in a session yet. Drafts (see "Drafting a Task for Later" in topics/draft.md) and sub tasks or split-off tasks to be started later in another session. The default of `saki task create` |
| `agent-overview` | Overview | The agent writes the overview (the investigation's direction for an investigation task) |
| `human-overview` | Overview | The human's turn: approving the overview, or answering a question in this stage |
| `agent-design` | Detailed design | The agent checks the premise, writes User-Facing Changes, Internal Details, and Code Changes, and runs the agent review |
| `human-design` | Detailed design | The human's turn: approving User-Facing Changes and Internal Details, or answering a question in this stage |
| `agent-impl` | Implementation | The agent implements, creates the pull request, runs the agent review, or handles an event of the pull request. For an investigation task, it investigates and writes Findings and the Conclusion. A parent task while its sub tasks progress |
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
- In step 4, when the human asks in the conversation to change the code, set `agent-impl` as for an event of the pull request, and set `human-pr` back after the agent review and updating `Places to Look At`
- While you write the PR Explanation because the human asked for it, keep `status` as it is
- The close stage has no `agent-` value: when the human's instruction at `human-close` makes you do a chunk of work, set the `agent-` value of the work's stage: `agent-impl` for code or a pull request (redoing a closed pull request, an additional pull request), `agent-overview` or `agent-design` for rewriting the overview or the detailed design. Then follow the usual transitions
- When you resume a `blocked`, `pending`, or `cancel` task, or the human asks for more work on a `done` task, decide the stage and whose turn it is as "Where to Resume" in steps/start.md says, and set that `agent-` or `human-` value. A task not started in a session yet goes back to `draft` if it isn't started now

- While you do short work following the human's decision, such as creating tasks from the approved Next Tasks of an investigation task or from the chosen Follow-ups, keep `status` as it is

#### Status Detail

`status_detail` tells what `status` doesn't. Write it in these cases, and empty it (`saki task set <task id> status_detail ''`) once they no longer hold:

- `blocked` and `pending`: why it stopped and what is needed to resume (e.g. "wait for the release of X")
- While you wait for the human's answer to a question rather than an approval: the question
- A `draft` that starts from a stage other than the overview: the stage it starts from

For a row of a project's Checklist (a task whose `parent` is a project), always keep it: rewrite it whenever the current situation (whose turn it is and what it waits for) changes, not only when `status` changes, and never empty it. The agent of a sub task whose parent is such a row updates the parent's `status_detail` if needed (see "Updating the Project" in topics/project.md). Tell whether a parent is a project by its `type`, e.g. with `saki task search --limit 0 parent:<parent id>`, whose result has the parent itself.

- Write it in one short line, in the documents' language (the one a local supplement sets, if any). For several questions, list only their points, and leave the options and trade-offs to Open Questions
- Write a link as an absolute URL or as `../<task id>/...`, because it is shown in the project's document too

#### Writing task.yaml

Create and update task.yaml only with `saki task`. Don't write it with sed, an editor, or a heredoc: a value such as a description with `: ` can break the YAML, and then `saki serve` silently drops the task from its list. sed also differs between GNU and BSD. `saki task` writes every value as valid YAML, rewrites only the lines of the key it changes, and writes nothing when nothing changes. Read task.yaml as you like (e.g. with `cat` or `yq`).

A task is given by its task id, without `tasks/`. The tasks directory is `./tasks`: when you have moved to another directory, such as a worktree, give its absolute path with `--tasks-dir`. A `cd` in one command can stay in effect in the next ones, so give it whenever you have run `cd`. Run `saki task <command> --help` for the details.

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

- Blocking: questions whose answer changes the document under review. In step 1 that is the direction in What / Out of Scope, and in Scope of an investigation task (e.g. "automatic or an explicit setting?", "fall back or fail?"); in step 2 it is User-Facing Changes and Internal Details
- Non-blocking: everything else. In step 1, questions that only change the detailed design (edge cases, exact failure conditions, which command or message) are non-blocking: write them down for step 2 instead of deciding them in the overview

Ask the human blocking questions as soon as they appear, regardless of how many there are. In step 1, don't ask for the approval while any remain. In step 2, don't enter or continue the agent review loop while any remain.
Reviewing a document with undecided directions makes the reviewer and the writer work out the consequences of every branch, which bloats the document with "if A ... if B ..." and produces rework once the answer comes.

1. Ask with the options and their trade-offs (use AskUserQuestion when available)
1. Reflect the answers in the body, record the decisions and their reasons in details.md, and remove the answered questions from Open Questions, with its heading if none is left
1. If a review in step 2 raises a new blocking question, stop the loop there and ask, then resume

## Verify Before Writing

Before writing a claim about how code, a command, or a tool behaves (e.g. "X does not read tfvars", "Y fails on a syntax error", "Z runs in each directory"), confirm it yourself by reading the code or actually running the command, and record what you ran and its output in details.md.
If you cannot verify it, say so in the document instead of stating it as fact.
Unverified claims make the reviewer verify and correct them, which adds review rounds, and a wrong premise can lead the human to a wrong decision.
