# The state of the game in the panel at the right, and in the status line of a small window.
#   status-turn.png       the user is to move
#   status-check.png      a check that looks like a mate: one piece can stop it, and has a mark
#   status-mate.png       fool's mate, as White sees it
#   status-stalemate.png  a stalemate
#   status-bars.png       the check without a panel, 60 by 38 cells
#   status-tiny.png       the check beside the clock, 34 by 12 cells
# Window: 120 by 42 cells. At FontSize 14, one cell is 9 by 18 pixels.
Output status.gif
Set Shell bash
Set FontSize 14
Set Columns 120
Set Rows 42
Set Padding 10

Hide
Type "PS1='$ '; shot() { clear; v=$1; shift; tchess frame $v --width 120 --height 40 $@; }"
Enter
Sleep 300ms
Show

Type "shot start"
Enter
Wait+Screen /WHITE TO MOVE/
Sleep 500ms
Screenshot status-turn.png
Sleep 200ms
Type "shot blocks"
Enter
Wait+Screen /WHITE IS IN CHECK/
Sleep 500ms
Screenshot status-check.png
Sleep 200ms
Type "shot mated"
Enter
Wait+Screen /CHECKMATE/
Sleep 500ms
Screenshot status-mate.png
Sleep 200ms
Type "shot stalemate"
Enter
Wait+Screen /STALEMATE/
Sleep 500ms
Screenshot status-stalemate.png
Sleep 200ms
Type "shot blocks --width 60 --height 38"
Enter
Wait+Screen /WHITE IS IN CHECK/
Sleep 500ms
Screenshot status-bars.png
Sleep 200ms
Type "shot blocks --width 34 --height 12"
Enter
Wait+Screen /WHITE IS IN CHECK/
Sleep 500ms
Screenshot status-tiny.png
Sleep 200ms
