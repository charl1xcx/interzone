package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
)

// Simple mode is for people who just want the server to keep working: no
// menu, one plain sentence on how the server is, and a few big tiles.
// ctrl+g switches between it and the full (advanced) interface.

func modeFile() string { return filepath.Join(config.Dir(), "mode") }

func loadSimple() bool {
	b, _ := os.ReadFile(modeFile())
	return strings.TrimSpace(string(b)) == "simple"
}

// toggleMode switches modes, remembers the choice, and leads to the
// mode's own start: Home in Simple, Manage (or setup) in Advanced.
func (a *App) toggleMode() tea.Cmd {
	a.simple = !a.simple
	a.menuOpen, a.sideFocus, a.sheetOpen = false, false, false
	if a.simple {
		_ = os.MkdirAll(config.Dir(), 0o700)
		_ = os.WriteFile(modeFile(), []byte("simple\n"), 0o600)
		a.status = sMuted.Render("simple mode: ") + sTitle.Render("ctrl+g shows everything")
		return a.jump(a.index("Home"))
	}
	_ = os.Remove(modeFile())
	a.status = sMuted.Render("advanced mode: ") + sTitle.Render("ctrl+g goes back to simple")
	for _, t := range homeTiles {
		if t.open == a.cur().name() && t.full != t.open {
			return a.jump(a.index(t.full)) // its full version
		}
	}
	if a.cur().name() != "Home" {
		return nil
	}
	if a.cfg.Installed() || a.cfg.APIOnly {
		return a.jump(a.index("Manage"))
	}
	return a.jump(0)
}

// healthSentence says in plain words how the server is.
func (a *App) healthSentence() string {
	h := a.health
	switch {
	case !a.cfg.Installed() && !a.cfg.APIOnly:
		return "You don't have a server yet."
	case h == nil:
		return "Checking on " + a.cfg.Domain + "…"
	case !h.Up:
		return sBad.Render(a.cfg.Domain + " isn't answering right now.")
	}
	days := int(h.CertLeft.Hours() / 24)
	switch {
	case h.CertLeft != 0 && days < 0:
		return sBad.Render(a.cfg.Domain + " is up, but its security certificate has run out.")
	case h.CertLeft != 0 && days < 7:
		return sWarn.Render(fmt.Sprintf("%s is up, but its security certificate runs out in %d days.", a.cfg.Domain, days))
	}
	return sGood.Render("✓ ") + a.cfg.Domain + " is running fine."
}

// homeTile opens open; full is the Advanced screen it stands for, and
// the tile is left out where Manage leaves that out.
type homeTile struct{ key, icon, label, about, open, full string }

var homeTiles = []homeTile{
	{"p", "@", "People", "Add someone, give someone a new password, or remove someone.", "People", "Users"},
	{"r", "#", "Rooms", "See the rooms, and stop or delete one that causes trouble.", "RoomsSimple", "Rooms"},
	{"u", "↻", "Updates", "See whether there's a new version, and install it.", "UpdatesSimple", "Updates"},
	{"b", "◷", "Backups", "Keep copies of everything, on a schedule.", "BackupsSimple", "Backups"},
	{"h", "♥", "Health", "Check that other servers and apps can reach yours.", "HealthSimple", "Outside"},
	{"?", "?", "Help", "Every key, and how to see all the options.", "", ""},
}

var setupTile = homeTile{"s", "+", "Set up a server", "Answer a few questions, and interzone installs it for you.", "Welcome", ""}

// homeScreen is Simple mode's start: the tiles.
type homeScreen struct {
	cfg   *config.Config
	sel   int
	lastW int // the width last drawn, for moving up and down a row
}

func newHomeScreen() *homeScreen { return &homeScreen{} }

func (s *homeScreen) name() string  { return "Home" }
func (s *homeScreen) title() string { return "" } // the frame puts the health sentence here
func (s *homeScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.sel = min(s.sel, len(s.tiles())-1)
	return nil
}
func (s *homeScreen) leave(*config.Config) {}
func (s *homeScreen) typing() bool         { return false }
func (s *homeScreen) keys() [][2]string {
	return [][2]string{{"↑↓←→", "choose"}, {"enter", "open"}, {"ctrl+g", "show everything"}}
}

func (s *homeScreen) tiles() []homeTile {
	if s.cfg == nil || !s.cfg.Installed() && !s.cfg.APIOnly {
		return []homeTile{setupTile, homeTiles[len(homeTiles)-1]}
	}
	var out []homeTile
	for _, t := range homeTiles {
		if t.full == "" || !manageHidden(s.cfg, t.full) {
			out = append(out, t)
		}
	}
	return out
}

func (s *homeScreen) open(t homeTile) tea.Cmd {
	if t.open == "" { // Help: the keys sheet
		return func() tea.Msg { return tea.KeyPressMsg{Code: '?', Text: "?"} }
	}
	return func() tea.Msg { return gotoMsg(t.open) }
}

// cols is how many tiles fit side by side in w columns.
func homeCols(w int) int {
	switch {
	case w >= 90:
		return 3
	case w >= 56:
		return 2
	}
	return 1
}

func (s *homeScreen) update(msg tea.Msg) tea.Cmd {
	m, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	ts, cols := s.tiles(), homeCols(s.lastW)
	switch k := m.String(); k {
	case "left": // h opens Health, so there's no vim left here
		s.sel = max(0, s.sel-1)
	case "right":
		s.sel = min(len(ts)-1, s.sel+1)
	case "up", "k":
		s.sel = max(0, s.sel-cols)
	case "down", "j", "tab":
		s.sel = min(len(ts)-1, s.sel+cols)
	case "enter", "space":
		return s.open(ts[s.sel])
	default:
		for _, t := range ts {
			if t.key == k && t.key != "?" {
				return s.open(t)
			}
		}
	}
	return nil
}

func (s *homeScreen) click(id string) (tea.Cmd, bool) {
	n, ok := strings.CutPrefix(id, "home:")
	if !ok {
		return nil, false
	}
	i, err := strconv.Atoi(n)
	if ts := s.tiles(); err == nil && i < len(ts) {
		s.sel = i
		return s.open(ts[i]), true
	}
	return nil, true
}

func (s *homeScreen) view(w, h int) string {
	s.lastW = w
	ts, cols := s.tiles(), homeCols(w)
	tw := (w - (cols-1)*2) / cols // two columns between tiles
	var rows []string
	for r := 0; r*cols < len(ts); r++ {
		var row []string
		for i := r * cols; i < min(len(ts), (r+1)*cols); i++ {
			t, box := ts[i], sPanel
			if i == s.sel {
				box = sPanelFocus
			}
			head := sAccent.Render(t.icon) + "  " + sTitle.Render(t.label)
			if key := t.key; key != "" {
				head += strings.Repeat(" ", max(1, tw-6-lipgloss.Width(head)-lipgloss.Width(key))) + sFaint.Render(key)
			}
			body := head + "\n\n" + sMuted.Width(tw-4).Render(t.about)
			cell := box.Padding(0, 1).Width(tw).Height(6).Render(body)
			if i > r*cols {
				cell = lipgloss.NewStyle().PaddingLeft(2).Render(cell)
			}
			row = append(row, mark("home:"+strconv.Itoa(i), cell))
		}
		rows = append(rows, lipgloss.JoinHorizontal(lipgloss.Top, row...))
	}
	// Taller than the screen (one column, a short terminal): start at the
	// chosen tile's row, as far down as it takes to show it.
	lines := strings.Split(strings.Join(rows, "\n"), "\n")
	if len(lines) > h {
		rowH := len(lines) / len(rows)
		top := max(0, min((s.sel/cols+1)*rowH-h, len(lines)-h))
		lines = lines[top : top+h]
	}
	return strings.Join(lines, "\n")
}
