# title.tape: Welcome's title alone: the burst of cards, then its glitches. Recorded by scripts/screenshots/shots.sh gifs, on the layout
# tests' sample data (internal/ui/demorun_test.go): nothing reaches a server.
Output title.gif
Require vhs
Set Shell bash
Set FontSize 15
Set Width 760
Set Height 250
Set Padding 14
Set Framerate 12
Set PlaybackSpeed 2
Set TypingSpeed 0
Set Theme { "name": "interzone", "background": "#15131e", "foreground": "#dcd8eb", "cursor": "#9d7cfc", "selection": "#2a2640", "black": "#15131e", "brightBlack": "#5c5770", "red": "#ff6b81", "brightRed": "#ff6b81", "green": "#3ee8a8", "brightGreen": "#3ee8a8", "yellow": "#fac165", "brightYellow": "#fac165", "blue": "#9d7cfc", "brightBlue": "#9d7cfc", "magenta": "#dc7aca", "brightMagenta": "#dc7aca", "cyan": "#7cd8fc", "brightCyan": "#7cd8fc", "white": "#dcd8eb", "brightWhite": "#ffffff" }

Hide
Type "clear; sleep 0.6; INTERZONE_DEMO_SLOW=2 INTERZONE_DEMO=title $IZ_DEMO -test.run '^TestDemoRun$' 2>/dev/null" Enter
Wait+Screen@20s /Your own/
Ctrl+R
Show
Sleep 16s
Hide
Ctrl+C
