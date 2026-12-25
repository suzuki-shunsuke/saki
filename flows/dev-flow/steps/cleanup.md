# Cleaning Up a Finished Task

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

If the task is a sub task (its `parent` is a task which isn't a project), update the parent as `topics/sub-tasks.md` says before closing the pane.

When a task is finished, remove its worktrees and close the herdr pane the session runs in, so that finished tasks don't pile up as panes and tabs in herdr and as worktrees on disk.
This applies to implementation tasks, investigation tasks, and projects alike.
For a project and an item, read `done` and `cancel` below as `completed` and `cancelled`, and read the condition on the Next Action as "nothing is left for the human to decide or answer in this session", because they have no Next Action. A project's session is also cleaned up once it has created and linked the children of the Checklist (step 4 of "The Flow of a Project" in topics/project.md), with the same conditions except the first. While the project runs, saki regenerates it as its children are updated. A project and an item create no worktree.

## When to Clean Up

At the end of a turn responding to a human message, clean up only when all of the following hold. Otherwise don't, and wait for the human's next message as usual.

1. The task's `status` is `done` or `cancel`
1. Nothing is left for the human to decide or answer: the Next Action is "None (done)" or "None (cancelled)", and deciding which Follow-ups become tasks and creating them are finished
1. This turn's reply has nothing the human needs to read, such as an answer to a question, material for a decision, or a report of a failure. If it has, don't clean up in this turn (don't remove the worktrees either): reply, end the reply with a sentence saying that sending any message will clean the task up, and wait. Clean up in a later turn whose reply has nothing to read (a short reply such as "ok" from the human is enough)
    - Things already recorded in the documents, such as a report that the task was set to `done` or `cancel` or the ids of tasks created from Follow-ups, don't count as something to read
1. This session won't go on to work on another task afterwards (for example writing the overview of a task derived from an investigation task)

This is not limited to the session that set `done` or `cancel`. A session that reopens a finished task to reread documents or ask questions follows the same conditions: it doesn't clean up in a turn that answers a question, and cleans up in a turn with nothing to read.

However, don't clean up in the turn responding to the prompt that starts the session (the prompt sent by `saki serve`'s open button or its new task form, or the human's first request), because the human may have opened the task to reread it or ask questions. Clean up only in a turn after the human has sent another message in the session.
When a session that cleaned up is resumed (for example by `saki serve`'s open button, which sends no prompt), treat the human's first message after the resume the same as a prompt that starts the session, and don't clean up in the turn responding to it. You can tell such a session because its last turn ended by closing the pane, or because details.md records that the task was cleaned up and the pane closed.

## What to Do

Do the following in this order.

1. Remove every worktree whose path is recorded in details.md (see "Recording the Worktree" in steps/implement.md). Pass the worktree to `-C`, because tasks/ and the worktree are usually in different repositories and the command must work whatever the current directory is. Don't pass `--force`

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
