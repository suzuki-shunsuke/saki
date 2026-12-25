---
name: pr-explanation
summary: Write a document explaining the code of a pull request, only when a human asks for it
description: Writes a PR Explanation, a document explaining the code of a pull request in the order it is read, to help a human review it. Use when a human asks for a PR Explanation, or asks to explain the code of a pull request in a document. Do not use on your own just because a pull request was created or updated, and do not use to review a pull request created by someone else (use pr-review).
---

Write the PR Explanation of one pull request, open, merged, or closed. A human asks for it, in the conversation or with the explain PR button of `saki serve`. If the pull request isn't told, ask which one.

- Write only the PR Explanation. Don't change task.yaml (`status` and `session` included), the other documents, or anything on GitHub. This holds in the session working on the task too: keep `status` as it is while writing
- Don't clean up the task in the turn answering this request, even if it's `done` or `cancel`: the human reads the PR Explanation next, and may ask you to change it
- Don't have an agent review it

## 1. Read the Local Supplements

They may set the language and the style of the documents. If you have already read those of dev-flow in this session, go on.

- A skill named `dev-flow-local`. Look for it in the list of the skills available to you, not with a command, and don't invoke it if it isn't there
- `.claude/dev-flow.md` in the repository holding the task's directory, found from the task's absolute path, not from the current directory: a session may be in a worktree of another repository. Without a task, that of the current directory's repository. Read it with `if [ -f <path> ]; then cat <path>; fi`

Without a language set there, write in the language of the task's README.md, or in the language of the conversation without a task.

## 2. Decide the Task and the File

Never write for a review (`type: pr-review` in task.yaml), even if you are working on it or the request tells its directory: pr-review writes and updates its PR Explanation by its own rules. In the session of the review, follow `saki skill show pr-review steps/write.md` instead of this skill. Elsewhere, tell the human to ask in the session of the review, and stop.

1. If the request tells the directory of a task other than a review, or you are working on such a task with the pull request in `pull_requests`, that is the task: don't search
1. Otherwise, if the tasks directory exists (`if [ -d tasks ]; then ...; fi`), search it with `saki task search --limit 0 'pr:<owner>/<repo>#<number>'`. If you know the tasks directory but have moved to another directory, such as a worktree, give its absolute path with `--tasks-dir`
    - Leave out the reviews
    - One task is left: write for it
    - Two or more are left: ask the human which one
    - Only reviews matched: don't write, and tell the human as above
1. If there is no task, or no tasks directory, ask the human where to write. Don't create a task

In the task's directory, decide the file in this order:

1. The file which already explains this pull request, whatever its name is
1. `pr-explanation.md`, if the task has one pull request in `pull_requests` and the file doesn't exist
1. `pr-explanation-<owner>-<repo>-<number>.md`

Never overwrite the explanation of another pull request. Another session may be writing one at the same time, so don't use `pr-explanation.md` for a task with two or more pull requests even if it doesn't exist.
To tell which pull request a file explains and at which commit, read the line under the title of the Markdown (`<pull request URL> · head: <commit SHA>`), or `url` and `head_sha` of the `.json` of the HTML version.

## 3. Read the Pull Request

1. Get the pull request with `gh pr view <number> -R <owner>/<repo> --json title,body,state,url,baseRefOid,headRefOid,files`. `headRefOid` is the commit to explain
1. If the file already explains this commit, tell the human so and stop, unless the human explicitly asked you to write it again
1. Get the diff with `gh pr diff <number> -R <owner>/<repo>`. It always returns the latest diff, so get `headRefOid` again after it, and start over from the first step if it changed
1. Find a clone of the pull request's repository to read the code around the diff: the task's `worktrees`, the current directory, and then the clones on this machine (e.g. `ghq list -p <owner>/<repo>`, if ghq is installed). Check with `git -C <clone> remote -v` that a remote is the repository. If there is none, clone it to a temporary directory with `gh repo clone`
1. Read the files at the commit with `git -C <clone> show <commit SHA>:<path>`, not the files checked out: someone may be working there. For the same reason, don't check out, pull, or edit anything in a clone you didn't make. If the commit isn't there, fetch it with `git -C <clone> fetch <remote> pull/<number>/head`

If `gh pr diff` fails, for example because the diff is too large, make the diff in the clone. Get the merge base from GitHub, because one computed in the clone is wrong for a merged pull request and in a shallow clone:

```sh
gh api 'repos/<owner>/<repo>/compare/<baseRefOid>...<headRefOid>' --jq .merge_base_commit.sha
git -C <clone> fetch <remote> <merge base SHA>
git -C <clone> diff <merge base SHA> <headRefOid>
```

If the diff is empty, don't write: tell the human and stop.

What you already read in this session at the same commit doesn't need to be read again.

## 4. Write

Read `shared/pr-explanation.md` with `saki skill show pr-explanation shared/pr-explanation.md`: it has the purpose, how to write the PR Explanation, and its format. If the file already explains an older commit, rewrite it to match the new one, not only adding what changed.

For a task, read its README.md and the section `Places to Look At` of details.md, if any. The section has what the session which implemented the pull request wants the human to look at; it may be about an older commit, so check it against the code.

What to write in every pull request:

- Places to Look At: what you want the human to look at
    - Places where the implementation differs from the design in README.md (Code Changes), and why
    - Places with side effects or risks that you especially want checked
- Tests: what the tests confirm and what they don't

How to write:

- Only refer to the sections of README.md, such as User-Facing Changes and Internal Details, for the specification and the approach; don't duplicate them
- Without a task, take the intent from the pull request's description, and point out where the code differs from it

## 5. Report

Tell the human the path of the file, and a summary in a few lines. For a task, tell that it can be read with the task's `docs` button in `saki serve`.
