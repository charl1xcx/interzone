package ui

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// Audit log: every change made to this server from interzone, newest
// first, with when, how, as whom and whether it worked; e saves it as CSV.

type auditScreen struct {
	cfg     *config.Config
	entries []deploy.AuditEntry
	cursor  int
	err     error
	info    string
}

func newAuditScreen() *auditScreen { return &auditScreen{} }

func (s *auditScreen) tool()                {}
func (s *auditScreen) name() string         { return "Audit" }
func (s *auditScreen) title() string        { return "Changes made to " + s.cfg.Domain + " from interzone" }
func (s *auditScreen) typing() bool         { return false }
func (s *auditScreen) leave(*config.Config) {}
func (s *auditScreen) keys() [][2]string {
	return [][2]string{{"↑↓", "select"}, {"e", "save as CSV"}, {"r", "reload"}}
}

func (s *auditScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.info = c, ""
	s.entries, s.err = deploy.ReadAudit(config.Active())
	s.cursor = min(s.cursor, max(0, len(s.entries)-1))
	return nil
}

func (s *auditScreen) update(msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	switch k.String() {
	case "up", "k":
		s.cursor = max(0, s.cursor-1)
	case "down", "j":
		s.cursor = min(max(0, len(s.entries)-1), s.cursor+1)
	case "pgup":
		s.cursor = max(0, s.cursor-10)
	case "pgdown":
		s.cursor = min(max(0, len(s.entries)-1), s.cursor+10)
	case "r":
		return s.enter(s.cfg)
	case "e":
		path, err := s.export()
		s.err, s.info = err, ""
		if err == nil {
			s.info = "✓ saved to " + path
		}
	}
	return nil
}

func (s *auditScreen) click(id string) (tea.Cmd, bool) {
	_, _, ok := rowClick(id, "row:", &s.cursor, len(s.entries))
	return nil, ok
}

// export writes the log as CSV next to it, for a spreadsheet.
func (s *auditScreen) export() (string, error) {
	path := filepath.Join(config.DataDir(), "audit-"+config.Active()+".csv")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	w := csv.NewWriter(f)
	_ = w.Write([]string{"time", "domain", "via", "account", "what", "error"})
	for _, e := range s.entries {
		_ = w.Write([]string{e.At.Format(time.RFC3339), e.Domain, e.Via, e.Account, e.What, e.Err})
	}
	w.Flush()
	if err := w.Error(); err != nil {
		f.Close()
		return "", err
	}
	return path, f.Close()
}

func (s *auditScreen) view(w, h int) string {
	var foot string
	switch {
	case s.err != nil:
		foot = sBad.Render("✗ " + s.err.Error())
	case s.info != "":
		foot = sGood.Render(s.info)
	}
	if len(s.entries) == 0 {
		out := sMuted.Width(min(w, 70)).Render("Nothing changed from interzone yet. Each change to accounts, rooms, media, reports, sign-up tokens, and each install, backup or other run is noted here, with how it was made and whether it worked.")
		if foot != "" {
			out += "\n\n" + foot
		}
		return out
	}
	head := sTitle.Render(plural(len(s.entries), "change")) + sMuted.Render(" · kept on this computer in "+deploy.AuditFile())
	cols := fitCols(w-colGap, "", col{title: "when", w: 16}, col{title: "what"}, col{title: "via", w: 17}, col{title: "", w: 2})
	row := func(i int) []string {
		e := s.entries[i]
		ok := sGood.Render("✓")
		if e.Err != "" {
			ok = sBad.Render("✗")
		}
		what := sMuted.Render(truncate(e.What, max(1, cols[1].w)))
		if i == s.cursor {
			what = sTitle.Render(truncate(e.What, max(1, cols[1].w)))
		}
		return []string{sMuted.Render(e.At.Local().Format("2006-01-02 15:04")), what, sFaint.Render(e.Via), ok}
	}
	e := s.entries[s.cursor]
	card := []string{sTitle.Render(e.What), sMuted.Render(fmt.Sprintf("%s · %s · via %s", e.At.Local().Format("Mon 2 Jan 2006 15:04"), e.Domain, e.Via))}
	if e.Account != "" {
		card[1] += sMuted.Render(" · as " + e.Account)
	}
	if e.Err != "" {
		card = append(card, sBad.Render("✗ "+e.Err))
	}
	listH := max(3, h-4-len(card)-map[bool]int{true: 2, false: 0}[foot != ""])
	out := head + "\n\n" + tableView(cols, "", len(s.entries), row, s.cursor, listH, w, func(i int) string { return "row:" + fmt.Sprint(i) }) +
		"\n\n" + truncateANSI(card[0], w)
	for _, l := range card[1:] {
		out += "\n" + truncateANSI(l, w)
	}
	if foot != "" {
		out += "\n\n" + foot
	}
	return out
}
