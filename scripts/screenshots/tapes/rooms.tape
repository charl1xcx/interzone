# rooms.tape: the rooms drawn every way, g to the next. Recorded by scripts/screenshots/shots.sh gifs, on the layout
# tests' sample data (internal/ui/demorun_test.go): nothing reaches a server.
Output rooms.gif
Require vhs
Set Shell bash
Set FontSize 15
Set Width 1300
Set Height 760
Set Padding 14
Set Framerate 20
Set TypingSpeed 0
Set Theme { "name": "interzone", "background": "#15131e", "foreground": "#dcd8eb", "cursor": "#9d7cfc", "selection": "#2a2640", "black": "#15131e", "brightBlack": "#5c5770", "red": "#ff6b81", "brightRed": "#ff6b81", "green": "#3ee8a8", "brightGreen": "#3ee8a8", "yellow": "#fac165", "brightYellow": "#fac165", "blue": "#9d7cfc", "brightBlue": "#9d7cfc", "magenta": "#dc7aca", "brightMagenta": "#dc7aca", "cyan": "#7cd8fc", "brightCyan": "#7cd8fc", "white": "#dcd8eb", "brightWhite": "#ffffff" }

Hide
Type "clear; sleep 0.6; INTERZONE_DEMO=rooms $IZ_DEMO -test.run '^TestDemoRun$' 2>/dev/null" Enter
Wait+Screen@20s /interzone/
Ctrl+R
Show
Sleep 1.5s
Type "g"
Sleep 1.8s
Type "g"
Sleep 1.8s
Type "g"
Sleep 1.8s
Type "g"
Sleep 1.8s
Type "g"
Sleep 1.8s
Type "g"
Sleep 1.8s
Type "g"
Sleep 1.8s
Hide
Ctrl+C
