# A window that is too small for the launcher: 36 by 9 cells. It needs 40 by 10.
#   tiny-menu.png   the message with the size that the launcher needs
#   tiny-game.png   the game, which still has room for the board alone
# Window: 36 by 9 cells. At FontSize 16, one cell is 10 by 21 pixels.
Output tiny.gif
Set Shell bash
Set FontSize 16
Set Columns 36
Set Rows 9
Set Padding 10

Hide
Type "PS1='$ '; clear"
Enter
Sleep 300ms
Show

Type "tchess"
Enter
Wait+Screen /too small/
Sleep 500ms
Screenshot tiny-menu.png
Sleep 200ms
Type "q"
Wait+Line /^\$ *$/

Type "tchess solo --level 1 --color white"
Enter
Sleep 2s
Screenshot tiny-game.png
Sleep 200ms
Type "qy"
Wait+Line /^\$ *$/
