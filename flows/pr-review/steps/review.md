# 4. Have Agents Review

This is a part of the instructions of pr-review. "The core instructions" means what `saki skill show pr-review` prints. If they aren't in your context, run that first, in a separate command.

1. Pull request review: have a subagent with a fresh context review the pull request, given only the pull request (URL, diff, checked-out code). Do not pass the documents or your own interpretation. Passing the writer's context drags it toward the writer's conclusions
    - Aspects: correctness (bugs, boundary conditions, error handling), whether the change is sufficient for the pull request's purpose and contains nothing extra, whether it breaks compatibility, security, and the validity of tests
    - Have it report only findings that need fixing and questions to confirm with the pull request author. Do not have it report matters of taste or nits
1. Verify the findings: for each finding, read the code to check whether it really holds. Reject findings that do not hold and write the reason in details.md
1. Write the findings that hold in Review Findings in README.md (see "How to Write Review Findings")
1. Document review: give README.md, pr-explanation.md, and the pull request to another subagent with a fresh context, and have it check whether the documents explain the pull request correctly
    - Statements that differ from the facts, important changes in the pull request that are not explained, and guesses not marked with `(guess)`
    - Whether the documents follow "How to Write the Overview" in steps/write.md (whether premises are written, whether they avoid talking in terms of internal implementation)
1. Reflect the findings on the documents, following the rules in `steps/write.md`

Use the agent type `saki-reviewer` for the subagents of both reviews if it's in the list of the agent types you can use. It has only the tools a review needs, so it starts with much fewer tokens. If it isn't in the list, use the usual subagent, without asking the human or telling them to install it.

Run the pull request review and the document review once each. Do not repeat them until they converge as in dev-flow. Reviewing does not change the pull request's code, so repeating only increases the variance of the findings. If, after reflecting the findings, there are places in the documents whose correctness you are not confident about, tell the human when handing over.

## How to Write Review Findings

For each finding, write the following.

- Severity
  - `must`: should be fixed before merging (bugs, data corruption, security, breaking compatibility, etc.)
  - `should`: better fixed, but the merge decision is left to the human
  - `question`: the intent cannot be read and you want to confirm with the pull request author
- Location: a GitHub link pinned to a commit SHA
- Problem: what is wrong
- Evidence: the concrete input or state that causes the problem, and its result
- Suggestion: a proposed fix (if any)

Write improvement ideas outside the pull request's purpose in Follow-ups, not in Review Findings.

## Next

Follow `steps/handover.md`.
