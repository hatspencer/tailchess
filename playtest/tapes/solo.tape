# A blitz game against the computer, with moves by the cursor and by typed notation.
#   solo-start.png   the board before the first move
#   solo-pick.png    the pawn on e2 is picked up: its squares are marked
#   solo-move1.png   after 1. e4, which the cursor made, and the answer
#   solo-move2.png   after 2. Nc3, which was typed, and the answer
#   solo-leave.png   the question before the program ends
# Window: 120 by 40 cells. At FontSize 14, one cell is 9 by 18 pixels.
Output solo.gif
Set Shell bash
Set FontSize 14
Set Columns 120
Set Rows 40
Set Padding 10

Hide
Type "PS1='$ '; clear"
Enter
Sleep 300ms
Show

Type "tchess solo --level 1 --mode blitz --color white"
Enter
Wait+Screen /no moves yet/
Sleep 1s
Screenshot solo-start.png
Sleep 200ms
Enter
Sleep 500ms
Screenshot solo-pick.png
Sleep 200ms
Up 2
Enter
Wait+Screen /1\. e4 +[a-hNO]/
Sleep 1500ms
Screenshot solo-move1.png
Sleep 200ms
Type "Nc3"
Enter
Wait+Screen /2\. Nc3 +[a-hNBRQKO]/
Sleep 1500ms
Screenshot solo-move2.png
Sleep 200ms

Type "q"
Wait+Screen /Leave the game/
Sleep 300ms
Screenshot solo-leave.png
Sleep 200ms
Type "y"
Wait+Line /^\$ *$/
