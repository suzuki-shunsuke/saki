# Events and Updates of the Pull Request

This is a part of the instructions of pr-review. "The core instructions" means what `saki skill show pr-review` prints. If they aren't in your context, run that first, in a separate command.

## When Notified of a Pull Request Event

Follow this when told of an event of the pull request under review: by a prompt from `saki serve` (`saki serve: pull request event: <event> <URL>. ...`), sent when the human pastes `notify <URL>` into its form or when `saki serve` finds the event by fetching the pull requests of the tasks from GitHub at an interval, or by the human. A prompt from the interval may list several events, separated by `; ` (`<event> <URL>; <event> <URL>. ...`): follow this section for each of them, in the order the prompt lists them.
The events are `updated` (commits were added; the URL is the pull request's), `comment`, `review`, and `review comment` (the URL is the comment's or the review's), and `merged` and `closed` (the pull request was merged, or closed without being merged; the URL is the pull request's). `merged` and `closed` come only from the interval, not from `notify <URL>`, and come whoever merged or closed the pull request, including the human.
In every case, record in details.md the event, the `status` when it came, and what you did.

- `merged`, `closed`, whatever the `type` and `status`: don't change `status` or the documents, and don't set `done` or `cancel` or clean the review up on your own. Tell the human which pull request was merged or closed, adding the other pull requests in `pull_requests` still open if any, and ask what to do next (for example whether to finish the review). Do the same when you already know of it
- `updated`, `comment`, `review`, `review comment` while `status` is `draft`: don't change `status` for the event. Step 1 of Steps (`steps/write.md`) reads the current state of the pull request
- `updated`
    - `pending` or `cancel`: do nothing; tell the human the pull request was updated, and ask whether to resume the review
    - If README.md has no Reviewed Head yet (step 1 hasn't finished), don't compare: continue step 1, which takes the current head (see "Starting the Flow" in steps/start.md)
    - If "When the Pull Request Is Updated" is in progress (details.md records that it started but not that it finished): compare the pull request's current head with the new head recorded when it started, not with the Reviewed Head. If they are the same (the same push notified again), go on with it. Otherwise, follow "When the Pull Request Is Updated" again from the beginning, with the diff from the Reviewed Head to the current head
    - Otherwise, compare the pull request's current head with the Reviewed Head. If they are the same, don't change `status`; tell the human there is no new commit, and stop. If not:
        - `in-review` or `done`: follow "When the Pull Request Is Updated"
        - `doing` (steps 1-4): move to the new head as "Starting the Flow" in steps/start.md says, and continue from the step where the review was
- `comment`, `review`, `review comment`
    - `pending` or `cancel`: do nothing; tell the human it was posted, and ask whether to resume the review
    - Otherwise, read the comment or the review of the URL with `gh`, and record it in details.md. Then:
        - `in-review` or `doing`: if it bears on Review Findings (the author's answer, a statement that a finding will be fixed, and so on), reflect it in the finding's status or text (see "How to Write Review Findings" in steps/review.md). In `in-review`, tell the human what was posted and how the documents changed (step 5); in `doing`, reflect it in the step that follows
        - `done`: keep `status` at `done` and leave the documents as they are; tell the human what was posted, and ask whether to redo the review
    - Post to GitHub only as step 6 (`steps/handover.md`) says, after the human's approval

## When the Pull Request Is Updated

1. Set `status` to `doing`, and record in details.md that the update from the Reviewed Head to the new head started, so that a session resuming the review knows it stopped during the update (see "Starting the Flow" in steps/start.md)
1. Check the diff from the Reviewed Head to the new head (`git diff <reviewed head>..<new head>` or GitHub's compare). If reading the code needs the worktree and it no longer exists, check out the new head with git worktree again and record its path in `worktrees` of task.yaml (see "Recording the Worktree" in shared/worktree.md)
1. Update README.md and pr-explanation.md according to the diff, following the rules in `steps/write.md`. Repoint code links to the new head's SHA
1. Have an agent review the added diff under the same rules as step 4 of Steps (`steps/review.md`). Also check whether existing Review Findings have been resolved, and update their status
1. Update Reviewed Head to the new head, and record what changed and that the update finished in details.md
1. Resume from step 5 of Steps (`steps/handover.md`)
