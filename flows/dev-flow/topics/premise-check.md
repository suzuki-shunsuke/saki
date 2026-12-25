# Checking the Premise After Approval

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Right after the human approves the overview, before starting the next work, check once yourself whether the task is still worth doing and whether its premises are right.
No agent reviews the overview before the approval, and rejecting a task before the human and the agent agree on what it is would be too early. After the approval, what the task is has been settled, so this is the time to check it.

This check is done at these points:

- An implementation task: at the start of step 2 of Steps, before designing the details
- An investigation task: at the start of step 2 of "Investigation Tasks" in steps/investigation.md, before investigating
- A project: in step 3 of "The Flow of a Project" in topics/project.md, after the approval and before creating and linking the tasks

Check the following:

- Whether the task is still needed. For example, it may already be solved by another change, or its goal may be reached in another way
- Whether the premises written in Background and Why are right. For example, whether the behaviour they describe is still so on the latest default branch, and whether the problem still reproduces

Do it yourself, not with a subagent, and only once: this is not a review loop. Record what you checked (the commands you ran and the code you read) and the results in details.md.

- If you find no problem, go on to the next work without asking the human
- If you find a problem, don't go on. Tell the human what the problem is, and ask what to do (e.g. revise the overview, cancel the task, or go on as it is). Write the question as the Next Action, and set `status` to `human-design` for an implementation task and `human-impl` for an investigation task. A project has no Next Action: write the question in its `status_detail`, and its `status` stays `not-started`
- If the human chooses to revise the overview, set `status` back to the value of the overview's stage (`agent-overview` for an implementation task and an investigation task, and `human-overview` when asking for the approval again; a project stays `not-started`), set the Next Action to that of writing the overview (for a project, `status_detail`), revise it, and ask for the approval again. After the approval, don't repeat this check: go on to the next work, because the human approved the revised overview knowing the problem

A task brought into the flow from an existing pull request (see "When a Pull Request Already Exists" in topics/existing-pr.md) skips this check: the change already exists, and the human approves the overview and Behaviour together.
