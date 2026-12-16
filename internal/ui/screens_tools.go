package ui

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// Screens reached from Manage. Each does one maintenance job; the ones
// that run Ansible hand off to the Deploy screen with run().

func newSpinner() spinner.Model {
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	if plain { // a redraw a second would have screen readers read it again
		sp.Spinner = spinner.Spinner{Frames: []string{"…"}, FPS: time.Hour}
	}
	sp.Style = sAccent
	return sp
}

// spinning advances a spinner while busy.
func spinning(busy bool, sp *spinner.Model, msg tea.Msg) tea.Cmd {
	if !busy {
		return nil
	}
	var cmd tea.Cmd
	*sp, cmd = sp.Update(msg)
	return cmd
}

func cursorKey(k string, cur, n int) int {
	switch k {
	case "up", "k", "shift+tab":
		return max(0, cur-1)
	case "down", "j", "tab":
		return max(0, min(n-1, cur+1))
	case "home", "g":
		return 0
	case "end", "G":
		return max(0, n-1)
	}
	return cur
}

// confirmKey answers a row's confirm prompt: y or enter says yes, and any
// other key cancels it, moving the cursor if it's a move.
func confirmKey(k string, cursor *int, confirm *bool, n int) bool {
	*confirm = false
	if k == "y" || k == "enter" {
		return true
	}
	*cursor = cursorKey(k, *cursor, n)
	return false
}

// listTable is a table of n rows in cols, the cursor's picked, each
// row's id "row:N".
func listTable(cols []col, n int, row func(int) []string, cur, h, w int) string {
	return tableView(fitCols(w-colGap, "", cols...), "", n, row, cur, h, w, func(i int) string { return "row:" + strconv.Itoa(i) })
}

func errorView(err error) string {
	return sBad.Render("✗ "+err.Error()) + "\n\n" + sMuted.Render("Press ") + keyLink("r") + sMuted.Render(" to try again or esc to go back.")
}

// confirmKeys is the last line of a confirmView: the key that does it
// and esc. y and enter do it too, and so does a key that asked, pressed
// again; Review's deploy alone takes y only, its enter having just asked.
func confirmKeys(key, verb string) string {
	return mark("key:"+key, keyChip(key)+sMuted.Render(" "+verb)) + "   " + mark("key:esc", keyChip("esc")+sMuted.Render(" cancel"))
}

func confirmView(w int, lines ...string) string {
	return sPanel.BorderForeground(cAmber).Padding(0, 2).Width(min(w, maxFormWidth)).Render(strings.Join(lines, "\n"))
}

// ── Updates ────────────────────────────────────────────────────────

type changesMsg struct {
	ch  *deploy.Changes
	err error
}

func (changesMsg) owner() string { return "Updates" }

type updatesScreen struct {
	cfg     *config.Config
	loading bool
	ch      *deploy.Changes
	err     error
	spin    spinner.Model
	vp      viewport.Model
}

func newUpdatesScreen() *updatesScreen {
	return &updatesScreen{spin: newSpinner(), vp: viewport.New()}
}

func (s *updatesScreen) tool()        {}
func (s *updatesScreen) name() string { return "Updates" }
func (s *updatesScreen) title() string {
	return "What's new in an update"
}
func (s *updatesScreen) typing() bool { return false }
func (s *updatesScreen) keys() [][2]string {
	if s.loading || s.err != nil {
		return [][2]string{{"r", "check again"}}
	}
	return [][2]string{{"enter", "update now"}, {"d", "dry run"}, {"↑↓", "scroll"}, {"r", "check again"}}
}
func (s *updatesScreen) leave(*config.Config) {}

func (s *updatesScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	return s.check()
}

func (s *updatesScreen) check() tea.Cmd {
	s.loading, s.err, s.ch = true, nil, nil
	cfg := *s.cfg.Clone()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		ch, err := deploy.PreviewUpdate(ctx, &cfg)
		return changesMsg{ch, err}
	})
}

func (s *updatesScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case changesMsg:
		s.loading, s.ch, s.err = false, m.ch, m.err
		s.vp.SetContent(s.content())
		s.vp.GotoTop()
		return nil
	case spinner.TickMsg:
		return spinning(s.loading, &s.spin, m)
	case tea.KeyPressMsg:
		switch m.String() {
		case "r":
			if !s.loading {
				return s.check()
			}
		case "d":
			if !s.loading {
				return run(deploy.Options{Action: deploy.ActionDryRun})
			}
		case "enter":
			if !s.loading {
				s.cfg.PinnedCommit = ""
				_ = s.cfg.Save()
				return run(deploy.Options{Action: deploy.ActionInstall})
			}
		}
	}
	var cmd tea.Cmd
	s.vp, cmd = s.vp.Update(msg)
	return cmd
}

func (s *updatesScreen) content() string {
	ch := s.ch
	if ch == nil {
		return ""
	}
	var lines []string
	if pin := s.cfg.PinnedCommit; pin != "" {
		lines = append(lines, sWarn.Render("! The playbook is held at "+pin[:min(10, len(pin))]+" since a rollback. Updating releases it."), "")
	}
	if ch.From == ch.To {
		lines = append(lines, sGood.Render("✓ The playbook is up to date ")+sFaint.Render("("+ch.From[:10]+")"),
			"", sMuted.Render("Press enter to re-run the install anyway, e.g. to apply changed settings."))
		return strings.Join(lines, "\n")
	}
	lines = append(lines, sTitle.Render(fmt.Sprintf("%d new playbook commit(s)", ch.Total))+
		sFaint.Render(fmt.Sprintf("  %s → %s", ch.From[:10], ch.To[:10])), "")
	if len(ch.Notices) > 0 {
		lines = append(append(lines, sectionHeading("From the playbook's changelog", 60), ""), noticeLines(ch.Notices)...)
	}
	if len(ch.Versions) > 0 {
		lines = append(lines, sectionHeading("Version changes", 60), "")
		nameW := 18
		for _, v := range ch.Versions {
			nameW = max(nameW, min(52, len(v.Name)+2))
		}
		for _, v := range ch.Versions {
			name := lipgloss.NewStyle().Width(nameW).Render(sMuted.Render(v.Name))
			switch {
			case v.Old == "":
				lines = append(lines, "  "+name+sGood.Render("new: "+v.New))
			case v.New == "":
				lines = append(lines, "  "+name+sFaint.Render("removed (was "+v.Old+")"))
			default:
				lines = append(lines, "  "+name+sFaint.Render(v.Old)+sMuted.Render("  →  ")+sGood.Render(v.New))
			}
		}
		lines = append(lines, "")
	}
	lines = append(lines, sectionHeading("Commits", 60), "")
	for _, c := range ch.Commits {
		lines = append(lines, "  "+sPink.Render(c.Hash)+"  "+sFaint.Render(c.Date)+"  "+c.Subject)
	}
	if ch.Total > len(ch.Commits) {
		lines = append(lines, sFaint.Render(fmt.Sprintf("  …and %d older", ch.Total-len(ch.Commits))))
	}
	return strings.Join(lines, "\n")
}

// noticeLines lists the changelog entries an update brings: the ones about
// what this server runs first, with their first paragraph, then the rest
// by title.
func noticeLines(ns []deploy.Notice) []string {
	var yours, rest []string
	for _, n := range ns {
		head := sFaint.Render(n.Date) + "  " + sTitle.Render(n.Title)
		if len(n.Yours) == 0 {
			rest = append(rest, "  "+sFaint.Render("·")+" "+head)
			continue
		}
		para, _, _ := strings.Cut(n.Body, "\n\n")
		body := lipgloss.NewStyle().Width(68).Render(strings.Join(strings.Fields(para), " "))
		yours = append(yours, "  "+sWarn.Render("!")+" "+head+sWarn.Render("  ("+strings.Join(n.Yours, ", ")+")"),
			"    "+sMuted.Render(strings.ReplaceAll(body, "\n", "\n    ")), "")
	}
	out := yours
	if len(yours) > 0 {
		out = append([]string{sWarn.Render("! These are about what your server runs; read them before updating."), ""}, out...)
	}
	if len(rest) > 0 {
		out = append(out, rest...)
		out = append(out, "")
	}
	return append(out, sFaint.Render("  The whole changelog: CHANGELOG.md in the playbook."), "")
}

func (s *updatesScreen) view(w, h int) string {
	switch {
	case s.loading:
		return s.spin.View() + sMuted.Render(" fetching the playbook from "+s.cfg.Sources.PlaybookGit+"…")
	case s.err != nil:
		return errorView(s.err)
	}
	s.vp.SetWidth(w)
	s.vp.SetHeight(h)
	return s.vp.View()
}

// ── Rollback ───────────────────────────────────────────────────────

type historyScreen struct {
	cfg     *config.Config
	list    []deploy.Deploy
	cursor  int
	confirm bool
}

func newHistoryScreen() *historyScreen { return &historyScreen{} }

func (s *historyScreen) tool()                {}
func (s *historyScreen) name() string         { return "Rollback" }
func (s *historyScreen) title() string        { return "Roll back to an earlier deploy" }
func (s *historyScreen) typing() bool         { return false }
func (s *historyScreen) handlesEsc() bool     { return s.confirm }
func (s *historyScreen) leave(*config.Config) {}
func (s *historyScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.list, s.cursor, s.confirm = c, deploy.History(), 0, false
	return nil
}
func (s *historyScreen) keys() [][2]string {
	if s.confirm {
		return [][2]string{{"enter", "roll back"}, {"esc", "cancel"}}
	}
	if len(s.list) == 0 {
		return nil
	}
	return [][2]string{{"↑↓", "select"}, {"enter", "roll back to this"}}
}

func (s *historyScreen) update(msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || len(s.list) == 0 {
		return nil
	}
	if s.confirm {
		if confirmKey(k.String(), &s.cursor, &s.confirm, len(s.list)) {
			return s.rollback(s.list[s.cursor])
		}
		return nil
	}
	s.cursor = cursorKey(k.String(), s.cursor, len(s.list))
	if k.String() == "enter" {
		s.confirm = true
	}
	return nil
}

func (s *historyScreen) rollback(d deploy.Deploy) tea.Cmd {
	fail := func(err error) tea.Cmd {
		return func() tea.Msg { return failNoteMsg("Couldn't roll back: " + err.Error()) }
	}
	rc, err := deploy.RollbackConfig(s.cfg, d)
	if err != nil {
		return fail(err)
	}
	// Keep the answers being replaced, in case they're wanted back; without
	// that copy, don't replace them.
	if err := s.cfg.SaveFile(config.BeforeRollbackPath()); err != nil {
		return fail(err)
	}
	*s.cfg = *rc
	if err := s.cfg.Save(); err != nil {
		return fail(err)
	}
	return run(deploy.Options{Action: deploy.ActionRollback})
}

func (s *historyScreen) view(w, h int) string {
	if len(s.list) == 0 {
		return sMuted.Render("No deploys recorded yet. Every successful install from now on is recorded here,\nwith the playbook commit and your answers, so it can be restored later.")
	}
	row := func(i int) []string {
		d := s.list[i]
		change := sMuted.Render(d.Subject)
		if i == 0 {
			change = sGood.Render("latest") + "  " + change
		}
		return []string{sTitle.Render(d.Time.Local().Format("2006-01-02 15:04")), sPink.Render(d.Commit[:min(10, len(d.Commit))]),
			change, sFaint.Render(d.Homeserver), sFaint.Render(fmt.Sprint(d.Components))}
	}
	out := listTable([]col{{title: "when", w: 16}, {title: "commit", w: 10}, {title: "playbook change"}, {title: "homeserver", w: 11}, {title: "components", w: 10, right: true}},
		len(s.list), row, s.cursor, h-10, w)
	if s.confirm {
		d := s.list[s.cursor]
		out += "\n\n" + confirmView(w,
			sWarn.Render("Roll back to "+d.Time.Local().Format("2006-01-02 15:04")+"?"),
			sSub.Render("The playbook goes back to "+d.Commit[:min(10, len(d.Commit))]+" and your answers to the ones used then (today's are kept in "+tildePath(config.BeforeRollbackPath())+"). The database is backed up first."),
			sSub.Render("Newer homeserver versions may have changed the database in ways an older one can't read; if it fails to start, restore the backup taken now with Manage › Restore."),
			"", confirmKeys("enter", "roll back"))
	}
	return out
}

// ── Restore ────────────────────────────────────────────────────────

type restoreScreen struct {
	cfg     *config.Config
	list    []deploy.LocalBackup
	cursor  int
	confirm bool
}

func newRestoreScreen() *restoreScreen { return &restoreScreen{} }

func (s *restoreScreen) tool()                {}
func (s *restoreScreen) name() string         { return "Restore" }
func (s *restoreScreen) title() string        { return "Restore a database backup" }
func (s *restoreScreen) typing() bool         { return false }
func (s *restoreScreen) handlesEsc() bool     { return s.confirm }
func (s *restoreScreen) leave(*config.Config) {}
func (s *restoreScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.list, s.cursor, s.confirm = c, deploy.ListBackups(c.Domain), 0, false
	return nil
}
func (s *restoreScreen) keys() [][2]string {
	if s.confirm {
		return [][2]string{{"enter", "restore"}, {"esc", "cancel"}}
	}
	k := [][2]string{{"d", "download the server's backups"}}
	if s.cfg.BuddyRepo != "" {
		k = append(k, [2]string{"b", "get the newest from your friend"})
	}
	if len(s.list) == 0 {
		return k
	}
	return append([][2]string{{"↑↓", "select"}, {"enter", "restore this"}, {"t", "test this one"}}, k...)
}

func (s *restoreScreen) update(msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if s.confirm {
		if confirmKey(k.String(), &s.cursor, &s.confirm, len(s.list)) {
			return run(deploy.Options{Action: deploy.ActionRestore, Backup: s.list[s.cursor].Path})
		}
		return nil
	}
	switch k.String() {
	case "d":
		return run(deploy.Options{Action: deploy.ActionFetchBackups})
	case "b":
		if s.cfg.BuddyRepo != "" {
			return run(deploy.Options{Action: deploy.ActionBuddyFetch})
		}
	case "t":
		if len(s.list) > 0 {
			return run(deploy.Options{Action: deploy.ActionTestBackup, Backup: s.list[s.cursor].Path})
		}
	case "enter":
		if len(s.list) > 0 {
			s.confirm = true
		}
	default:
		s.cursor = cursorKey(k.String(), s.cursor, len(s.list))
	}
	return nil
}

func (s *restoreScreen) view(w, h int) string {
	if s.cfg.Components["external-postgres"] {
		return sMuted.Render("You use an external Postgres server; restore it where it runs.")
	}
	if len(s.list) == 0 {
		return sMuted.Render("No backups of "+s.cfg.Domain+" in "+tildePath(deploy.BackupDir())+".") + "\n\n" +
			sMuted.Render("Make one with Manage › Back up the database, or press ") + keyLink("d") +
			sMuted.Render(" to download the server's scheduled backups.") + buddyHint(s.cfg)
	}
	row := func(i int) []string {
		b := s.list[i]
		return []string{sTitle.Render(b.Time.Local().Format("2006-01-02 15:04")), sMuted.Render(deploy.HumanSize(b.Size)), sFaint.Render(filepath.Base(b.Path))}
	}
	out := sMuted.Render(tildePath(deploy.BackupDir())) + "\n\n" +
		listTable([]col{{title: "made"}, {title: "size", w: 10, right: true}, {title: "file", w: 26}}, len(s.list), row, s.cursor, h-12, w)
	if s.confirm {
		b := s.list[s.cursor]
		out += "\n\n" + confirmView(w,
			sWarn.Render("Replace the database of "+s.cfg.Domain+" with the dump from "+b.Time.Local().Format("2006-01-02 15:04")+"?"),
			sSub.Render("Every service stops, the current database is dumped to "+tildePath(deploy.BackupDir())+" first, then emptied and loaded from this file. Messages sent since the dump are lost."),
			"", confirmKeys("enter", "restore"))
	}
	return out
}

func buddyHint(c *config.Config) string {
	if c.BuddyRepo == "" {
		return ""
	}
	return "\n" + sMuted.Render("Press ") + keyLink("b") + sMuted.Render(" to get the newest backup from your friend's server.")
}

// ── Scheduled backups ──────────────────────────────────────────────

type backupsScreen struct {
	cfg  *config.Config
	form *form
	err  string
}

// buddyName is a friend's name: their folder and login on rest-server.
var buddyName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

func newBackupsScreen() *backupsScreen { return &backupsScreen{} }

func (s *backupsScreen) tool()                {}
func (s *backupsScreen) name() string         { return "Backups" }
func (s *backupsScreen) title() string        { return "Scheduled backups" }
func (s *backupsScreen) typing() bool         { return s.form.typing() }
func (s *backupsScreen) leave(*config.Config) {}
func (s *backupsScreen) keys() [][2]string {
	return [][2]string{{"↑↓", "move"}, {"space", "toggle"}, {"enter", "apply on the server"}, {"ctrl+t", "test the newest"}, {"ctrl+d", "download backups now"}}
}

func (s *backupsScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.err = c, ""
	b := c.Backups
	if b.When == "" {
		b.When = "daily"
	}
	if b.Keep == 0 {
		b.Keep = 7
	}
	s.form = newForm(
		toggleField("on", "Back up the database on a schedule", b.Enabled,
			"The server dumps its Postgres database into "+deploy.ServerBackupDir+" by itself, even when this computer is off."),
		textField("when", "When", b.When, "daily",
			"A systemd calendar time: daily, weekly, hourly, Mon *-*-* 04:00, *-*-* 03:30 …"),
		textField("keep", "Backups to keep", strconv.Itoa(b.Keep), "7", "Older dumps are deleted after each new one."),
		textField("buddy", "Also send each backup to a friend's server", c.BuddyRepo, "rest:https://…",
			"The invite your friend's interzone shows. If this server is seized or dies, the copies there survive: the friend can't delete them, and can't read them."),
		secretField("key", "Your backup key", cmp.Or(c.BuddyKey, config.RandomPassword(32)),
			"Encrypts the copies at your friend's. Write it down (ctrl+r shows it): without it nobody, you included, can read them. To restore on a new computer, paste the invite and this key here, then Restore › b."),
		textField("guests", "Keep backups for friends", strings.Join(slices.Sorted(maps.Keys(c.BuddyGuests)), ", "), "sara, omid",
			"Their names, by commas. Each gets an invite (below) for their interzone; their backups come encrypted and can't be deleted from their side. Remove a name to delete their backups."),
		textField("space", "Space for friends' backups, in GB", strconv.Itoa(cmp.Or(c.BuddySpace, 50)), "50", "All friends together."),
	)
	off := func() bool { return !s.form.get("on").on }
	s.form.get("when").hidden, s.form.get("keep").hidden, s.form.get("buddy").hidden = off, off, off
	s.form.get("key").hidden = func() bool { return off() || s.form.value("buddy") == "" }
	s.form.get("space").hidden = func() bool { return s.form.value("guests") == "" }
	return nil
}

func (s *backupsScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case formDoneMsg:
		return s.apply()
	case tea.KeyPressMsg:
		switch m.String() {
		case "ctrl+d":
			return run(deploy.Options{Action: deploy.ActionFetchBackups})
		case "ctrl+t":
			return run(deploy.Options{Action: deploy.ActionTestBackup})
		}
	}
	return s.form.Update(msg)
}

func (s *backupsScreen) apply() tea.Cmd {
	keep, err := strconv.Atoi(s.form.value("keep"))
	if s.form.get("on").on && (err != nil || keep < 1) {
		s.err = "Backups to keep must be a number of at least 1."
		return nil
	}
	repo := strings.TrimSpace(s.form.value("buddy"))
	if msg := deploy.ValidBuddyRepo(repo); msg != "" {
		s.err = msg
		return nil
	}
	space, err := strconv.Atoi(s.form.value("space"))
	guests := map[string]string{}
	for _, name := range strings.FieldsFunc(strings.ToLower(s.form.value("guests")), func(r rune) bool { return r == ',' || r == ' ' }) {
		if !buddyName.MatchString(name) {
			s.err = "A friend's name is letters, digits and dashes: " + name
			return nil
		}
		guests[name] = cmp.Or(s.cfg.BuddyGuests[name], config.RandomPassword(24))
	}
	if len(guests) > 0 && (err != nil || space < 1) {
		s.err = "The space for friends' backups must be a number of GB, at least 1."
		return nil
	}
	s.cfg.Backups = config.BackupSchedule{Enabled: s.form.get("on").on, When: s.form.value("when"), Keep: max(keep, 1)}
	s.cfg.BuddyRepo, s.cfg.BuddyGuests, s.cfg.BuddySpace = repo, guests, space
	if repo != "" {
		s.cfg.BuddyKey = s.form.value("key")
	}
	_ = s.cfg.Save()
	return run(deploy.Options{Action: deploy.ActionSchedule})
}

func (s *backupsScreen) view(w, h int) string {
	info := []string{
		sSub.Render("Each scheduled backup is a full pg_dumpall, the same as Manage › Back up the database."),
		sSub.Render("Press ") + keyLink("ctrl+d") + sSub.Render(" to copy them to ") + sTitle.Render(tildePath(deploy.BackupDir())) +
			sSub.Render("; Manage › Restore lists them there."),
		keyLink("ctrl+t") + sSub.Render(" restores the newest into a throwaway database, to know it works."),
	}
	if n := len(deploy.ListBackups(s.cfg.Domain)); n > 0 {
		info = append(info, sMuted.Render(fmt.Sprintf("%d backup(s) of %s on this computer.", n, s.cfg.Domain)))
	}
	for _, name := range slices.Sorted(maps.Keys(s.cfg.BuddyGuests)) {
		info = append(info, "", sSub.Render("Send "+name+" this invite:"), sTitle.Render(s.cfg.BuddyInvite(name)))
	}
	pw, text := min(w, maxFormWidth), strings.Join(info, "\n")
	if seal := sealLines(s.cfg.Domain); seal != nil && h >= 26 && pw >= 70 {
		text = lipgloss.JoinHorizontal(lipgloss.Center, strings.Join(seal, "\n"), "   ", lipgloss.NewStyle().Width(pw-6-sealN-3).Render(text))
	}
	panel := sPanel.Padding(0, 2).Width(pw).Render(text)
	out := s.form.View(w, h-lipgloss.Height(panel)-3) + "\n\n" + panel
	if s.err != "" {
		out += "\n" + sBad.Render("✗ "+s.err)
	}
	return out
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// ── Servers ────────────────────────────────────────────────────────

type serversScreen struct {
	cfg     *config.Config
	list    []config.Profile
	cursor  int
	form    *form // naming a new server
	confirm bool  // forgetting one
	reset   bool  // asking before starting from nothing
	err     string
	imp     *importState // taking over a server set up by hand (import.go)
	remote  bool         // the form adds a server reached by its admin API only
	probing bool
	health  map[string]deploy.Health // each server's answer, asked on entering (fleet.go)
	fleet   map[string]fleetRow      // and what was last read of it
}

// remoteMsg is what a server added by its admin API said about itself.
type remoteMsg struct {
	name, base, token, hs string
	r                     *deploy.Remote
	err                   error
}

func (remoteMsg) owner() string { return "Servers" }

func newServersScreen() *serversScreen { return &serversScreen{} }

func (s *serversScreen) tool()        {}
func (s *serversScreen) name() string { return "Servers" }
func (s *serversScreen) title() string {
	if s.imp != nil {
		return "Import a server"
	}
	return "Your servers"
}
func (s *serversScreen) typing() bool {
	if s.imp != nil {
		return s.imp.im == nil && s.imp.form.typing()
	}
	return s.form != nil && s.form.typing()
}
func (s *serversScreen) handlesEsc() bool {
	return s.form != nil || s.confirm || s.reset || s.imp != nil
}
func (s *serversScreen) leave(*config.Config) {}
func (s *serversScreen) keys() [][2]string {
	switch {
	case s.imp != nil:
		return s.importKeys()
	case s.form != nil && s.remote:
		return [][2]string{{"tab/↑↓", "move"}, {"←→", "choose"}, {"ctrl+r", "reveal"}, {"enter", "add it"}, {"esc", "cancel"}}
	case s.form != nil:
		return [][2]string{{"enter", "set up this server"}, {"esc", "cancel"}}
	case s.confirm:
		return [][2]string{{"x", "forget it"}, {"esc", "cancel"}}
	case s.reset:
		return [][2]string{{"R", "start fresh"}, {"esc", "cancel"}}
	}
	return [][2]string{{"↑↓", "select"}, {"enter", "switch to it"}, {"n", "add a server"}, {"i", "import one"}, {"a", "add by admin API"}, {"x", "forget"}, {"R", "start fresh"}}
}

func (s *serversScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.form, s.confirm, s.reset, s.err, s.imp, s.remote = c, nil, false, false, "", nil, false
	s.list = config.Profiles()
	if len(s.list) == 0 { // nothing saved yet: the answers so far are the default server
		s.list = []config.Profile{{Name: config.DefaultProfile, Domain: c.Domain}}
	}
	for i, p := range s.list {
		if p.Name == config.Active() {
			s.cursor = i
		}
	}
	s.health, s.fleet = map[string]deploy.Health{}, map[string]fleetRow{}
	for _, p := range s.list {
		s.fleet[p.Name] = fleetOf(p.Name)
	}
	return checkFleet(s.list)
}

func (s *serversScreen) update(msg tea.Msg) tea.Cmd {
	if _, ok := msg.(importOpenMsg); ok {
		s.startImport()
		return nil
	}
	if s.imp != nil {
		return s.importUpdate(msg)
	}
	if m, ok := msg.(remoteMsg); ok {
		return s.addRemote(m)
	}
	if m, ok := msg.(fleetMsg); ok {
		s.health[m.name] = m.h
		return nil
	}
	if _, ok := msg.(formDoneMsg); ok && s.form != nil && s.remote {
		return s.probeRemote()
	}
	if _, ok := msg.(formDoneMsg); ok && s.form != nil {
		return s.create()
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if s.form != nil {
		if k.String() == "esc" {
			s.form, s.remote = nil, false
			return nil
		}
		if s.probing {
			return nil
		}
		return s.form.Update(msg)
	}
	if s.confirm {
		if confirmKey(k.String(), &s.cursor, &s.confirm, len(s.list)) || k.String() == "x" {
			err := config.RemoveProfile(s.list[s.cursor].Name)
			cmd := s.enter(s.cfg) // clears s.err
			if err != nil {
				s.err = err.Error()
			}
			return cmd
		}
		return nil
	}
	if s.reset {
		s.reset = false
		if k := k.String(); k != "R" && k != "enter" && k != "y" {
			return nil
		}
		moved, err := config.Reset()
		if err != nil {
			s.err = err.Error()
			return nil
		}
		note := "✓ starting fresh"
		if len(moved) > 0 {
			note += "; the old setup is kept as " + filepath.Base(moved[0]) // beside each folder moved
		}
		return func() tea.Msg {
			return switchServerMsg{name: config.DefaultProfile, cfg: config.Fresh(), fresh: true, note: note}
		}
	}
	s.err = ""
	switch k.String() {
	case "R":
		s.reset = true
	case "enter":
		p := s.list[s.cursor]
		if p.Name == config.Active() {
			return func() tea.Msg { return gotoMsg("Manage") }
		}
		c, err := config.LoadFile(config.ProfilePath(p.Name))
		if err != nil {
			s.err = err.Error()
			return nil
		}
		return func() tea.Msg { return switchServerMsg{name: p.Name, cfg: c} }
	case "n":
		f := textField("name", "A short name for the new server", "", "home, work, test-server",
			"Lowercase letters, digits, dots and dashes. It names the saved answers; the wizard asks for the domain next.")
		f.required = true
		s.form = newForm(f)
	case "i":
		s.startImport()
	case "a":
		name := textField("name", "A short name for it", "", "work, friends", "Lowercase letters, digits, dots and dashes.")
		name.required = true
		base := textField("base", "Homeserver address", "https://", "https://matrix.example.org", "Where apps reach it: the client API's base URL.")
		base.required = true
		tok := secretField("token", "Admin access token", "", "A server admin's token: sign in with them in Element and copy it from Settings › Help & About › Access token; don't sign that session out. On Continuwuity and Conduit, an account in the admin room.")
		tok.required = true
		hs := choiceField("hs", "Homeserver", []string{"", "synapse", "tuwunel", "continuwuity", "conduit"},
			[]string{"find out", "Synapse", "Tuwunel", "Continuwuity", "Conduit"}, "", "What it runs; interzone asks it when left to find out.")
		s.form, s.remote, s.err = newForm(name, base, tok, hs), true, ""
	case "x":
		p := s.list[s.cursor]
		switch {
		case p.Name == config.DefaultProfile:
			s.err = "the first server can't be forgotten"
		case p.Name == config.Active():
			s.err = "switch to another server first"
		default:
			s.confirm = true
		}
	default:
		s.cursor = cursorKey(k.String(), s.cursor, len(s.list))
	}
	return nil
}

// probeRemote asks the server in the form who the token is and what it runs.
func (s *serversScreen) probeRemote() tea.Cmd {
	name := strings.ToLower(strings.TrimSpace(s.form.value("name")))
	if err := config.ValidProfileName(name); err != nil {
		s.err = err.Error()
		return nil
	}
	if _, err := os.Stat(config.ProfilePath(name)); err == nil || name == config.DefaultProfile {
		s.err = "there is already a server called " + name
		return nil
	}
	base := strings.TrimRight(strings.TrimSpace(s.form.value("base")), "/")
	if !strings.HasPrefix(base, "https://") && !strings.HasPrefix(base, "http://") {
		base = "https://" + strings.TrimPrefix(base, "https://")
	}
	tok, hs := strings.TrimSpace(s.form.value("token")), s.form.value("hs")
	s.probing, s.err = true, ""
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r, err := deploy.ProbeRemote(ctx, base, tok, false)
		return remoteMsg{name, base, tok, hs, r, err}
	}
}

// addRemote saves a server reached by its admin API only, and switches to it.
func (s *serversScreen) addRemote(m remoteMsg) tea.Cmd {
	s.probing = false
	if m.err != nil {
		s.err = m.err.Error()
		return nil
	}
	hs := m.hs
	if hs == "" {
		hs = m.r.Homeserver
	}
	switch {
	case hs == "":
		s.err = "couldn't tell what it runs (" + strings.TrimSpace(m.r.Software+" ") + "): choose it under Homeserver"
		return nil
	case !m.r.Admin:
		s.err = "that token's account isn't a server admin there"
		return nil
	}
	c := config.NewProfile(m.name, s.cfg)
	c.Domain, c.Homeserver = m.r.Domain, hs
	c.APIOnly, c.APIBase, c.APIToken = true, m.base, m.token
	if err := c.SaveFile(config.ProfilePath(m.name)); err != nil {
		s.err = err.Error()
		return nil
	}
	s.form, s.remote = nil, false
	return func() tea.Msg {
		return switchServerMsg{name: m.name, cfg: c, note: "✓ " + m.r.Domain + " added: Manage has what its admin API can do"}
	}
}

func (s *serversScreen) create() tea.Cmd {
	name := strings.ToLower(s.form.value("name"))
	if err := config.ValidProfileName(name); err != nil {
		s.err = err.Error()
		return nil
	}
	if _, err := os.Stat(config.ProfilePath(name)); err == nil || name == config.DefaultProfile {
		s.err = "there is already a server called " + name
		return nil
	}
	c := config.NewProfile(name, s.cfg)
	if err := c.SaveFile(config.ProfilePath(name)); err != nil {
		s.err = err.Error()
		return nil
	}
	s.form = nil
	return func() tea.Msg { return switchServerMsg{name: name, cfg: c, fresh: true} }
}

func (s *serversScreen) view(w, h int) string {
	if s.imp != nil {
		return s.importView(w, h)
	}
	if s.form != nil {
		out := s.form.View(w, h-2)
		if s.remote {
			out = sMuted.Width(min(w, maxFormWidth)).Render("A server interzone didn't set up, however it was installed: interzone manages its users, rooms, federation and reports through its admin API with an admin's token, and never logs into it or deploys anything.") + "\n\n" + s.form.View(w, h-6)
		}
		if s.probing {
			out += "\n\n" + sMuted.Render("asking it…")
		}
		if s.err != "" {
			out += "\n\n" + sBad.Render("✗ "+s.err)
		}
		return out
	}
	row := func(i int) []string {
		p := s.list[i]
		domain := p.Domain
		if domain == "" {
			domain = "(not set up yet)"
		}
		active := ""
		if p.Name == config.Active() {
			active = sGood.Render("● active")
		}
		return append([]string{sTitle.Render(p.Name), active, sSub.Render(domain)}, append(s.fleetCells(p), sFaint.Render(p.Host))...)
	}
	cols := []col{{title: "name", w: 12}, {title: "", w: 8}, {title: "domain"}, {title: "health", w: 12}, {title: "people", w: 6, right: true},
		{title: "disk", w: 11}, {title: "feds down", w: 9, right: true}, {title: "as of", w: 8}, {title: "host", w: 20}}
	out := listTable(cols, len(s.list), row, s.cursor, h-8, w) + "\n\n" +
		sFaint.Render("Each server has its own answers and playbook copy. Commands use the active one;\nINTERZONE_SERVER=name picks another for a single run.")
	if s.confirm {
		out += "\n\n" + confirmView(w, sWarn.Render("Forget "+s.list[s.cursor].Name+"?"),
			sSub.Render("Only interzone's saved answers are deleted. Nothing changes on the server itself."), "",
			confirmKeys("x", "forget"))
	}
	if s.reset {
		out += "\n\n" + confirmView(w, sWarn.Render("Start interzone fresh?"),
			sSub.Render("interzone forgets every server here: answers, playbook copies, history, downloaded backups, theme and layout. "+
				"Nothing is deleted: its folders are moved aside, so they can be put back. "+
				"The servers keep running; to manage one again, import it under Servers."), "",
			confirmKeys("R", "start fresh"))
	}
	if s.err != "" {
		out += "\n\n" + sBad.Render("✗ "+s.err)
	}
	return out
}

// ── Migrate ────────────────────────────────────────────────────────

type migrateScreen struct {
	cfg     *config.Config
	form    *form
	confirm bool
}

func newMigrateScreen() *migrateScreen { return &migrateScreen{} }

func (s *migrateScreen) tool()                {}
func (s *migrateScreen) name() string         { return "Move" }
func (s *migrateScreen) title() string        { return "Move " + s.cfg.Domain + " to another server" }
func (s *migrateScreen) typing() bool         { return !s.confirm && s.form.typing() }
func (s *migrateScreen) handlesEsc() bool     { return s.confirm }
func (s *migrateScreen) leave(*config.Config) {}
func (s *migrateScreen) keys() [][2]string {
	if s.confirm {
		return [][2]string{{"y", "start the move"}, {"esc", "back to the form"}}
	}
	return [][2]string{{"↑↓", "move"}, {"←→", "choose"}, {"ctrl+r", "reveal"}, {"enter", "next"}}
}

func (s *migrateScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.confirm = c, false
	host := textField("host", "New server address", "", "203.0.113.20 or new.example.com", "IP or hostname reachable over SSH from this computer.")
	host.required = true
	f := newForm(
		choiceField("mode", "The new server is", []string{"ssh", "local"}, []string{"A remote server over SSH", "This machine"}, "ssh", ""),
		host,
		textField("user", "SSH user", "root", "root", ""),
		textField("port", "SSH port", "22", "22", ""),
		textField("key", "SSH private key", c.Target.SSHKey, "~/.ssh/id_ed25519", "Leave empty to use your SSH agent or default key."),
		secretField("become", "sudo password", "", "Needed if the user isn't root and sudo asks for a password."),
	)
	remote := func() bool { return f.value("mode") != "ssh" }
	for _, k := range []string{"host", "user", "port", "key"} {
		f.get(k).hidden = remote
	}
	s.form = f
	return nil
}

func (s *migrateScreen) target() config.Target {
	f := s.form
	t := config.Target{Mode: f.value("mode"), Host: f.value("host"), User: f.value("user"),
		Port: f.value("port"), SSHKey: f.value("key"), BecomePass: f.value("become")}
	if t.User == "" {
		t.User = "root"
	}
	return t
}

func (s *migrateScreen) update(msg tea.Msg) tea.Cmd {
	if _, ok := msg.(formDoneMsg); ok {
		if t := s.target(); t.Mode == "local" || t.Host != "" {
			s.confirm = true
		}
		return nil
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && s.confirm {
		switch k.String() {
		case "y":
			s.confirm = false
			return run(deploy.Options{Action: deploy.ActionMigrate, NewTarget: s.target()})
		case "esc", "n":
			s.confirm = false
		}
		return nil
	}
	return s.form.Update(msg)
}

func (s *migrateScreen) view(w, h int) string {
	from := "this machine"
	if s.cfg.Target.Mode == "ssh" {
		from = s.cfg.Target.User + "@" + s.cfg.Target.Host
	}
	info := sPanel.Padding(0, 2).Width(min(w, maxFormWidth)).Render(strings.Join([]string{
		sSub.Render("Moves everything from " + from + ": the database, media, bridges' data and keys, by copying /matrix."),
		sSub.Render("Both servers must have the same CPU architecture, and the new one must not have a /matrix yet."),
		sSub.Render("The old server's services are stopped and disabled, but its files stay until you delete them."),
	}, "\n"))
	if s.confirm {
		t := s.target()
		to := "this machine"
		if t.Mode == "ssh" {
			to = t.User + "@" + t.Host
		}
		return info + "\n\n" + confirmView(w,
			sWarn.Render("Move "+s.cfg.Domain+" from "+from+" to "+to+"?"),
			sSub.Render("Matrix is down from the moment the old server stops until the new one is installed. Afterwards, point these DNS records at the new server: "+
				hostList(s.cfg)+"."),
			"", keyLink("y")+sMuted.Render(" start   ")+keyLink("esc")+sMuted.Render(" back"))
	}
	return s.form.View(w, h-lipgloss.Height(info)-3) + "\n\n" + info
}
