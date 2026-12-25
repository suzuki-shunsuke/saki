# Investigation Tasks

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

If what to do (What) is not yet clear and investigation or organizing information is needed to decide it, create an investigation task.
An investigation task's What is "investigating and organizing information" itself. Once what to do concretely is decided, create a separate task to implement it.

Proceeding as an implementation task with a vague What leaves Out of Scope unsettled too, so What / Out of Scope cannot serve as review criteria.
Separating investigation from implementation lets the human approve the investigation's conclusion (what to do) before the implementation task starts through the normal flow.

- Set `type` in task.yaml to `investigation`, and generate the document from `saki skill show dev-flow templates/investigation.md`
- Do not change code or create pull requests. Even if you write code experimentally for verification, do not turn it into a pull request
- If you create a git worktree for the investigation, record it (see "Recording the Worktree" in shared/worktree.md), so that it's removed when the task is cleaned up
- Even if What becomes clear during the investigation, do not proceed directly to implementation. Have the human approve the conclusion, and create an implementation task

## 1. Settle the Investigation's Direction (Human Approves)

1. Create task.yaml with `saki task create --type investigation --status agent-overview` and generate the document from the templates. Skip if they already exist. Once task.yaml is created, set the herdr pane (see "Setting the herdr Pane" in steps/start.md)
1. Write Background / What / Why / Scope / Out of Scope
    - Background: what is already known and the history, as premises for the investigation
    - What: what to investigate and organize
      - Questions: the questions the investigation should answer. Write them concretely as a bullet list (e.g. "Which job is hitting X's rate limit?", "Should we choose option A or option B?")
      - Done When: the condition for ending the investigation (e.g. "All Questions are answered and one option to implement has been chosen")
    - Why: why the investigation is needed. What is undecided, and what will be decided from the investigation's conclusion
    - Scope / Out of Scope: what is and is not investigated
1. Get the human's approval, showing the task id with it (see "Task ID" in topics/create-task.md). Don't have an agent review it, as in step 1 of Steps. If there are blocking questions about the direction, ask them before asking for the approval

## 2. Investigate (AI Runs)

1. Check the premise of the approved direction once (see "Checking the Premise After Approval" in topics/premise-check.md)
1. Investigate. Look for related tasks too (see "Finding Related Tasks" in steps/overview.md). Record what you looked into, what you tried, and the sources (URLs, commands and their output, etc.) in details.md as primary information
1. In Findings, summarize what was learned for each Question. Show the evidence with links to details.md or the sources
1. In Conclusion, write the investigation's conclusion (what to do and not do). If there are multiple options, write a comparison and the recommended option
1. In Next Tasks, write candidate tasks to create from the conclusion. Write each in enough detail to convey an outline of its What / Why / Out of Scope
    - Next Tasks are the tasks needed to carry out the conclusion. Write out-of-scope improvements found along the way in Follow-ups instead. Don't write the same item in both
1. Have an agent review it, as topics/agent-review.md says. Have it check that the Questions are answered, that the Findings are based on evidence, and that the Conclusion follows from the Findings

If the approved Questions / Scope cannot produce an answer, or the investigation's direction needs to change, do not decide on your own; ask the human, update the document, then proceed.

## 3. Decide on the Conclusion (Human Approves)

1. Get the human's approval of Findings / Conclusion / Next Tasks. If any Follow-up is undecided, ask which of them become tasks too
1. Create a new task for each approved Next Task (`type: implementation`, or `type: investigation` if further investigation is needed)
    - In the new task's Background, write the investigation task's conclusion and a link to the investigation task's document
    - Set both `derived_from` / `derived_tasks` in task.yaml
    - Create each as a draft (see "Drafting a Task for Later" in topics/draft.md). Its overview is written from the investigation's conclusion, and reviewed and approved in its own session when it is started
1. Create a new task for each Follow-up the human chose
    - Create each as a draft (see "Drafting a Task for Later" in topics/draft.md). Its overview is reviewed and approved in its own session when it is started
    - In the investigation task's Follow-ups, write the task id next to each item that became a task, and that it won't be one next to each item the human decided against
    - Don't set `derived_from` / `derived_tasks` (see "Creating a Task" in topics/create-task.md)
1. Set the investigation task's `status` to `done`
1. Once nothing is left for the human, clean the investigation task up (see "Cleaning Up a Finished Task" in steps/cleanup.md)

## Next

Once the task is `done` or `cancel`, follow `steps/cleanup.md`.
