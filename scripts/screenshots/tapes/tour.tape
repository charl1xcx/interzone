# tour.tape: Welcome's logo, the ctrl+k palette, tabs and Simple mode, on
# shots.sh's demo server (192.0.2.1, never reached). Record with
# scripts/screenshots/shots.sh gifs. Never presses enter on Manage, where
# it runs the action under the cursor.
Output tour.gif
Require vhs
Set Shell bash
Set FontSize 15
Set Width 1300
Set Height 780
Set Padding 16
Set Framerate 20
Set TypingSpeed 90ms
Set Theme { "name": "interzone", "background": "#15131e", "foreground": "#dcd8eb", "cursor": "#9d7cfc", "selection": "#2a2640", "black": "#15131e", "brightBlack": "#5c5770", "red": "#ff6b81", "brightRed": "#ff6b81", "green": "#3ee8a8", "brightGreen": "#3ee8a8", "yellow": "#fac165", "brightYellow": "#fac165", "blue": "#9d7cfc", "brightBlue": "#9d7cfc", "magenta": "#dc7aca", "brightMagenta": "#dc7aca", "cyan": "#7cd8fc", "brightCyan": "#7cd8fc", "white": "#dcd8eb", "brightWhite": "#ffffff" }

Hide
Type "$IZ_REPO/scripts/screenshots/shots.sh demo" Enter
Wait+Screen@60s /Keep it running/
Sleep 1s
Show

Sleep 1.5s
Escape
Wait+Screen /Opt into anything/
Sleep 5s

Ctrl+K
Sleep 0.6s
Type "fine"
Sleep 0.8s
Enter
Wait+Screen /Fine-tune the playbook/
Sleep 1s
Down 4
Sleep 1.5s

Ctrl+K
Sleep 0.6s
Type "servers"
Sleep 0.8s
Enter
Wait+Screen /2 Servers/
Sleep 2s
Ctrl+W
Sleep 2s

Ctrl+G
Wait+Screen /simple mode/
Sleep 3.5s
Ctrl+G
Wait+Screen /advanced mode/
Sleep 2.5s

Hide
Ctrl+C
