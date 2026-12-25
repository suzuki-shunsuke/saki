# 2. Settle the Specification (Human Approves)

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

If you are bringing an existing pull request into the flow, follow `topics/existing-pr.md` instead of this file.

1. Check the premise of the approved overview once (see "Checking the Premise After Approval" in topics/premise-check.md)
1. Design the details for implementation, and write the discussion in details.md
1. Write the specification and behaviour the implementation must satisfy in Behaviour, and the implementation approach in Implementation Plan. Like the overview, write Behaviour in terms of behaviour as seen by users, and put function names and the like in Implementation Plan
1. If there are blocking Open Questions, ask the human before the agent review (see "Blocking Open Questions" in the core instructions)
1. Have an agent review the specification and implementation approach together, as topics/agent-review.md says
1. Get the human's approval of Behaviour. Implementation Plan is not subject to approval

## Next

Once the human approves, set `status` to `agent-impl`, and follow `steps/implement.md`, or `topics/sub-tasks.md` if the task was split into sub tasks.
