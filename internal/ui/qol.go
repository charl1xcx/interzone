package ui

import (
	"encoding/csv"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Small things that save time, anywhere ──────────────────────────
//
// alt+→ goes forward again after alt+←; alt+c copies the screen as text;
// y copies the selected row's ID on a list; the terminal's title says the
// server and how it is; a run that ends while the terminal is in the
// background rings and notifies.

// idCopier is a list whose selected row has an ID worth copying.
type idCopier interface{ selectedID() string }

func (s *usersScreen) selectedID() string {
	if r, ok := s.current(); ok && r.u != nil {
		return r.u.ID
	}
	return ""
}

func (s *usersScreen) pictureOf() (string, deploy.AdminLogin) {
	if r, ok := s.current(); ok && r.u != nil && r.u.Avatar {
		return r.u.ID, s.login
	}
	return "", s.login
}

func (s *roomsScreen) pictureOf() (string, deploy.AdminLogin) { return s.selectedID(), s.login() }

// ahead is the next row with a card the way the cursor moves (dir 1 or
// -1), whose card is read while the selected one's shows.
func (s *usersScreen) ahead(dir int) string {
	rows := s.rows()
	for i := s.cursor + dir; i >= 0 && i < len(rows); i += dir {
		if rows[i].u != nil {
			return rows[i].u.ID
		}
	}
	return ""
}

func (s *roomsScreen) ahead(dir int) string {
	if i := s.cursor + dir; i >= 0 && i < len(s.list) {
		return s.list[i].ID
	}
	return ""
}

// noteHeading keeps which way the cursor last moved, for ahead.
func (a *App) noteHeading(msg tea.Msg) {
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		switch m.String() {
		case "down", "j", "pgdown", "ctrl+d", "home":
			a.heading = 1
		case "up", "k", "pgup", "ctrl+u", "end":
			a.heading = -1
		}
	case tea.MouseWheelMsg:
		a.heading = map[bool]int{true: 1, false: -1}[m.Button == tea.MouseWheelDown]
	}
}

func (s *roomsScreen) selectedID() string {
	if r, ok := s.current(); ok {
		return r.ID
	}
	return ""
}

func (s *reportsScreen) selectedID() string {
	if r, ok := s.current(); ok {
		return r.Event
	}
	return ""
}

func (s *fedScreen) selectedID() string {
	if r, ok := s.current(); ok {
		return r.Name
	}
	return ""
}

func (s *mediaScreen) selectedID() string {
	if rows := s.rows(); s.cursor >= 0 && s.cursor < len(rows) {
		return rows[s.cursor].Name
	}
	return ""
}

func (s *tokensScreen) selectedID() string {
	if t, ok := s.current(); ok {
		return t.Token
	}
	return ""
}

func (s *auditScreen) selectedID() string {
	if s.cursor < len(s.entries) {
		return s.entries[s.cursor].What
	}
	return ""
}

func (s *logsScreen) selectedID() string {
	if s.cursor >= len(s.entries) {
		return ""
	}
	e := s.entries[s.cursor]
	line := e.Msg
	for _, a := range e.Attrs {
		line += " " + a[0] + "=" + a[1]
	}
	return line
}

// copyID is y on a list: the selected row's ID to the clipboard.
func (a *App) copyID() (tea.Cmd, bool) {
	c, ok := a.cur().(idCopier)
	if !ok || a.cur().typing() || handlesEsc(a.cur()) {
		return nil, false
	}
	id := c.selectedID()
	if id == "" {
		return nil, true
	}
	a.status = sGood.Render("✓ copied ") + sMuted.Render(truncate(id, 60))
	return tea.SetClipboard(id), true
}

func handlesEsc(s screen) bool {
	e, ok := s.(escHandler)
	return ok && e.handlesEsc()
}

// copyScreen is alt+c: what's on screen, as plain text, to the clipboard.
func (a *App) copyScreen() tea.Cmd {
	lines := strings.Split(ansi.Strip(a.frame()), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " ")
	}
	a.status = sGood.Render("✓ the screen copied as text")
	return tea.SetClipboard(strings.TrimRight(strings.Join(lines, "\n"), "\n"))
}

// forward is alt+→: the screen alt+← went back from.
func (a *App) forward() tea.Cmd {
	for len(a.ahead) > 0 {
		n := a.ahead[len(a.ahead)-1]
		a.ahead = a.ahead[:len(a.ahead)-1]
		if n == a.step {
			continue
		}
		a.forwarding = true
		defer func() { a.forwarding = false }()
		return a.jump(n)
	}
	a.status = sMuted.Render("nothing to go forward to")
	return nil
}

// windowTitle is the terminal's title: the server, and how it is.
func (a *App) windowTitle() string {
	t := "interzone"
	if a.cfg.Domain != "" {
		t += " · " + a.cfg.Domain
	}
	switch h := a.health; {
	case a.deployer().running:
		t += " · " + strings.TrimSuffix(actionTitles[a.deployer().opts.Action][0], "…") + "…"
	case h == nil:
	case !h.Up && !snoozed("down", h.Err):
		t += " · ● down"
	case h.CertLeft != 0 && h.CertLeft < 21*24*time.Hour && !snoozed("cert", certState(h.CertLeft)):
		t += fmt.Sprintf(" · ● cert %dd", int(h.CertLeft.Hours()/24))
	default:
		t += " · ● up"
	}
	return t
}

// runEnded rings and notifies when a run ends while the terminal isn't
// looked at, after a while: nobody waits at a screen for an update.
func (a *App) runEnded() tea.Cmd {
	d := a.deployer()
	running := d.running
	was := a.wasRunning
	a.wasRunning = running
	if was && !running && d.opts.Action == deploy.ActionInstall && d.err == nil && d.fails == 0 {
		if line := deployCheer(); line != "" {
			a.status = line
		}
	}
	if !was || running || !a.away || time.Since(d.started) < 20*time.Second {
		return nil
	}
	title := actionTitles[d.opts.Action][1]
	if d.err != nil || d.fails > 0 {
		title = actionTitles[d.opts.Action][2]
	}
	text := "interzone: " + title + " · " + a.cfg.Domain
	slog.Info("told the desktop", "what", text)
	// The bell, then OSC 777 (VTE, foot, kitty, WezTerm) and OSC 9 (iTerm2, Windows Terminal).
	text = strings.NewReplacer("\x1b", "", "\a", "", ";", ",").Replace(text)
	bell := "\a"
	if !bellOn() {
		bell = ""
	}
	return tea.Raw(bell + "\x1b]777;notify;interzone;" + text + "\x1b\\\x1b]9;" + text + "\x1b\\")
}

// quietFile, there, silences the bell; the desktop is still told.
func quietFile() string { return filepath.Join(config.Dir(), "quiet") }

func bellOn() bool { _, err := os.Stat(quietFile()); return err != nil }

// loudFile, there, rings the bell also when the server goes down or
// comes back.
func loudFile() string { return filepath.Join(config.Dir(), "loud") }

func bellLoud() bool { _, err := os.Stat(loudFile()); return err == nil && bellOn() }

// bellName is the bell's setting in a word.
func bellName() string {
	switch {
	case bellLoud():
		return "loud"
	case bellOn():
		return "on"
	}
	return "off"
}

// toggleBell is ctrl+q: the bell on (deploys done while away), loud (the
// server going down and coming back too), off, on again.
func toggleBell() string {
	_ = os.MkdirAll(config.Dir(), 0o700)
	switch bellName() {
	case "on":
		_ = os.WriteFile(loudFile(), nil, 0o600)
		return "bell: loud, also when the server goes down or comes back"
	case "loud":
		_ = os.Remove(loudFile())
		_ = os.WriteFile(quietFile(), nil, 0o600)
		return "bell: off (the desktop is still told)"
	}
	_ = os.Remove(quietFile())
	return "bell: on"
}

// show opens what a log entry is about.
func (a *App) show(m showMsg) tea.Cmd {
	switch {
	case m.user != "":
		return a.showPerson(m.user)
	case m.room != "":
		return a.showRoom(m.room)
	}
	i := a.index(m.screen)
	if a.screens[i].name() != m.screen {
		a.status = sMuted.Render("no screen called " + m.screen)
		return nil
	}
	if a.isTool(i) {
		return a.sideClick("side:manage:" + m.screen) // as the menu would, so a server not installed stops it
	}
	return a.jump(i)
}

// copyAs is Y on a list: the selected row in another form each press, a
// matrix.to link, a Markdown link, then the row as CSV under its header.
func (a *App) copyAs() (tea.Cmd, bool) {
	c, ok := a.cur().(idCopier)
	if !ok || a.cur().typing() || handlesEsc(a.cur()) {
		return nil, false
	}
	id := c.selectedID()
	if id == "" {
		return nil, true
	}
	type form struct{ name, text string }
	var forms []form
	name, row := id, []string(nil)
	if e, ok := a.cur().(exportable); ok {
		for _, r := range e.exportRows() {
			cells := make([]string, len(r))
			for i := range r {
				cells[i] = strings.TrimSpace(ansi.Strip(r[i]))
			}
			if slices.Contains(cells, id) {
				name, row = cells[0], cells
				break
			}
		}
	}
	if strings.ContainsAny(id[:1], "@!#") {
		link := "https://matrix.to/#/" + id
		forms = append(forms, form{"matrix.to link", link}, form{"Markdown link", "[" + name + "](" + link + ")"})
	}
	if row != nil {
		var b strings.Builder
		w := csv.NewWriter(&b)
		_ = w.Write(titles(a.cur().(exportable).allCols()))
		_ = w.Write(row)
		w.Flush()
		forms = append(forms, form{"CSV row", strings.TrimSpace(b.String())})
	}
	if len(forms) == 0 {
		return a.copyID()
	}
	if a.copyAt.id != id || time.Since(a.copyAt.at) > 10*time.Second {
		a.copyAt.n = 0
	}
	f := forms[a.copyAt.n%len(forms)]
	a.copyAt.id, a.copyAt.n, a.copyAt.at = id, a.copyAt.n+1, time.Now()
	a.status = sGood.Render("✓ copied as "+f.name) + sMuted.Render(" · Y again: "+forms[a.copyAt.n%len(forms)].name)
	return tea.SetClipboard(f.text), true
}
