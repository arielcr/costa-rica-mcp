# The source of docs/demo.gif: VHS (github.com/charmbracelet/vhs) types one
# question into a real Claude Code session whose only tool is this server.
# `make demo-gif`, from the repository root, records it again. That takes Go, jq
# and a signed-in claude.
#
# A recording asks the model once and Hacienda two or three times. The model
# words its answer differently each time, so read the new GIF before keeping it.

Output docs/demo.gif

Require go
Require jq
Require claude

Set Shell "bash"
Set FontSize 14
Set Columns 101
Set Rows 18
Set Padding 12
Set Theme "Catppuccin Mocha"
Set TypingSpeed 40ms
Set Framerate 20

# Unseen: compile what is checked out, so that the session runs this code and
# not an installed copy.
Hide
Type 'go build -o bin/costa-rica-mcp ./cmd/costa-rica-mcp && export PATH="$PWD/bin:$PATH" && clear'
Enter
Wait@180s
Show

Sleep 500ms
Type `docs/demo.sh "¿Cuál es el código CABYS para desarrollo de páginas web?"`
Sleep 600ms
Enter

Wait@90s
Sleep 8s
