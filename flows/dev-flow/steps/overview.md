# 1. Settle the Direction (Human Approves)

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

1. Create task.yaml with `saki task create --status agent-overview` and generate the documents from the templates. Skip if they already exist. Once the task id is decided, name the herdr tab after the task (see "Naming the herdr Tab" in steps/start.md)
1. Write Background / What / Why / Scope / Out of Scope
    - This stage confirms that the problem being solved and the direction are right before thinking about details
    - See "Writing the Overview" for how to write it
    - Don't have an agent review it. The overview is for making sure the human and the agent agree on what to do, and the human's review is enough for that. Repeating an agent review until it converges costs time and tokens for little gain at this stage
1. If there are blocking Open Questions, ask the human before asking for the approval (see "Blocking Open Questions" in the core instructions)
1. Get the human's approval of Background / What / Why / Scope / Out of Scope, showing the task id with them (see "Task ID" in topics/create-task.md). This becomes the basis for every later decision

## Writing the Overview

Read `shared/overview.md` first: it has the rules on how to write each section. The rules below are those of dev-flow, in addition to that file.

- Before writing the overview, look for related tasks with `saki task search` (see "Finding Related Tasks"), and write in Background what they decided or rejected
- Write Open Questions in terms of behaviour as much as possible too
- Write the direction, not the specification. Leave edge cases, exact conditions, and error handling details to Behaviour in step 2: record them in details.md or as non-blocking Open Questions instead of growing What into a specification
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
- Give the tasks directory's absolute path with `--tasks-dir` when you have moved to another directory, such as a worktree

## Next

Once the human approves, set `status` to `agent-design`, and follow `steps/design.md`.
