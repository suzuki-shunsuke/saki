# When a Pull Request Already Exists

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Normally the flow starts before the pull request is created, but sometimes design and other steps were skipped and a pull request already exists.
This only covers pull requests you (a human or an agent) created and will fix and manage with this flow from now on. If asked to review a pull request created by someone else, follow the pr-review flow (`saki skill show pr-review`) instead of this flow.
In that case too, generate documents from the pull request and bring it into the flow, so that the human can understand the pull request and review and fix it properly.

1. Write Background / What / Why / Scope / Out of Scope / Behaviour / Implementation Plan / PR Explanation from the pull request's contents, following "Writing the Overview" in steps/overview.md, and add the pull request's URL to `pull_requests` in task.yaml. Once the task id is decided, name the herdr tab after the task (see "Naming the herdr Tab" in steps/start.md)
1. Get the human's approval of Background / What / Why / Scope / Out of Scope and Behaviour, showing the task id with them (see "Task ID" in topics/create-task.md). If the pull request contains out-of-scope changes, point them out at this time
1. Join step 3 of Steps at the pull request review. If the code changes during review, rewrite the PR Explanation at the end

Writing the documents and getting them approved are one stage, the detailed design's: create task.yaml with `saki task create --status agent-design`, keep `status` at `agent-design` while writing the documents, set `human-design` while waiting for the approval, and set `agent-impl` on joining step 3 (see "The Head of the Task Document" in the core instructions).

## Next

Once the human approves, set `status` to `agent-impl`, and follow `steps/implement.md` from the pull request review.
