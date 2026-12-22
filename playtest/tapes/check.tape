# A check and a mate in games between two copies of tchess, in the midnight theme. The other one
# runs in a hidden terminal (playtest/peer.sh). It is Grace; the visible player is Ada.
#   check-wait.png   Grace is to move
#   check-check.png  the bishop gives check: the panel says so, and the pieces that help are marked
#   check-king.png   Ada picks the king, which has no safe square: the words say what helps
#   check-mate.png   a second game: fool's mate
# Window: 120 by 40 cells. At FontSize 14, one cell is 9 by 18 pixels.
Output check.gif
Set Shell bash
Set FontSize 14
Set Columns 120
Set Rows 40
Set Padding 10

Hide
Type "PS1='$ '; set +m; peer.sh 'join 127.0.0.1' 1:e6 3:Bb4 2>/dev/null & clear"
Enter
Sleep 300ms
Show

Type "tchess host --mode blitz --color white --theme midnight"
Enter
Wait+Screen /Grace joined/
Sleep 1s
Type "d4"
Enter
Wait+Screen /BLACK TO MOVE/
Sleep 300ms
Screenshot check-wait.png
Sleep 200ms
Wait+Screen /1\. d4 +e6/
Sleep 700ms
Type "c4"
Enter
Wait+Screen /WHITE IS IN CHECK/
Sleep 1500ms
Screenshot check-check.png
Sleep 200ms
# The cursor is on c4.
Right 2
Down 3
Enter
Wait+Screen /no safe square/
Sleep 300ms
Screenshot check-king.png
Sleep 200ms
Type "qy"
Wait+Line /^\$ *$/

Hide
Type "kill $! 2>/dev/null; clear; peer.sh 'join 127.0.0.1' 1:e5 3:Qh4 2>/dev/null & clear"
Enter
Sleep 300ms
Show
Type "tchess host --mode blitz --color white --theme midnight"
Enter
Wait+Screen /Grace joined/
Sleep 1s
Type "f3"
Enter
Wait+Screen /1\. f3 +e5/
Sleep 700ms
Type "g4"
Enter
Wait+Screen /CHECKMATE/
Sleep 4s
Screenshot check-mate.png
Sleep 200ms
Type "q"
Wait+Line /^\$ *$/
Hide
Type "kill $! 2>/dev/null; clear"
Enter
Sleep 300ms
