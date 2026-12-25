# Steps 5-6. Hand Over and Post Comments

This is a part of the instructions of pr-review. "The core instructions" means what `saki skill show pr-review` prints. If they aren't in your context, run that first, in a separate command.

## 5. Hand Over to the Human

1. Set `status` to `in-review`, unless a `done` review was resumed without an update of the pull request (see "task.yaml" in the core instructions)
1. Tell the human that the documents are ready, and that they can be read with the review's `docs` button in `saki serve`, giving the URL of the review's panel: `http://127.0.0.1:8080/?task=<review id>`. Don't open a browser. Write the default port 8080: when the human runs `saki serve` on another port (`--port` or `SAKI_PORT`), the human reads it as theirs. Don't check whether `saki serve` is running; the human starts it if it isn't
1. The human reads the documents and asks questions in conversation with the agent. The agent answers and reflects the answers in the documents if needed, following the rules in `steps/write.md` (the panel of `saki serve` shows the saved documents automatically)
1. The human decides which Review Findings to comment on the pull request, and whether to Approve, Request changes, or Comment

## 6. Post Comments (the Human Approves)

1. Draft review comments from the findings the human chose, and show them to the human. The pull request author reads them, so do not reuse the documents' internal notation (`(guess)`, severity labels, etc.) as is; write prose that conveys the evidence and suggestion.
1. Post them only after getting the human's approval. Approve or Request changes only when the human explicitly instructs it
1. Record the URLs of the posted comments in details.md and update the status of the Review Findings
1. When the human says the review is finished, set `status` to `done`
1. Once nothing is left for the human, clean the review up (see `shared/cleanup.md`)

## Next

Once the human says the review is finished and `status` is `done`, or the human cancels it, follow `shared/cleanup.md`.
