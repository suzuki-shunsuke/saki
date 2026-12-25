# Steps 1-3. Collect Information and Write the Documents

This is a part of the instructions of pr-review. "The core instructions" means what `saki skill show pr-review` prints. If they aren't in your context, run that first, in a separate command.

When you revise the explanations in the documents after step 3, follow the rules of steps 2 and 3 here too.

## 1. Collect Information

1. Get the pull request's information
    - `gh pr view <number> -R <owner>/<repo> --json title,body,author,baseRefName,headRefName,headRefOid,files,additions,deletions,labels,closingIssuesReferences,url`
    - Right after this, create `tasks/<review id>/task.yaml` and set `session` to this session (see "task.yaml" in the core instructions)
    - `gh pr diff <number> -R <owner>/<repo>`
    - Existing review comments and conversations (`gh pr view --comments`, `gh api repos/<owner>/<repo>/pulls/<number>/comments`)
    - CI results (`gh pr checks`)
1. Collect the intent and history of the change from the pull request's description, linked issues, and related pull requests
1. The diff alone does not show callers or surrounding context, so check out the pull request's head with git worktree and read the code. Record the worktree's path in `worktrees` of task.yaml (see "Recording the Worktree" in shared/worktree.md)
1. Base everything written from here on on the head SHA at this point. Record it as Reviewed Head in README.md

Record the collected information and its sources in details.md.

## 2. Write the Overview and Specification

Generate the document from `saki skill show pr-review templates/review.md` and write Background / What / Why / Scope / Out of Scope / Behaviour.

### How to Write the Overview

Read `shared/overview.md` first: it has the rules on how to write each section. Write Behaviour in terms of behaviour as much as possible too, and put function names and the like in the PR Explanation.

The overview is of the problem the pull request tries to solve and its direction. For pull requests by others, also follow these rules.

- Do not copy the pull request's description as is. Fill in premises the description does not state (what the related features do, the history) so that someone without the context can read it
- Explicitly note places where the description and the implementation disagree, as disagreements
- For changes that alter behaviour, write Before / After in What, showing what changes and how by contrast (e.g. the current result and the result after the change when running the same command)
- Where possible, write the current problem in Why as bug reproduction steps to make it easy to picture
  - How To Reproduce: steps (example configuration files and commands)
  - Expected Behaviour: the expected behaviour
  - Actual Behaviour: the actual behaviour
  - This may be omitted for changes it does not fit, such as new features or improvements
- In Scope, write what the pull request actually changes; in Out of Scope, write what the pull request intentionally does not change (if the description or issue says so)
- If the pull request includes changes outside its purpose (incidental refactoring, changes to unrelated files, etc.), write them in "Out-of-Scope Changes"
- Mark anything written from a guess with `(guess)` and write the evidence in details.md. Write anything you cannot confirm in Questions for Author

## 3. Write the PR Explanation

Read `shared/pr-explanation.md` first: it has the purpose, how to write the PR Explanation, and its format. Write pr-explanation.md following it and the rules below. In the PR Explanation section of README.md, write only the TL;DR and a link to pr-explanation.md.

While README.md explains "what the pull request does", the PR Explanation explains "how the code works".

What to write in every pull request:

- Places to look at
  - Links to the `must` / `should` Review Findings
  - Places where the implementation disagrees with the pull request's description or issue
  - Places that are not findings but that the reviewer should understand (changes with side effects or a wide impact, behaviour that is hard to follow)
- Tests: what the tests in the pull request confirm and what they do not, and the CI results

How to write:

- Pin the GitHub links to code locations to the Reviewed Head
- In Tests, add `- CI: ...` for the CI results after `- Not confirmed: ...`

## Next

Follow `steps/review.md`.
