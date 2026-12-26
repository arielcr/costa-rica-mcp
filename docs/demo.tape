# The source of docs/demo.gif: VHS (github.com/charmbracelet/vhs) opens Claude
# Code, types one question and records the answer. `make demo-gif`, from the
# repository root, records it again. That takes Go and a signed-in claude.
#
# A recording asks the model once and Hacienda two or three times. The model
# words its answer differently each time, so read the new GIF before keeping it,
# and look at every frame for anything about your account.

Output docs/demo.gif

Require go
Require claude

Set Shell "bash"
Set FontSize 14
Set Width 1000
Set Height 640
Set Padding 12
Set Theme "Catppuccin Mocha"
Set TypingSpeed 40ms
Set Framerate 20

# Unseen, the setup. First, compile what is checked out, so that the session
# runs this code and not an installed copy.
Hide
Type 'go build -o bin/costa-rica-mcp ./cmd/costa-rica-mcp && export PATH="$PWD/bin:$PATH"'
Enter
Wait@180s

# No email, organization, path, memory or suggestions, and the classic display.
# With this TERM, VHS draws the borders right.
Type 'export IS_DEMO=1 CLAUDE_CODE_HIDE_CWD=1 CLAUDE_CODE_DISABLE_AGENT_VIEW=1 CLAUDE_CODE_DISABLE_AUTO_MEMORY=1 CLAUDE_CODE_DISABLE_CLAUDE_MDS=1'
Enter
Type 'export CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION=false CLAUDE_CODE_DISABLE_ALTERNATE_SCREEN=1 TERM=tmux-256color'
Enter

# The header names the account's plan, after the model and the effort, and no
# option hides it. This blanks it, from column 39 of line 4, while Claude Code
# starts. The model and the effort are fixed so that the column is right.
Type `hide_plan() { for _ in 1 2 3 4 5; do sleep 0.8; printf '\0337\033[4;39H\033[K\0338'; done; }`
Enter

# The user's settings stay out, and this server is the only tool: there is no
# web search and no shell. Its tools are allowed, so nothing asks permission.
Type `servers='{"mcpServers":{"costa-rica":{"command":"costa-rica-mcp"}}}'`
Enter
Type `claude() { (hide_plan &); command claude --model claude-opus-5-6 --effort medium --setting-sources "" --permission-mode manual --tools "" --strict-mcp-config --mcp-config "$servers" --allowedTools mcp__costa-rica; }`
Enter
Type "clear"
Enter
Wait
Show

Sleep 500ms
Type "claude"
Sleep 300ms
Enter

# Unseen, the start.
Hide
Sleep 5s
Show

Sleep 500ms
Type "¿Cuál es el código CABYS para desarrollo de páginas web?"
Sleep 600ms
Enter

# Claude Code writes "for 9s · done 5:25 PM" under a finished answer.
Wait+Screen@90s /for .*done/
Sleep 7s
