# Starting the Flow

This is a part of the instructions of pr-review. "The core instructions" means what `saki skill show pr-review` prints. If they aren't in your context, run that first, in a separate command.

Start this flow when a human asks you to review or understand a pull request, even if the skill is not explicitly invoked.

Pull requests created and managed with dev-flow are out of scope: a pull request listed in `pull_requests` of a task in tasks/ whose `type` isn't `pr-review`. For those, follow the dev-flow flow (`saki skill show dev-flow`). A review's own task (`type: pr-review`) doesn't make its pull request out of scope.

Work on each review in its own herdr pane. Decide this first: only the session in the review's own pane records itself in task.yaml and works on the review.

- If your prompt contains "This pane is dedicated to this task. Don't open another pane.", you are already in that pane: proceed here without opening another pane
- Otherwise, open a new pane in herdr, start Claude Code there, and give it the prompt `Run "saki skill show pr-review", then "saki skill show pr-review steps/start.md" in a separate command, and follow the instructions. This pane is dedicated to this task. Don't open another pane.` followed by the request

1. Look for the review of the pull request in `tasks/<review id>/` (see "Review ID" in the core instructions). If you are given the directory of a review but not the pull request, as when a session is started with the review's open button in `saki serve`, get the pull request from `pull_requests` in its task.yaml, and ask the human if there is none
1. If there is no such directory, start from step 1 of Steps
1. If the directory has no task.yaml (the review stopped in step 1 before creating it), create task.yaml (see "task.yaml" in the core instructions) and continue step 1
1. Otherwise, set `session` to this session (see "task.yaml" in the core instructions), and resume according to `status`
    - `draft`: `saki serve` created the task because the review was requested, and nobody has started it. Set `status` to `doing`, and start from step 1 of Steps. Don't create task.yaml again: add the issues the pull request closes to `issues` with `saki task add <review id> issues <URL>...` instead
    - `doing` and details.md records that "When the Pull Request Is Updated" in topics/pr-event.md started without recording that it finished (the review stopped during the update): follow "When the Pull Request Is Updated" in topics/pr-event.md again from the beginning, with the diff from the Reviewed Head to the pull request's current head
    - `doing` otherwise (the review stopped in steps 1-4): determine the progress from which sections are filled in and the record in details.md, and continue from the next step. If README.md has no Reviewed Head yet, continue step 1. If it has one and the pull request's head is newer, first move to the new head: record the change in details.md, update the documents already written according to the diff (`git diff <reviewed head>..<new head>`), following the rules in `steps/write.md`, point the worktree and the code links at the new head, and update Reviewed Head. Then continue from the step where the review stopped. Don't use "When the Pull Request Is Updated" in topics/pr-event.md, which is for reviews that finished step 4 and returns to step 5
    - `in-review` or `done`: compare the Reviewed Head recorded in the documents with the pull request's current head. If the pull request has been updated, follow "When the Pull Request Is Updated" in topics/pr-event.md; otherwise resume from step 5 of Steps
    - `pending` or `cancel`: ask the human whether to resume the review
    - In any case, if the work needs the worktree and it no longer exists (it was removed by the cleanup of `shared/cleanup.md`), check out the Reviewed Head (the new head when following "When the Pull Request Is Updated" in topics/pr-event.md) with git worktree again, and record its path in `worktrees` of task.yaml (see "Recording the Worktree" in shared/worktree.md)

## Next

Read the file of the step to start or resume from: `steps/write.md` for steps 1-3, `steps/review.md` for step 4, `steps/handover.md` for steps 5 and 6, and `topics/pr-event.md` if the list above says to follow "When the Pull Request Is Updated".
