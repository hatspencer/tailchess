# The start position at each square size that the game can choose, as still frames.
#   sizes-8.png   squares of 8 rows, in a frame of 160 by 70 cells
#   sizes-6.png   squares of 6 rows, 130 by 56
#   sizes-5.png   squares of 5 rows, 120 by 48
#   sizes-4.png   squares of 4 rows, 120 by 40
#   sizes-3.png   squares of 3 rows, 100 by 30
#   sizes-2.png   squares of 2 rows with chess symbols, 80 by 24
#   sizes-1.png   squares of 1 row with chess symbols, 40 by 12
# Window: 160 by 72 cells. At FontSize 12, one cell is approximately 7 by 16 pixels.
Output sizes.gif
Set Shell bash
Set FontSize 12
Set Columns 160
Set Rows 72
Set Padding 10

Hide
Type "PS1='$ '; shot() { clear; tchess frame start --width $1 --height $2; }"
Enter
Sleep 300ms
Show

Type "shot 160 70"
Enter
Sleep 1s
Screenshot sizes-8.png
Sleep 200ms
Type "shot 130 56"
Enter
Sleep 1s
Screenshot sizes-6.png
Sleep 200ms
Type "shot 120 48"
Enter
Sleep 1s
Screenshot sizes-5.png
Sleep 200ms
Type "shot 120 40"
Enter
Sleep 1s
Screenshot sizes-4.png
Sleep 200ms
Type "shot 100 30"
Enter
Sleep 1s
Screenshot sizes-3.png
Sleep 200ms
Type "shot 80 24"
Enter
Sleep 1s
Screenshot sizes-2.png
Sleep 200ms
Type "shot 40 12"
Enter
Sleep 1s
Screenshot sizes-1.png
Sleep 200ms
