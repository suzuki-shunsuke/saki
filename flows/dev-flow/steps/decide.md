# 4. The Human Decides

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

1. Tell the human that the pull request and the final documents are ready, and that the documents can be read with the task's `docs` button in `saki serve`, giving the URL of the task's panel: `http://127.0.0.1:8080/?task=<task id>`. Don't open a browser. Write the default port 8080: when the human runs `saki serve` on another port (`--port` or `SAKI_PORT`), the human reads it as theirs. Don't check whether `saki serve` is running; the human starts it if it isn't. The human reads the final documents and the decision log in details.md, and asks questions in conversation with the agent. The agent answers and, if needed, reflects the answers in the documents (the panel of `saki serve` shows the saved documents automatically)
    - Tell briefly what is in `Places to Look At` of details.md: where the implementation differs from the plan, the risks, and what the tests don't confirm
    - Tell in a sentence that a PR Explanation can be written with the explain PR button of the panel, or by asking you. If one exists and explains an older commit, tell that instead
1. Set `status` to `human-pr`. The human decides on the pull request
    - Whenever you report with `human-pr`, including after handling an event of the pull request, ask which Follow-ups become tasks if any is undecided
1. The human decides which Follow-ups become tasks, and the agent creates them. The human may decide them before or after the merge
    - Create each as a draft (see "Drafting a Task for Later" in topics/draft.md). Its overview is reviewed and approved in its own session when it is started
    - In the original task's Follow-ups, write the task id next to each item that became a task, and that it won't be one next to each item the human decided against. An item with neither is undecided
1. The human merges. Once the pull requests are merged or closed, set `status` to `human-close` (see "When Notified of a Pull Request Event" in topics/pr-event.md), and the human decides whether to set the task to `done` or `cancel`. Set it as the human says
1. Once the task is `done` and nothing is left for the human, clean it up (see "Cleaning Up a Finished Task" in steps/cleanup.md)

## Next

Once the human tells you to finish the task, set `done` or `cancel`. If the task is a sub task (its `parent` is a task which isn't a project), update the parent as `topics/sub-tasks.md` says. Then follow `steps/cleanup.md`.
