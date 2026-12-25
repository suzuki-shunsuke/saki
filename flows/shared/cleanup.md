# Cleaning Up

This file is shared by dev-flow and pr-review. "Task" and `<task id>` also mean a review of pr-review and its review id.

When a task is finished, remove its worktrees and close the herdr pane the session runs in, so that finished tasks don't pile up as panes and tabs in herdr and as worktrees on disk.
If your flow has its own file on cleaning up, read it first: its rules apply in addition to these.

## When to Clean Up

At the end of a turn responding to a human message, clean up only when all of the following hold. Otherwise don't, and wait for the human's next message as usual.

1. The task's `status` is `done` or `cancel`
1. Nothing is left for the human to decide or answer: no question to the human is pending
1. This turn's reply has nothing the human needs to read, such as an answer to a question, material for a decision, or a report of a failure. If it has, don't clean up in this turn (don't remove the worktrees either): reply, end the reply with a sentence saying that sending any message will clean the task up, and wait. Clean up in a later turn whose reply has nothing to read (a short reply such as "ok" from the human is enough)
    - Things already recorded in the documents, such as a report that the task was set to `done` or `cancel`, the ids of tasks created from Follow-ups, or the URLs of posted comments, don't count as something to read
1. This session won't go on to work on another task afterwards

This is not limited to the session that set `done` or `cancel`. A session that reopens a finished task to reread documents or ask questions follows the same conditions: it doesn't clean up in a turn that answers a question, and cleans up in a turn with nothing to read.

However, don't clean up in the turn responding to the prompt that starts the session (the prompt sent by `saki serve`, such as by its open button or its new task form, or the human's first request), because the human may have opened the task to reread it or ask questions. Clean up only in a turn after the human has sent another message in the session.
When a session that cleaned up is resumed (for example by `saki serve`'s open button, which sends no prompt), treat the human's first message after the resume the same as a prompt that starts the session, and don't clean up in the turn responding to it. You can tell such a session because its last turn ended by closing the pane, or because details.md records that the task was cleaned up and the pane closed.

## What to Do

1. If the task started before `worktrees` was added to task.yaml, details.md may have the path of a worktree created for the task which `worktrees` doesn't have. Add it with `saki task add <task id> worktrees <path>` if its directory still exists. Don't add a worktree that you only read or didn't create for the task (it may be the human's), or one that details.md records as removed or as kept by the human's decision
1. Run the command. Put nothing after it: closing the pane stops you

    ```sh
    saki task cleanup <task id> --close-pane
    ```

    - It removes the worktrees in `worktrees` of task.yaml without `--force`, records it in details.md, and closes your herdr pane. If the tab has no other pane, herdr closes the tab too. Branches aren't deleted. Don't do these by hand
    - Give `--close-pane` only if your prompt contains "This pane is dedicated to this task. Don't open another pane.". Otherwise run it without the flag, and say nothing about the pane
    - Give the tasks directory's absolute path with `--tasks-dir` when you have moved to another directory, such as a worktree
1. If the command fails, the pane is still open. Tell the human the reason it printed, and wait. Don't retry, pass `--force`, or discard changes on your own judgment. When a worktree couldn't be removed, do as the human says, and then follow "When to Clean Up" again
    - If the human says the changes can be discarded, remove the worktree yourself. The command treats it as already gone
    - If the human wants to keep the worktree, record that in details.md, and remove it from `worktrees` with `saki task remove <task id> worktrees <path>`
