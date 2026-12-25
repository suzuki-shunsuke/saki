# When Notified of a Pull Request Event

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Follow this when told of an event of a pull request in `pull_requests` of the task: by a prompt from `saki serve` (`saki serve: pull request event: <event> <URL>. ...`), sent when the human pastes `notify <URL>` into its form or when `saki serve` finds the event by fetching the pull requests of the tasks from GitHub at an interval, or by the human. A prompt from the interval may list several events, separated by `; ` (`<event> <URL>; <event> <URL>. ...`): follow this section for each of them, in the order the prompt lists them.
The events are `updated` (commits were added; the URL is the pull request's), `comment`, `review`, and `review comment` (the URL is the comment's or the review's), and `merged` and `closed` (the pull request was merged, or closed without being merged; the URL is the pull request's). `merged` and `closed` come only from the interval, not from `notify <URL>`, and come whoever merged or closed the pull request, including the human.
In every case, record in details.md the event, the `status` when it came, and what you did.

- `merged`, `closed`
    - An implementation task whose `status` is `agent-impl`, `human-impl`, or `human-pr`, or `agent-design` or `human-design` while bringing an existing pull request into the flow: if no pull request in `pull_requests` is still open, set `status` to `human-close`, stopping the work if it was `agent-impl`. Set the Next Action to deciding whether to set the task to `done` or `cancel` (for a closed pull request, whether to redo it), and which Follow-ups become tasks if not decided yet. If another pull request is still open, don't change `status`
    - Any other `type` and `status` (an investigation task, `draft`, `pending`, `agent-overview`, and so on): don't change `status`
    - In either case, don't change the documents, and don't set `done` or `cancel` or clean the task up on your own. Tell the human which pull request was merged or closed, adding the other pull requests in `pull_requests` still open if any, and ask what to do next. Do the same when you already know of it, such as right after merging it as the human told you: set `human-close` then without waiting for the event, or `done` if the human told you to finish the task at the same time
- Investigation task (`type: investigation`): don't change `status`. Record the event in details.md: the new commits for `updated`, and the contents read with `gh` for the others. If it bears on the Findings or the Conclusion, tell the human and ask whether to reflect it; otherwise just tell the human it was recorded
- Bringing an existing pull request into the flow (`agent-design` or `human-design` with the pull request in `pull_requests`, before the overview and Behaviour are approved, see "When a Pull Request Already Exists" in topics/existing-pr.md): don't compare heads. Revise the documents being written to match the pull request's current head, comment, or review. At `human-design`, set `agent-design` while revising, then set `human-design` back and ask for the approval again with what changed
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

Update the Next Action along with `status` (see "The Head of the Task Document" in the core instructions).
