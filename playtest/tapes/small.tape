# The screens in a small window: 60 by 20 cells.
#   small-menu.png   the launcher in its compact layout
#   small-host.png   "Host a game" in the same window
#   small-game.png   the small board with chess symbols, after 1. e4 and the answer
#   small-help.png   the help over the game
# Window: 60 by 20 cells. At FontSize 16, one cell is 10 by 21 pixels.
Output small.gif
Set Shell bash
Set FontSize 16
Set Columns 60
Set Rows 20
Set Padding 10

Hide
Type "PS1='$ '; clear"
Enter
Sleep 300ms
Show

Type "tchess"
Enter
Wait+Screen /Play the computer/
Sleep 2s
Screenshot small-menu.png
Sleep 200ms
Enter
Wait+Screen /Start hosting/
Sleep 500ms
Screenshot small-host.png
Sleep 200ms
Escape
Sleep 500ms
Type "q"
Wait+Line /^\$ *$/

Type "tchess solo --level 1 --mode blitz --color white"
Enter
Wait+Screen /no moves yet/
Sleep 500ms
Type "e4"
Enter
Wait+Screen /1\. e4 +[a-hNO]/
Sleep 1500ms
Screenshot small-game.png
Sleep 200ms
Type "?"
Sleep 500ms
Screenshot small-help.png
Sleep 200ms
Escape
Sleep 300ms
Type "qy"
Wait+Line /^\$ *$/
