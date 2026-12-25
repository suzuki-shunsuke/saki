# 3. Proceed Autonomously (AI Runs)

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

If the task is a parent task split into sub tasks, follow `topics/sub-tasks.md` instead of this file.

1. Implement
1. Create the pull request, and add its URL to `pull_requests` in task.yaml at once. `saki serve` finds the sessions to notify of the pull request's events by `pull_requests` (see "When Notified of a Pull Request Event" in topics/pr-event.md)
1. Have an agent review the pull request, and repeat until it converges
1. Write the PR Explanation (see "PR Explanation Format" in topics/pr-explanation.md). It is a document for humans, so write it against the code as it stands after review has finished changing it

Create a dedicated git worktree for implementation, and record its path in `worktrees` of task.yaml (see "Recording the Worktree"). Don't delete it when the pull request is merged: it is removed when the task is cleaned up (see "Cleaning Up a Finished Task" in steps/cleanup.md).

At this stage, follow these rules.

- If the approved Background / What / Why / Scope / Out of Scope / Behaviour needs to change, do not decide on your own; ask the human, update the documents, then proceed
- If a problem with the implementation approach is found, fix the Implementation Plan before implementing
- Do not include out-of-scope comments or improvements in the pull request; write them in Follow-ups. Do not create issues
- For each review comment, record in details.md whether it was accepted or rejected and why

## Recording the Worktree

- When you create a worktree for the task (step 3 of Steps, when recreating one on resuming a task, or for an experiment of an investigation task), record its absolute path in `worktrees` of task.yaml at once with `saki task add <task id> worktrees <path>`. If a task creates more than one worktree, record each of them
- `saki task cleanup` removes the worktrees recorded there (see "Cleaning Up a Finished Task" in steps/cleanup.md), so don't record one you didn't create for the task, such as the human's

## Next

Before reporting to the human, read `steps/decide.md`: it says how to report and when to set `human-pr`.
