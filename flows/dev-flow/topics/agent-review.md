# Having an Agent Review

This is a part of the instructions of dev-flow. "The core instructions" means what `saki skill show dev-flow` prints. If they aren't in your context, run that first, in a separate command.

Follow this file when you have an agent review a design (User-Facing Changes, Internal Details, and Code Changes), the results of an investigation, a pull request, or a change of a pull request.

## Review Rounds

A round is one whole review by a new subagent, followed by checks of the fixes by the same subagent. Checking is much cheaper than a new subagent, which reads everything again, but a new subagent finds what the earlier ones missed. So use the same subagent to check fixes, and a new one to look at the whole again after important fixes.

1. Have a new subagent review the whole: the documents, the pull request, or the diff if only a change of the pull request is reviewed. Don't tell it the comments of the earlier rounds. If it may read details.md, tell it not to read the section `Agent Reviews`, which has them (see "Recording the Rounds")
1. Decide whether to accept each comment. If there is no comment that needs fixing, or you accept none, finish
1. Fix the accepted comments, and have the same subagent check the fixes and what they affect. Tell it what you fixed, and which comments you rejected and why. If it reports remaining or new comments, handle them and have it check again, until none remain
1. Look at all the comments accepted in the round, including those raised while checking
    - If any of them is major, start the next round from step 1 with another new subagent
    - If all of them are minor, finish

There is no upper limit on the number of rounds. If the loop stopped to ask the human, reflect the answer and resume from where it stopped.

To have the same subagent check the fixes, send a message to it with the tool for messaging an agent that has run (`SendMessage` in Claude Code). Don't start another subagent for it.
If you can't continue the same subagent, for example because the session changed, the subagent isn't found, or there is no such tool:

- If the round has a major comment, skip the check and start the next round
- If all the comments of the round are minor, check the fixes yourself and finish

### Major and Minor Comments

Decide it yourself for each comment you accept. When in doubt, it's major.

- Minor: fixing it changes none of the following. For example, typos, wording for readability, links, omissions in a list in an explanation, and aligning a document with what was decided
    - What was decided: the specification, the implementation approach, the places to change, and the answers and the conclusion of an investigation
    - How programs behave, and what tests check
    - What a human or an agent reading the document does. Where the text itself is the product, such as instructions for agents, a fix of the wording is major if it changes what the reader does
- Major: everything else, including missing tests and missing places to change

### Model

- In reviews of a design, run the new subagents of the second and later rounds on Sonnet (`model: sonnet` of the Agent tool in Claude Code). This is a trial to make reviews cheaper
- Otherwise don't specify the model, so that the subagent runs on the same model as this session: the first round of a design, and every round of an investigation and a pull request. Do the same if this session runs on Sonnet or a cheaper model, or if you can't specify the model or use Sonnet. Don't stop or ask the human about it
- If the design is rewritten after its review finished, for example because the human asked to change the specification, and is reviewed again, count the rounds from the first again

### Recording the Rounds

Record each round in details.md, in a section `Agent Reviews` with nothing else in it, so that a new subagent can skip it: the model of the subagent, whether each comment was accepted or rejected and why, whether each accepted comment is major or minor, and the results of the checks.

## Review Rules

- Have a subagent with a fresh context do a whole review, and pass it only the documents (the pull request, for pull request reviews). Passing the writer's context drags the reviewer toward the writer's conclusions. Only when the same subagent checks the fixes, tell it also what step 3 of "Review Rounds" says
- Use the agent type `saki-reviewer` for that subagent if it's in the list of the agent types you can use. It has only the tools a review needs, so it starts with much fewer tokens. If it isn't in the list, use the usual subagent, without asking the human or telling them to install it
- Have the reviewer report only comments that need fixing in light of the document's purpose and scope. Do not have it report matters of taste or nits
- In reviews of a design, also have it check that the premises are written, that User-Facing Changes is not written in terms of internal implementation, and that What has no details that belong to User-Facing Changes or Internal Details (see "Sections of an Implementation Task" in the core instructions)
- Write out-of-scope comments in Follow-ups
- If the same point goes back and forth, stop the loop and ask the human
- If a comment's fix depends on an undecided blocking Open Question, do not write out every branch; stop the loop and ask the human (see "Blocking Open Questions" in the core instructions)
