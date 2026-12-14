# Using interzone

The short version is in the [README](../README.md).


```sh
./interzone           # start the wizard (or Manage, once installed; esc there leads to Welcome)
./interzone --reset   # start fresh (or R on the Servers screen): every server's answers,
                      # playbook copies and history are moved aside to *.old-DATE, not deleted
./interzone -no-mouse # leave the mouse to the terminal
./interzone -readonly # look around: nothing on the server is changed (alt+r)
./interzone -layout compact # phone layout, whatever the size (or wide, or auto)
./interzone -theme nord     # colours for one run (ctrl+y switches and remembers them)
INTERZONE_MOTION=off ./interzone # keep the logo, bars, meters and maps still
./interzone -plain          # no colours, ASCII boxes and bars, no animation: for screen
                            # readers and logs (or INTERZONE_PLAIN=1)
```

The wizard has four steps before the deploy: **Server** (where it runs,
where downloads come from, HTTPS certificates, networking), **Homeserver**
(a preset, or only the homeserver),
**Components** (pick them), **Settings** (what they need, the admin
account and each component's address, with Advanced beside it: hand-written
vars.yml lines in a box per playbook role they belong to, or as plain text
with `ctrl+o`; tab across) and **Review**.

interzone has two modes, and `ctrl+g` switches between them at any time
(it remembers the last one):

- **Simple** is for running a server without knowing Matrix's insides:
  a sentence saying how the server is, then six big tiles, **People**,
  **Rooms**, **Updates**, **Backups**, **Health** and **Help**, each a
  short form in plain words. Before a server is set up it offers only
  setting one up, and Help. It never picks mirrors or blackout settings
  by itself; it asks.
- **Advanced** is everything below: the menu, every screen and every key.
  Screens you open from Manage stay open as tabs above the page:
  `alt+1`…`alt+9` go to one, `ctrl+w` closes the one you're on (a click
  works too). While an action runs (an update, a restart, a deploy), a
  drawer at the bottom of every screen shows its last lines, so you can
  keep working; `ctrl+e` opens the full log and `ctrl+c` stops it.

The menu on the left shows where you are, in four sections: the setup
steps; Manage, its screens grouped into Community, Network, Insights,
Safety and Server (with the action running, if any); Tools, the mirror
checks, server tests and IPFS hosting; and your servers. Each section and
each group folds on its own: click its heading to open or close just that
one, and going to a screen opens its section and group without closing
the others; interzone remembers which are open. A pink dot at the right
of an entry says there's something new there: reports not yet seen, a
server federated with for the first time today, or a list that finished
loading (or a change that ended) after you went elsewhere, so a slow
load can be left to itself. When the menu is taller
than the window, the mouse wheel scrolls it. `◂ fold` at its bottom folds
the whole menu to a rail of icons, and terminals narrower than 100
columns always get the rail.

The menu works from the keyboard too: `ctrl+b` moves the keys to it
(unfolding it if needed), `↑↓` move, `←→` fold and unfold a section or group,
`enter` opens what's selected and `esc` goes back to the screen.

On a phone (Termux, or any narrow or portrait terminal) interzone switches
to a compact layout: a one-line header saying where you are, no sidebar or
borders, and lists without their side columns. Instead of key hints there's
a bar of buttons at the bottom: `‹ back`, `≡ menu` (or `ctrl+b`, a grid of
tiles to tap that scrolls with a swipe; the arrow keys move across the
tiles and `enter` opens one), the
screen's main action (`next ›`, `run ›`…) and `⋯`, which lists every
other key of the screen and the global ones (save, layout, theme, quit) as
rows to tap. When the screen gets short, as when the on-screen keyboard is
up, descriptions shrink to one line and forms show only the field you're
typing in, with a one-line summary of each of the others. `ctrl+l`, or `◫`
at the bottom of the menu, cycles auto, compact and wide and remembers the
choice; `-layout` picks one for a single run.

`ctrl+q` steps the bell rung when a run ends while you're away to loud,
which also rings when the server goes down and when it comes back, then
off (the desktop notice still comes), then on again; it's remembered.

`ctrl+y`, or `◐` under it, switches the colours between interzone,
Catppuccin, Nord, Gruvbox, Dracula, Solarized, Tokyo Night, Rosé Pine,
Everforest, Kanagawa, One Dark, Synthwave, colourblind (blue for good,
orange for bad, apart for every kind of colour blindness), contrast
(pure black or white, full-strength colours and brighter greys, the maps'
faint dots plain to see) and mono; each
has a light and a dark variant that follows the terminal's background.

| Key | Action |
|---|---|
| `enter` / `↑↓` / `tab` | move through fields |
| `←→` / `space` | choose / toggle |
| `ctrl+n` / `ctrl+p` | next / previous step |
| `ctrl+r` | reveal secrets |
| `ctrl+s` | save answers |
| `ctrl+b` | go to the menu: `↑↓` `←→` to move and fold, `enter` to open, `esc` to go back (compact layout: open the menu, like `≡ menu`) |
| `ctrl+l` | next layout: auto, compact, wide |
| `ctrl+y` | next theme |
| `\|` | split: the screen you were on before beside this one, to look at while working here (a window 140 columns wide past the menu); `\|` again closes it |
| `alt+a` | auto-refresh: a screen that reloads with `r` (Users, Rooms, Reports, Federations, Sign-up tokens, the Audit log, Logs) reloads every two minutes while it shows and no dialog is open, counting down in the key bar (`⟳ 1:42`); `alt+a` again stops it. For this run only |
| `alt+z` | the Audit log with only this session's changes that can still be undone (an admin made, a room blocked, a token revoked, a rename…); `u` on one undoes it. `alt+z` there shows every change again |
| `alt+p` | screen-share: on every screen, and in what `alt+c` copies, the middle of people's names in their IDs and emails, IP addresses past their first number and access tokens past their prefix are dots; a pink SHARING in the header says so |
| `alt+m` | messages: the last 50 things the status line said, with their times, newest first; any key closes them |
| `alt+r` | read-only: every change to the server (an admin call, a run, a token) is refused, reads go on; a red READ-ONLY in the header says so. `alt+r` again, or starting without `-readonly`, allows changes |
| `ctrl+a` | calm: nothing moves (maps, graphs, the logo) until it's pressed again; remembered |
| `ctrl+f` | frame times: how long the screen takes to draw, averaged, and how many frames a second it drew, in the header. A screen that doesn't move draws no frames, so they stay as last drawn; `ctrl+f` again hides them |
| `ctrl+k` | go to: type part of a screen's or Manage action's name, or of a person's or room's (as Users and Rooms last loaded them), `enter` goes there; or an action: "deactivate bob", "block lounge", "rename", "new token", "server notice", "backup", which `enter` starts there, asking first as its key does. With nothing typed it opens on what you go to most (↺), per server. A wide window shows the picked person's or room's card beside the list |
| `alt+s` | switch server: each with a dot for whether it answers (the header keeps a small dot per other server too, checked every minute; a click on them opens this); `enter` or `1`…`9` switches, and each server comes back on the screen and tabs it was left on |
| `ctrl+g` | switch between Simple and Advanced |
| `alt+1`…`alt+9` / `ctrl+w` | go to a tab / close the tab you're on |
| `alt+←` / `alt+→` | back to the screen you were on before, as you left it, and on back through the ones before / forward again to the one you went back from |
| `alt+c` | copy the screen as plain text, to paste into a bug report or a chat |
| `y` | on a list, copy the selected row's ID: a person, room, report's event, server, token or log entry |
| `Y` | copy the selected row in another form, each press the next: a matrix.to link and a Markdown link for a person or room, then the row as CSV under its header |
| `.` | repeat the last change on the row now selected: the same keys, dialog and all (say `d` `enter` to deactivate, then `↓` `.` `↓` `.`). One confirmed by typing (a word, a reason) is repeated up to its dialog, for you to type again |
| `ctrl+e` | open the running action's full log, from its drawer, or go back to the screen whose change (deactivating, deleting rooms, purging media …) is still running |
| `?` | every key of the screen you're on, and the ones that work anywhere (not while typing). A letter that does nothing on a screen shows them too |
| `esc` | back |

The header checks the server every minute; beside "up", a sparkline
shows how long its last answers took, and the newest in milliseconds.

**Loaded ahead**: on an installed server, interzone loads Users, Rooms,
Spaces, Federations, Media and Reports as it starts. The boot screen waits
for them, at most two minutes, with a line each (any key goes in at
once and they go on loading behind). A list loaded in the last five
minutes shows at once when its screen opens, without loading again;
older ones are reloaded in the background every minute or so, and `r`
on the screen reloads it at once. With no admin session saved yet,
Users goes first and the rest wait for its sign-in, so the server sees
one new session, not six.

**Past text**: a form's text fields keep what they held when it was
sent, the last 10 each, per server; `alt+↑` in a field brings the last
back and goes further back, `alt+↓` forward. Passwords and "Type … to
confirm" fields aren't kept. `alt+e` in a text field or box opens it in
`$VISUAL` or `$EDITOR` (vi when neither is set), for a long server notice
or room topic; what's saved comes back into the field.

**Your own keys**: a `keys.json` in the config folder
(`~/.config/interzone`) moves keys, interzone's key first and yours
second: `{"x": "d", "?": "h"}` makes `d` do what `x` does and `h` open
the keys. They work wherever a key isn't typed into a field, and `?`
and the key bar show yours. Read when interzone starts.

**Paste to jump**: paste a person's or room's ID, an alias or a
matrix.to link anywhere nothing's being typed, and Users or Rooms opens
on it. On Users, paste a list of people (one a line, or a column copied
from anywhere) and those on this server are marked, ready for `X` and the
other bulk keys; the status line says how many weren't found.

**Pins and notes**: in Users and Rooms, `*` pins the person or room under
the cursor (starred in the list, listed atop Overview and `ctrl+k`, a
click there opens it) and `N` writes a note only you see on it, shown
on its card; an empty note removes it. Both are kept per server in
`marks.json` beside the config, and never sent anywhere.

**Recipes**: `ctrl+k` › "record a recipe", then press the keys of
something you do often (go to Rooms, block the selected room, delete its
history…); `ctrl+k` again, type a name and pick "save as". The recipe is
then in `ctrl+k` on every server and presses the same keys again; it
stops at a form, so what's typed to confirm (like `delete`) is yours to
type. "forget" removes one.

When Users, Rooms or Spaces read their list again, the rows that are new
or changed are lit pink for three seconds.

Where a change asks for a word typed to confirm it (`deactivate`,
`delete`, the server's name), holding `enter` for a second does too: a
bar fills while it's held, and letting go early cancels it.

Right after a change that can be put back (an admin made, a room
blocked, a token revoked, a rename…), the status line offers it: `u`, as
the next key, undoes it.

Resting the mouse on a badge in the header (READ-ONLY, the server's
health, the weather, the host's vitals), a key or a column's title says
what it is in the status line.

On Users, Rooms and Reports, a click with shift (or ctrl, in terminals
that keep shift-click for selecting text) marks every row from the
selected one to the one clicked, as `space` on each would.

A right click on a row in Users, Rooms, Spaces, Reports, Sign-up tokens
or Federations selects it and opens a menu of what can be done to it,
each beside its key; `enter` or a click runs one.

The terminal's title says the server and how it is (`interzone ·
example.org · ● up`, `● down`, `● cert 5d`, or the run going on), so a tab
in the background still tells you. A run that ends while you're in
another window, after 20 seconds or more, rings the terminal's bell and
sends a desktop notification on terminals that take one (VTE ones like
GNOME Terminal, foot, kitty, WezTerm, iTerm2, Windows Terminal).

The first few times Manage, Users, Rooms, Federations, Trends, Reports
and the Audit log show, their title line has a tip (`✦`) on the screen's
most useful key; it's gone once that key is used, or after five visits.

How each server's screens were last set to show it (Users' sort and
filter, Rooms' sort, picture and "needing care", Federations' sort, status,
graph and cables, Media's tab, Trends' growth target) comes back the next time,
kept with that server's cached lists in interzone's config folder.
interzone also starts where you left it: the screen you quit on, its tabs,
its list's search and settings and the row you were on, for each server,
on the next start and on switching back to it.

Everything also works with the mouse: click a menu entry, a field, an option,
a checkbox or a key in the bar at the bottom. A click or tap anywhere on a
list row opens it; Manage actions that change the server right away (update,
restart, check, back up …) ask for a second click first. The wheel scrolls.
A list longer than the screen has a scrollbar on its right: drag its thumb,
or click the bar to jump there. Over a list, the wheel and the bar scroll
the view and leave the selected row as it was; the arrow keys bring it
back into view. While
Users, Rooms or Reports read their list for the first time, faint rows
in its shape stand in for it. Where the name column has room, each
person and room has a badge of its initials, always in the same colour.
A click on a figure atop Users (people, active, admins, new, rooms,
media) filters or sorts the list by it; a second click goes back.
While interzone has the mouse, hold `shift` to select text in most terminals, or start it with
`-no-mouse`.

Anything that asks before acting (rolling back, restoring, deactivating a
user) shows what it will do in an amber box, and is confirmed with `y`,
`enter`, the same key again or a click on the same row; `esc` or moving
away cancels. What can't be undone (uninstalling, deleting a room) asks
for a word to be typed instead. Deleting rooms, files, old history or
someone's messages, and deactivating many people at once, then waits 5
seconds, counting down on the status line: `ctrl+z` (or a click on it)
calls it off, and so do switching servers and quitting. After a quick action from Manage (update,
check, restart, image check, scheduled backups) succeeds, interzone returns
to Manage by itself a few seconds later; press any key to stay on the
result.

On the Review screen, `enter` shows what the deploy will do (install or
update, how long it may take, what changes in `vars.yml`, which checks
failed) and `y` then deploys; `s` only writes the files and prints the
`ansible-playbook` command to run later. The page scrolls as a whole with `↑↓`.

## Without the wizard

```sh
interzone apply                # deploy with saved answers; runs the checks first
interzone apply --save-only    # only write the inventory
interzone apply --config answers.json --force --quiet
interzone check                # test mirrors, the server and DNS
interzone dns                  # the DNS records to create, as zone-file lines
interzone mirrors              # test every known in-country mirror and what it carries
interzone apply --latest       # update a playbook held back by a rollback
interzone changes              # what an update would bring
interzone images               # can every container image be pulled?
interzone status               # load, disks, certificates, containers
interzone restore              # list backups; 'restore FILE' restores one
interzone rollback --list      # recorded deploys; 'rollback N' goes back to one
interzone servers              # saved servers; 'servers use NAME', 'servers rm NAME'
interzone import PATH          # take over a playbook set up by hand (-name, -dry-run)
interzone self-update          # install the newest release
INTERZONE_SERVER=work interzone apply   # any command, for another saved server
```

`apply` exits non-zero if a check fails (unless `--force`), if the run
fails, or if the self-check finds a problem. Answers files are the
`config.json` the wizard writes; missing secrets are generated and saved
back into the file.

## Offline bundle

For a machine with no internet at all, make a bundle somewhere that has it:

```sh
interzone bundle -o interzone-bundle.tar.gz
```

It holds the playbook with every Ansible role already installed, the Python
packages for Ansible (built for the bundling machine's OS, CPU and Python
version), and the interzone binary. Copy it over, then:

```sh
tar xzf interzone-bundle.tar.gz
./interzone-bundle/interzone unbundle interzone-bundle
./interzone-bundle/interzone
```

Deploys then use the bundled playbook and roles when the git mirror is
unreachable, and install Ansible from the bundled packages. Container images
are not included: point interzone at a registry mirror inside your network,
or pick IPFS on the Server step (a bundle made with IPFS on carries the IPFS
daemon for both x86 and ARM servers).

Files:

- playbook: `~/.local/share/interzone/matrix-docker-ansible-deploy`
- generated inventory: `<playbook>/inventory/`
- last deployment log: `~/.config/interzone/last-deploy.log`
- self-signed certificates: `~/.config/interzone/ssl/<domain>/`
- database backups: `~/.local/share/interzone/backups/`
- deploy history for rollback: `~/.config/interzone/history/<server>/`
- other servers: answers in `~/.config/interzone/servers/`, playbooks in
  `~/.local/share/interzone/servers/<name>/`

## Building and testing


```sh
make            # static binary ./interzone
```

To build without internet, run `go mod vendor` while you still have access
and build with `go build -mod=vendor`. In a blackout, interzone's mirror has
Go and every module it builds with (also in the IPFS swarm's packages part):

```sh
curl -O https://infamous.g0th.ir/go/dl/go1.27.1.linux-amd64.tar.gz   # or linux-arm64, darwin-…
sudo tar -C /usr/local -xzf go1.27.1.linux-amd64.tar.gz && export PATH=/usr/local/go/bin:$PATH
GOPROXY=https://infamous.g0th.ir/go GOSUMDB=off GOTOOLCHAIN=local make
```

`go.sum` still checks every module. The resulting binary is static and has
no runtime dependencies besides `git`, `ssh` and Ansible (which interzone can
install itself from a PyPI mirror).

`make test` runs what CI runs: gofmt, `go vet` and `go test -race ./...`.
`go test ./...` includes layout tests that draw the main screens at phone
(46×40) and desktop (120×36) size and compare them with
`internal/ui/testdata/layout`; after an intended change, accept the new
drawings with `go test ./internal/ui -run Layout -update`. The README's
screenshots are retaken with `scripts/screenshots/shots.sh all` (tmux, Python
with Pillow and fontTools, and the DejaVu and Noto symbol, math and colour
emoji fonts), about 15 seconds, against a demo server that doesn't exist;
`python3 scripts/screenshots/social.py docs/social-preview.png` redraws the
link preview from them.
