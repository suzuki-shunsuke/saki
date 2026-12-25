// Package skill implements the 'saki skill' command, which prints the skills
// (dev-flow, pr-explanation, pr-review, and slide) embedded in saki.
package skill

import (
	"github.com/spf13/cobra"
	"github.com/suzuki-shunsuke/saki/flows"
	"github.com/suzuki-shunsuke/saki/pkg/controller/skill"
)

// PermissionHelp tells how to let Claude Code run `saki skill show` without asking
// each time. It is shared with the help of the serve command.
const PermissionHelp = `Claude Code asks for approval each time it runs "saki skill show", and
"saki assignee" when it creates a task, unless the commands are allowed. To allow them,
add them to permissions.allow in the settings of Claude Code (e.g. ~/.claude/settings.json):

  {
    "permissions": {
      "allow": ["Bash(saki skill show:*)", "Bash(saki assignee)"]
    }
  }`

const longHelp = `Print the skills embedded in saki.

saki embeds the skills dev-flow, pr-explanation, pr-review, and slide. A coding agent reads a
skill by running "saki skill show <name>" and follows it, so the skill always matches the
installed saki, and you don't need to install the skill. saki serve starts Claude Code with a prompt
telling it to run the command.

$ saki skill list
$ saki skill show dev-flow
$ saki skill show dev-flow templates/design.md

` + PermissionHelp + `

To start a skill by hand, e.g. by typing /dev-flow in Claude Code, install the thin skill,
which only tells the agent to run "saki skill show":

  gh skill install suzuki-shunsuke/saki dev-flow --agent claude-code --scope user

dev-flow doesn't write a PR Explanation, a document explaining the code of a pull request. To
get one, use the explain PR button of saki serve, ask the session of the task, or install the
skill pr-explanation as above and type /pr-explanation <the URL of the pull request>.

dev-flow and pr-review have subagents review designs, investigation results, pull requests,
and documents. To make the reviews cheaper, save the definition of the agent saki-reviewer,
which has only the tools Bash and Read, so that a review doesn't start by loading the list of
skills and so on. Without it, they review with the usual subagent:

  mkdir -p ~/.claude/agents
  saki skill show dev-flow agents/saki-reviewer.md > ~/.claude/agents/saki-reviewer.md

saki doesn't update the saved file. Save it again when an update of saki changes the definition.

saki-reviewer can't use the tools of MCP servers. To let the reviews use them, e.g. to read
Slack or Jira, add them to tools in the saved file:

  tools: Bash, Read, ToolSearch, mcp__slack__*

Replace mcp__slack__ with the prefix of the names of the tools of your MCP server. It can differ
from the name of the server, e.g. mcp__claude_ai_Slack__ for a connector of claude.ai. A wrong
prefix may not cause an error: the tools are just missing. With ToolSearch, the definitions of
the tools are loaded only when they are needed.

The * also allows the tools that write, such as posting a message. To allow only some tools,
list their full names instead. Saving the definition again removes what you added, so add it
again.`

// New creates the skill command. It writes to the command's output, which is stdout
// unless a test sets it with SetOut.
func New() *cobra.Command {
	ctrl := skill.New(flows.FS)
	cmd := &cobra.Command{
		Use:   "skill",
		Short: "Print the skills embedded in saki",
		Long:  longHelp,
		Args:  cobra.NoArgs,
	}
	cmd.AddCommand(
		&cobra.Command{
			Use:   "list",
			Short: "List the skills",
			Args:  cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error {
				return ctrl.List(cmd.OutOrStdout())
			},
		},
		&cobra.Command{
			Use:   "show <name> [<path>]",
			Short: "Print a skill or a file of a skill",
			Long: `Print a skill or a file of a skill.

Without <path>, it prints the body of the skill. With <path>, it prints the file of the
skill that the body refers to, such as templates/design.md. The files in shared/ are shared
by the skills, and are the same whichever skill you give.

$ saki skill show dev-flow
$ saki skill show dev-flow templates/design.md
$ saki skill show pr-review shared/cleanup.md`,
			Args: cobra.RangeArgs(1, 2), //nolint:mnd
			RunE: func(cmd *cobra.Command, args []string) error {
				p := ""
				if len(args) == 2 { //nolint:mnd
					p = args[1]
				}
				return ctrl.Show(cmd.OutOrStdout(), args[0], p)
			},
		},
	)
	return cmd
}
