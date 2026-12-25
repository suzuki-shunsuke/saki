# Writing an Overview

This file is shared by dev-flow and pr-review. "Task" and `<task id>` also mean a review of pr-review and its review id.

The overview lets a reader judge the problem and direction without reading code.

- Background: write what the reader needs to know as a premise. What the related features or commands do (e.g. what `aqua vacuum` is, what `--init` is for), the history so far, and so on. Make sure the human never wonders "what was this again?"
- What / Why: write in terms of behaviour as seen by users. Do not write about internal implementation such as function or type names. If needed, write those where your flow explains the implementation (Internal Details and Code Changes in dev-flow, the PR Explanation in pr-review) or in details.md
  - When the change itself is about internal implementation, such as refactoring, it may talk about internal implementation. Even then, make sure the reader can grasp the premises from Background
- Write the other sections, such as Scope and Out of Scope, in terms of behaviour as much as possible too
