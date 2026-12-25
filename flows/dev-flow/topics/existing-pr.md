# When a Pull Request Already Exists

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Normally the flow starts before the pull request is created, but sometimes design and other steps were skipped and a pull request already exists.
This only covers pull requests you (a human or an agent) created and will fix and manage with this flow from now on. If asked to review a pull request created by someone else, follow the pr-review flow (`saki skill show pr-review`) instead of this flow.
In that case too, generate documents from the pull request and bring it into the flow, so that the human can understand the pull request and review and fix it properly.

1. Write the sections of `README.md` from the pull request's contents, following "Sections of an Implementation Task" in the core instructions and "Writing the Overview" in steps/overview.md, and add the pull request's URL to `pull_requests` in task.yaml. Once task.yaml is created, set the herdr pane (see "Setting the herdr Pane" in steps/start.md)
    - Record in details.md that the pull request is being brought into the flow, so that a resumed session can tell it
1. Write `pr-explanation.md` as topics/pr-explanation.md says
1. Get the human's approval of the overview (What / Why / Out of Scope / Background) and the detailed design (User-Facing Changes / Internal Details) together, showing the task id with them (see "Task ID" in topics/create-task.md). If there is no Out of Scope, or neither section of the detailed design, say so. Record the approval in details.md. If the pull request contains out-of-scope changes, point them out at this time
1. Join step 3 of Steps at the pull request review. If the code changes during review, rewrite the PR Explanation at the end

Writing the documents and getting them approved are one stage, the detailed design's: create task.yaml with `saki task create --status agent-design`, keep `status` at `agent-design` while writing the documents, set `human-design` while waiting for the approval, and set `agent-impl` on joining step 3.

## Next

Once the human approves, set `status` to `agent-impl`, and follow `steps/implement.md` from the pull request review.
