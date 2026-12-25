# 3. Proceed Autonomously (AI Runs)

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

If the task is a parent task split into sub tasks, follow `topics/sub-tasks.md` instead of this file.

1. Implement
1. Create the pull request, and add its URL to `pull_requests` in task.yaml at once. `saki serve` finds the sessions to notify of the pull request's events by `pull_requests` (see "When Notified of a Pull Request Event" in topics/pr-event.md)
1. Have an agent review the pull request, as topics/agent-review.md says
1. Write the PR Explanation (see topics/pr-explanation.md). It is a document for humans, so write it against the code as it stands after review has finished changing it

Create a dedicated git worktree for implementation, and record its path in `worktrees` of task.yaml (see "Recording the Worktree" in shared/worktree.md). Don't delete it when the pull request is merged: it is removed when the task is cleaned up (see "Cleaning Up a Finished Task" in steps/cleanup.md).

At this stage, follow these rules.

- If the approved What / Why / Out of Scope / Background / User-Facing Changes / Internal Details needs to change, or one of them needs to be added, do not decide on your own; ask the human, update the documents, then proceed
- If a problem with the implementation approach is found, fix Code Changes before implementing
- Do not include out-of-scope comments or improvements in the pull request; write them in Follow-ups. Do not create issues
- For each review comment, record in details.md whether it was accepted or rejected and why

## Next

Before reporting to the human, read `steps/decide.md`: it says how to report and when to set `human-pr`.
