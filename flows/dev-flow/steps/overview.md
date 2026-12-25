# 1. Settle the Direction (Human Approves)

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

1. Create task.yaml with `saki task create --status agent-overview` and generate the documents from the templates. Skip if they already exist. Once task.yaml is created, set the herdr pane (see "Setting the herdr Pane" in steps/start.md)
1. Write What and Why, and Out of Scope and Background if there is something to write
    - This stage confirms that the problem being solved and the direction are right before thinking about details
    - See "Writing the Overview" for how to write it
    - Don't have an agent review it. The overview is for making sure the human and the agent agree on what to do, and the human's review is enough for that. Repeating an agent review until it converges costs time and tokens for little gain at this stage
1. If there are blocking Open Questions, ask the human before asking for the approval (see "Blocking Open Questions" in the core instructions)
1. Get the human's approval of What / Why / Out of Scope / Background, showing the task id with them (see "Task ID" in topics/create-task.md). If there is no Out of Scope, say so. This becomes the basis for every later decision

## Writing the Overview

Read `shared/overview.md` first: it has the rules on how to write the overview. The sections, their order, and when to add them are in "Sections of an Implementation Task" in the core instructions. The rules below are those of dev-flow, in addition to them.

- Before writing the overview, look for related tasks with `saki task search` (see "Finding Related Tasks"), and write in Background what they decided or rejected
- Keep What to an outline. If there is a Background, point to it at the start of What (e.g. "See Background for the premises."). You may leave the explanation of terms to it, but What alone must tell what is done
- Use these forms only when they fit the task:
  - Before / After: when a contrast makes the change easier to grasp (e.g. the current result and the result after the change when running the same command). Write it in User-Facing Changes, or in What if it is short
  - How To Reproduce / Expected Behaviour / Actual Behaviour: for bug fixes, as `###` headings in Why. How To Reproduce has the steps (example configuration files and commands)
- Write Open Questions in terms of behaviour as much as possible too
- Write the direction, not the specification. Leave edge cases, exact conditions, and error handling details to step 2 as non-blocking Open Questions. If one is already decided, write it in User-Facing Changes or Internal Details instead of growing What into a specification
- Verify claims about behaviour before writing them (see "Verify Before Writing" in the core instructions)

## Finding Related Tasks

Past tasks hold discussions, decisions, rejected options, and Follow-ups that the current task should build on.
Find them with `saki task search`, which searches the name, the description, and the documents of the tasks, and prints the matched tasks as JSON, the most relevant first.

```sh
saki task search herdr tab
saki task search herdr -status:cancel type:implementation
saki task search https://github.com/suzuki-shunsuke/saki/pull/53
```

- The query has the syntax of `saki serve`'s search box: words (all must match), and `<key>:<values>` / `-<key>:<values>` for `type`, `status`, `assignee`, `parent`, `tag`, `repo`, `issue`, and `pr`. A value ending with `*` matches by prefix (e.g. `status:human-*`). `parent:<id>` matches the children of `<id>` and `<id>` itself, and `parent:*` the tasks with a parent. `saki task search` prints at most 20 tasks unless `--limit` is given: give `--limit 0` to list every child. `-word` doesn't exclude a word. Run `saki task search --help` for the details
- Each task in the output has `path` and `documents`, and `matches`, the lines of the documents containing a word. Read `matches` first, and read the documents of the tasks that look related
- Give the tasks directory's absolute path with `--tasks-dir` when you have moved to another directory, such as a worktree. A `cd` in one command can stay in effect in the next ones, and the command fails in a directory without `tasks`

## Next

Once the human approves, set `status` to `agent-design`, and follow `steps/design.md`.
