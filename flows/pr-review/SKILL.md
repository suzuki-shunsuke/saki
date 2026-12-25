---
name: pr-review
summary: Write documents for a human to review a pull request created by someone else
description: When asked to review a pull request created by someone else, generates documents explaining the pull request's overview, specification, and code so that a human without its context can review it, and presents an agent's review results alongside them. Use when asked to review or understand a pull request. Do not use for pull requests you created and manage with dev-flow.
---

## Principles

- The goal is to support human review. A human without the pull request's context should be able to judge and comment appropriately just by reading the documents
- The agent does not make review decisions on the human's behalf. Present the agent's review results as material for the human's judgment, and do not comment on, approve, or request changes on the pull request without the human's approval
- Distinguish facts read from the pull request from the agent's guesses. Mark anything written from a guess as a guess, and turn it into a question for the pull request author (Questions for Author)

## How to Read the Instructions

These core instructions are only what every review needs. The rest is in the files below, each printed by `saki skill show pr-review <path>`. Always read the files that apply to the work before doing it.

- When you start working on a review in a session (creating it or resuming it), read `steps/start.md` first
- When you are told of an event of a pull request, read `topics/pr-event.md`
- Then read the file of the step the review is at. Each file tells which file to read next
- The files in `shared/` are shared with dev-flow. They are printed in the same way, such as `saki skill show pr-review shared/cleanup.md`
- Print one file per command. The output of several files can be too long for the Bash tool, and is cut off
- You don't need to read a file again in the same session. Read it again if the conversation was summarized and its contents are no longer in your context
- `saki task set` prints the file to read next when `status` becomes `in-review`, `done`, or `cancel`. If you are following another file then, such as `topics/pr-event.md`, go on with it

"Steps" in these instructions means the six steps of a review. "Step 4", for example, is in `steps/review.md`.

| When | File |
|------|------|
| You start working on a review in a session: creating it or resuming it | `steps/start.md` |
| Steps 1-3: collecting information, writing the overview and specification, and writing the PR Explanation. Also when you revise the explanations in README.md or pr-explanation.md later, such as for a finding, a question of the human, or an update of the pull request | `steps/write.md` |
| Step 4: having agents review. Also when you write or revise Review Findings | `steps/review.md` |
| Steps 5-6: handing over to the human and posting comments | `steps/handover.md` |
| You are told of an event of a pull request (an update, a comment, a review, a merge, or a close), or `steps/start.md` tells you to follow "When the Pull Request Is Updated" | `topics/pr-event.md` |
| You create a worktree for the review | `shared/worktree.md` |
| A review is finished, and you clean it up | `shared/cleanup.md` |

## Document Layout

```
tasks/
  <review id>/
    task.yaml
    README.md
    details.md
    pr-explanation.md
```

A review is a kind of task: it sits in tasks/ beside the tasks of dev-flow, with `type: pr-review` in its task.yaml, so that `saki serve` lists it with the other tasks.

- `task.yaml`: the review's metadata, created with `saki task create` (see "task.yaml")
- `README.md`: the main document, generated from `saki skill show pr-review templates/review.md`. It summarizes the overview, specification, and review results, and is what the human reads first. In this document, `README.md` means this file in the review's directory, not the README of a repository
- `details.md`: the record of primary information and decisions. Write the collected information (commands and the gist of their output, URLs of referenced issues, related pull requests, Slack threads, etc.), the evidence behind guesses, and for each finding of the agent's review whether it was adopted or rejected and why. Keep it separate from README.md because it tends to grow large
- `pr-explanation.md`: the PR Explanation (see steps/write.md)

### Review ID

The review id is `review_<owner>_<repo>_<pr number>`, with the owner and the repository in lower case. For example, the review of `https://github.com/Suzuki-Shunsuke/tfaction/pull/4404` is in `tasks/review_suzuki-shunsuke_tfaction_4404/`.

- The id follows from the pull request, so don't ask the human to confirm it
- It's unique: GitHub owners can't contain `_`, and the pull request number is digits only. The owner and the repository are lower-cased because GitHub ignores their case, so that differently written URLs of one pull request don't make two reviews
- Don't rename the herdr tab after the review id. A review started from `saki serve` runs in a tab labeled `review <owner>/<repo>#<number>`, which `saki serve` uses to find the tab already reviewing the pull request

### task.yaml

Create task.yaml with `saki task create` right after getting the pull request's information with `gh pr view` in step 1 (steps/write.md), before writing any other document, so that the review shows up in `saki serve` as soon as it starts.

`saki serve` also creates the task.yaml of a review requested from its user, with `status` `draft` and empty `session` and `issues`. If task.yaml exists already, including when `saki task create` fails because `saki serve` created it meanwhile, continue as "Starting the Flow" in steps/start.md says for its `status`.

```sh
saki task create <review id> --type pr-review \
  --description 'Review <owner>/<repo>#<pr number>: <pull request title>' \
  --repository https://github.com/<owner>/<repo> \
  --pull-request https://github.com/<owner>/<repo>/pull/<pr number> \
  [--issue <URL of an issue the pull request closes>]...
```

| Key | Value |
|-----|-------|
| `name` | the review id |
| `description` | `Review <owner>/<repo>#<pr number>: <pull request title>` |
| `type` | `pr-review` |
| `status` | see below |
| `tags` | may be empty (the human may add tags) |
| `assignees` | the one login `saki assignee` prints (see below) |
| `session` | the session working on the review |
| `parent_session` | empty |
| `repositories` | `https://github.com/<owner>/<repo>` |
| `issues` | the URLs of the issues the pull request closes (`closingIssuesReferences`), or empty |
| `pull_requests` | `https://github.com/<owner>/<repo>/pull/<pr number>` |
| `worktrees` | the worktrees created for the review (see "Recording the Worktree" in shared/worktree.md) |
| `parent`, `derived_from`, `derived_tasks` | empty |

`saki task create` sets `assignees` to a list of the one login `saki assignee` prints. This tells whose review a review is when tasks/ is shared with git. If the login can't be decided, it leaves `assignees` empty with a warning: tell the human in a sentence with the warning, and continue. Don't retry. Don't change `assignees` afterwards, even when you resume a review created by someone else, and don't add it to a task.yaml that has none. The human edits it to add or change the people in charge.

The session in the review's own pane (your prompt contains "This pane is dedicated to this task. Don't open another pane.") sets `session` to itself with `saki task set-session <review id>`, which takes the ID from the environment variable `CLAUDE_CODE_SESSION_ID`, when it creates task.yaml and when it resumes the review, unless `session` is already this session. A session already there is replaced: this covers a human running `/clear` in the pane and asking you to resume the review, which changes the session ID. A session that isn't dedicated to the review doesn't write it, and opens a pane for the review instead (see "Starting the Flow" in steps/start.md). `session` lets the review's open button in `saki serve` focus the session's pane. If `saki task add-session` is mentioned somewhere, it was removed: use `saki task set-session`.

Create and update task.yaml only with `saki task`, as dev-flow's "Writing task.yaml" says (`saki skill show dev-flow`): `saki task set <review id> status <status>`, `saki task add <review id> <key> <value>...`, and so on. Don't write it with sed, an editor, or a heredoc: a value such as a description with `: ` can break the YAML, and then `saki serve` silently drops the review from its list. Give the tasks directory's absolute path with `--tasks-dir` when you have moved to another directory, such as a worktree.

Update `status` as the review progresses.

| When | status |
|------|--------|
| `saki serve` creates task.yaml for a review requested, until a session starts the review | `draft` |
| task.yaml is created in step 1, through step 4 (the agent works autonomously) | `doing` |
| Entering step 5, and during step 6 | `in-review` |
| The human says the review is finished (the comments are posted, the review is no longer needed, etc.) | `done` |
| "When the Pull Request Is Updated" in topics/pr-event.md starts (even from `done`) | `doing`, then `in-review` on returning to step 5 |
| A `done` review is resumed without an update of the pull request (to reread the documents or ask questions) | stays `done`. Set `in-review` only when the human asks to redo the review |

Use `pending` and `cancel` only when the human says so.

Once a review is `done` or `cancel` and nothing is left for the human, clean it up (see `shared/cleanup.md`).
