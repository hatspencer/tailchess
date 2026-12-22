# A game between two copies of tchess on the loopback address. The other one runs in a hidden
# terminal (playtest/peer.sh). It is Grace; the visible player is Ada.
#   netgame-waiting.png  Ada hosts and waits: the screen shows the join command
#   netgame-host.png     Grace joined: the board of the host after 1. e4 e5 2. Nf3 Nc6
#   netgame-joined.png   the other direction: Ada joined Grace, and plays black from below
# Window: 120 by 40 cells. At FontSize 14, one cell is 9 by 18 pixels.
Output netgame.gif
Set Shell bash
Set FontSize 14
Set Columns 120
Set Rows 40
Set Padding 10

Hide
Type "PS1='$ '; set +m; peer.sh 'join 127.0.0.1' 1:e5 3:Nc6 2>/dev/null & clear"
Enter
Sleep 300ms
Show

Type "tchess host --mode blitz --color white"
Enter
Wait+Screen /waiting for a player/
Sleep 1500ms
Screenshot netgame-waiting.png
Sleep 200ms
Wait+Screen /Grace joined/
Sleep 1s
Type "e4"
Enter
Wait+Screen /1\. e4 +e5/
Sleep 700ms
Type "Nf3"
Enter
Wait+Screen /2\. Nf3 +Nc6/
Sleep 1500ms
Screenshot netgame-host.png
Sleep 200ms
Type "qy"
Wait+Line /^\$ *$/

Hide
Type "kill $! 2>/dev/null; clear; peer.sh 'host --mode blitz --color white' 0:d4 2:c4 2>/dev/null & until tchess ls --json | grep -q Grace; do sleep 0.3; done; clear"
Enter
Sleep 3s
Show
Type "tchess join 127.0.0.1"
Enter
Wait+Screen /1\. d4/
Sleep 700ms
Type "d5"
Enter
Wait+Screen /2\. c4/
Sleep 1500ms
Screenshot netgame-joined.png
Sleep 200ms
Type "qy"
Wait+Line /^\$ *$/
Hide
Type "kill $! 2>/dev/null; clear"
Enter
Sleep 300ms
