# PR Explanation: Contents

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Read `shared/pr-explanation.md` too: it has the purpose, how to write the PR Explanation, and its format. The rules below are those of dev-flow, in addition to that file.

What to write in every pull request:

- Places you want the human to look at. In step 3 the AI decides autonomously, so let the human verify those decisions
  - Places where the implementation differs from Code Changes, and why
  - Places with side effects or risks that you especially want checked
  - What tests confirm and what they do not

How to write:

- Only refer to Internal Details and Code Changes for the implementation approach, as well as to User-Facing Changes for the specification; do not duplicate them
- If `README.md` was made from an older template and has a PR Explanation section, delete the section
