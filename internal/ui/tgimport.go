package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/deploy"
)

// ── Rooms › T: a Telegram group's export made into a room ──────────

type tgProgressMsg struct {
	ch          chan tea.Msg
	done, total int
}

func (tgProgressMsg) owner() string { return "Rooms" }

type tgDoneMsg struct {
	res   deploy.TGResult
	token string
	err   error
}

func (tgDoneMsg) owner() string { return "Rooms" }

type tgRun struct {
	name        string
	done, total int
}

func (s *roomsScreen) tgForm() {
	s.err, s.info = nil, ""
	path := textField("path", "Export", "", "~/Downloads/Telegram Desktop/ChatExport_2026-12-13",
		"In Telegram Desktop, the group's ⋮ menu › Export chat history, format JSON, with photos and files: its folder, or result.json in it.")
	path.required = true
	name := textField("name", "Room name", "", "the group's", "")
	alias := textField("alias", "Address", "", "e.g. owls", "Anyone with #address:"+s.cfg.Domain+" may join. Empty: only the people invited.")
	invite := textField("invite", "Invite", "", "@sara:"+s.cfg.Domain+", @tom:"+s.cfg.Domain, "Matrix IDs, separated by commas. You're in it already.")
	s.form, s.confirm = newForm(path, name, alias, invite), "telegram"
}

// importTG reads the export the form names and sends it.
func (s *roomsScreen) importTG() tea.Cmd {
	e, err := deploy.ReadTGExport(s.form.value("path"))
	if err != nil {
		s.err = err
		return nil
	}
	opt := deploy.TGImport{Name: strings.TrimSpace(s.form.value("name")), Alias: strings.TrimSpace(s.form.value("alias"))}
	for _, id := range strings.FieldsFunc(s.form.value("invite"), func(r rune) bool { return r == ',' || r == ' ' }) {
		if !strings.HasPrefix(id, "@") || !strings.Contains(id, ":") {
			s.err = fmt.Errorf("%s isn't a Matrix ID, like @sara:%s", id, s.cfg.Domain)
			return nil
		}
		opt.Invite = append(opt.Invite, id)
	}
	s.form, s.confirm, s.err = nil, "", nil
	s.tg = &tgRun{name: e.Name, total: len(e.Messages)}
	changeStarted(s.name())
	cfg, login := *s.cfg.Clone(), s.login()
	ch := make(chan tea.Msg, 1)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Hour)
		defer cancel()
		res, err := deploy.ImportTelegram(ctx, &cfg, &login, e, opt, func(done, total int) {
			select { // only the latest matters
			case ch <- tgProgressMsg{ch, done, total}:
			default:
			}
		})
		ch <- tgDoneMsg{res, login.Token, err}
	}()
	return tea.Batch(s.spin.Tick, func() tea.Msg { return <-ch })
}

func (s *roomsScreen) tgUpdate(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case tgProgressMsg:
		if s.tg != nil {
			s.tg.done, s.tg.total = m.done, m.total
		}
		return func() tea.Msg { return <-m.ch }
	case tgDoneMsg:
		name := ""
		if s.tg != nil {
			name = s.tg.name
		}
		s.tg = nil
		s.saveToken(m.token)
		where := m.res.Alias
		if where == "" {
			where = m.res.Room
		}
		if m.err != nil {
			s.err = fmt.Errorf("importing %s: %w", name, m.err)
			if m.res.Room != "" {
				s.err = fmt.Errorf("%w (what came is in %s)", s.err, where)
			}
			return nil
		}
		s.info = fmt.Sprintf("✓ %s is in %s: %s, %s", name, where, plural(m.res.Sent, "message"), plural(m.res.Files, "file"))
		if n := len(m.res.Skipped); n > 0 {
			s.info += fmt.Sprintf("; %d left out (%s)", n, m.res.Skipped[0])
		}
		return s.reload()
	}
	return nil
}

func (s *roomsScreen) tgStatus(w int) string {
	t := s.tg
	frac := float64(t.done) / float64(max(1, t.total))
	return s.spin.View() + sMuted.Render(fmt.Sprintf(" importing %s: %d of %d messages ", t.name, t.done, t.total)) + bar(frac, min(30, max(5, w-60)), sGood)
}
