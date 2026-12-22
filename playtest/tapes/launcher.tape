# The splash, then the launcher with its wordmark, then two sub-screens.
#   launcher-splash.png    the splash, while its letters arrive
#   launcher-menu.png      the settled launcher
#   launcher-host.png      "Host a game"
#   launcher-settings.png  "Settings"
# Window: 100 by 34 cells. At FontSize 16, one cell is 10 by 21 pixels.
Output launcher.gif
Set Shell bash
Set FontSize 16
Set Columns 100
Set Rows 34
Set Padding 10

Hide
Type "PS1='$ '; clear"
Enter
Sleep 300ms
Show

Type "tchess"
Enter
Sleep 900ms
Screenshot launcher-splash.png
Sleep 200ms
Wait+Screen /Play the computer/
Sleep 2s
Screenshot launcher-menu.png
Sleep 200ms

Enter
Wait+Screen /Start hosting/
Sleep 500ms
Screenshot launcher-host.png
Sleep 200ms
Escape
Sleep 500ms

Down 3
Enter
Wait+Screen /frame rate/
Sleep 500ms
Screenshot launcher-settings.png
Sleep 200ms
Escape
Sleep 500ms

Type "q"
Wait+Line /^\$ *$/
