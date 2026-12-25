# Recording the Worktree

This file is shared by dev-flow and pr-review. "Task" and `<task id>` also mean a review of pr-review and its review id.

- When you create a worktree for the task, including when recreating one on resuming the task, record its absolute path in `worktrees` of task.yaml at once with `saki task add <task id> worktrees <path>`. If a task creates more than one worktree, record each of them
- `saki task cleanup` removes the worktrees recorded there (see `shared/cleanup.md`), so don't record one you didn't create for the task, such as the human's
