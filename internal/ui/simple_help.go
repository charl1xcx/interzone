package ui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
)

// simpleHelp is Simple mode's Help page, rendered as Markdown.
const simpleHelp = `**Getting around**

- The **arrow keys** choose, **enter** opens or picks, and **esc** goes back a step.
- You can also click with the mouse.
- **ctrl+g** shows everything interzone can do, and switches back.
- **ctrl+c** closes interzone. Your server keeps running.

**What the tiles do**

- **People**: add someone, give someone a new password, or remove someone.
- **Rooms**: stop people joining a room that causes trouble, or delete it.
- **Updates**: see whether there's a new version, and install it.
- **Backups**: keep copies of everything, by hand or every day or week.
- **Health**: check that apps and other servers can reach yours.

**When something goes wrong**

Health says what needs a look. If it's not clear what to do, press **ctrl+g**,
then **?** to see every key, or ask whoever set up the server.
`

type simpleHelpScreen struct{ cfg *config.Config }

func (s *simpleHelpScreen) tool()                          {}
func (s *simpleHelpScreen) name() string                   { return "HelpSimple" }
func (s *simpleHelpScreen) title() string                  { return "Help" }
func (s *simpleHelpScreen) enter(c *config.Config) tea.Cmd { s.cfg = c; return nil }
func (s *simpleHelpScreen) leave(*config.Config)           {}
func (s *simpleHelpScreen) update(tea.Msg) tea.Cmd         { return nil }
func (s *simpleHelpScreen) typing() bool                   { return false }
func (s *simpleHelpScreen) keys() [][2]string              { return nil }
func (s *simpleHelpScreen) view(w, h int) string           { return strings.Trim(markdown(simpleHelp, w), "\n") }
