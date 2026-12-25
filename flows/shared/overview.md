# Writing an Overview

This file is shared by dev-flow and pr-review. "Task" and `<task id>` also mean a review of pr-review and its review id.

The overview lets a reader judge the problem and direction without reading code.

- Background: write what the reader needs to know as a premise. What the related features or commands do (e.g. what `aqua vacuum` is, what `--init` is for), the history so far, and so on. Make sure the human never wonders "what was this again?"
- What / Why: write in terms of behaviour as seen by users. Do not write about internal implementation such as function or type names. If needed, write those where your flow explains the implementation (Implementation Plan in dev-flow, the PR Explanation in pr-review) or in details.md
  - When the change itself is about internal implementation, such as refactoring, it may talk about internal implementation. Even then, make sure the reader can grasp the premises from Background
- For changes that alter behaviour, write Before / After in What, showing what changes and how by contrast (e.g. the current result and the result after the change when running the same command)
- Where possible, write the current problem in Why as bug reproduction steps to make it easy to picture
  - How To Reproduce: steps (example configuration files and commands)
  - Expected Behaviour: the expected behaviour
  - Actual Behaviour: the actual behaviour
  - This may be omitted for changes it does not fit, such as new features or improvements
- Write the other sections, such as Scope and Out of Scope, in terms of behaviour as much as possible too
