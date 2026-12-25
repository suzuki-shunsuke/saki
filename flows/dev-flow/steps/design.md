# 2. Settle the Specification (Human Approves)

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

If you are bringing an existing pull request into the flow, follow `topics/existing-pr.md` instead of this file.

1. Check the premise of the approved overview once (see "Checking the Premise After Approval" in topics/premise-check.md)
1. Look at What again, and move the details left in it to User-Facing Changes or Internal Details. If they are only moved without changing the meaning, don't ask for the approval of the overview again
1. Design the details for implementation, and write the discussion in details.md
1. Write the detailed design as "Sections of an Implementation Task" in the core instructions says
    - User-Facing Changes: the specification the implementation must satisfy, as seen by users. Don't write function names and the like
    - Internal Details: decisions that had alternatives, with the reasons, and conditions to keep
    - Code Changes: which files to change and how, including the tests
1. If there are blocking Open Questions, ask the human before the agent review (see "Blocking Open Questions" in the core instructions)
1. Have an agent review the three sections together, as topics/agent-review.md says
1. Get the human's approval of User-Facing Changes and Internal Details, those that exist. If there is neither, ask the human to approve that there are no details beyond What. Code Changes is not subject to approval

## Next

Once the human approves, set `status` to `agent-impl`, and follow `steps/implement.md`, or `topics/sub-tasks.md` if the task was split into sub tasks.
