# PR Explanation

This file is shared by pr-review and pr-explanation. "Task" and `<task id>` also mean a review of pr-review and its review id.

Purpose:

- A document to assist human review

What to write:

How to write it depends on the pull request, but code changes generally include the following.

- At the top, write a short summary of the changes per module unit (Package in Go)
- Structure the body around the order in which the code is read (the execution flow), and in that order describe the role, callers, and changes of each changed function, type, etc.

The following is an example for a change to code written in Go.

- At the top, write a short summary of the changes per Package
- Structure the body around the order in which the code is read (the execution flow), and in that order describe what each changed function does, where it is called from, and what changed

How to write:

- Only refer to the specification in the task's `README.md`; do not duplicate it. Focus on explaining the code
- Point to code locations with GitHub links pinned to a commit SHA (`https://github.com/<owner>/<repo>/blob/<commit SHA>/<path>#L<start>-L<end>`), so the links do not drift when the pull request is updated
- Attach the corresponding code snippet to each item of the explanation

What to write in Places to Look At and Tests is in the instructions that led you here.

## PR Explanation Format

Write the PR Explanation in Markdown in `tasks/<task id>/pr-explanation.md`, or in the file the instructions that led you here decide. Order each step as "explanation → link → code snippet", so reading from top to bottom follows the order in which the code is read.

````markdown
# PR Explanation: <pull request title>

<pull request URL> · head: <commit SHA>

## TL;DR

<a few lines>

## Summary of Changes

| Module | Changes |
|--------|---------|
| pkg/foo | ... |

## Places to Look At

- ⚠️ <something that needs a decision>: <details>
- <something to check>: <details>

## Tests

- Confirmed: ...
- Not confirmed: ...

## Code Walkthrough

### 1. <step heading> (pkg/foo)

<the role of this function, where it is called from, what changed>

[pkg/foo/foo.go#L40-L44](https://github.com/<owner>/<repo>/blob/<commit SHA>/pkg/foo/foo.go#L40-L44)

```diff
 func Foo() error {
-	return bar()
+	if err := bar(); err != nil {
+		return fmt.Errorf("bar: %w", err)
+	}
+	return nil
 }
```

### 2. ...
````

- Limit snippets to the range needed for the explanation. Do not paste whole files or whole hunks
- Use `diff` to show changes, and a code block in the relevant language to show new code or surrounding context

For pull requests whose diff is too long to read comfortably in Markdown, you may generate HTML with the code on the left and the explanation on the right. See `saki skill show pr-explanation shared/pr-explanation-html.md` for the steps.
