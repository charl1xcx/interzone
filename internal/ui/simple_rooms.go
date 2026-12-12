package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Rooms (Simple mode) ──────────────────────────────────────────────
//
// The rooms on the server, biggest first, and what to do about one that
// causes trouble: stop people joining it, let them join again, or delete
// it. Rooms in Advanced mode does the rest.

// The server calls; tests swap them out.
var listRooms, blockRoom, deleteRoom = deploy.ListRooms, deploy.BlockRoom, deploy.DeleteRoom

type simpleRoomsScreen struct {
	simpleBase
	rooms                []deploy.Room
	loaded               bool
	choice, picked, word string
	sure                 bool
}

func newSimpleRoomsScreen() *simpleRoomsScreen {
	return &simpleRoomsScreen{simpleBase: simpleBase{spin: newSpinner()}}
}

func (s *simpleRoomsScreen) name() string  { return "RoomsSimple" }
func (s *simpleRoomsScreen) title() string { return "Rooms on " + s.cfg.Domain }
func (s *simpleRoomsScreen) typing() bool  { return s.step == "delete" || s.step == "login" }

func (s *simpleRoomsScreen) enter(c *config.Config) tea.Cmd {
	s.begin(c)
	return tea.Batch(s.reload(), s.menu())
}

func (s *simpleRoomsScreen) reload() tea.Cmd {
	return s.load(s.name(), func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) (any, error) {
		return listRooms(ctx, c, login)
	})
}

func (s *simpleRoomsScreen) find(id string) deploy.Room {
	for _, r := range s.rooms {
		if r.ID == id {
			return r
		}
	}
	return deploy.Room{ID: id}
}

func (s *simpleRoomsScreen) menu() tea.Cmd {
	s.choice = ""
	var opts []huh.Option[string]
	if slices.ContainsFunc(s.rooms, func(r deploy.Room) bool { return !r.Blocked }) {
		opts = append(opts, huh.NewOption("Stop people joining a room", "block"))
	}
	if slices.ContainsFunc(s.rooms, func(r deploy.Room) bool { return r.Blocked }) {
		opts = append(opts, huh.NewOption("Let people join a room again", "unblock"))
	}
	if len(s.rooms) > 0 {
		opts = append(opts, huh.NewOption("Delete a room", "delete"))
	}
	opts = append(opts, huh.NewOption("Look again", "reload"))
	return s.show("menu", huh.NewSelect[string]().Title("What would you like to do?").Options(opts...).Value(&s.choice))
}

// simpleRoomLabel is "Matrix HQ · 12 people".
func simpleRoomLabel(r deploy.Room) string {
	if r.Members == 1 {
		return r.Title() + " · 1 person"
	}
	return fmt.Sprintf("%s · %d people", r.Title(), r.Members)
}

func (s *simpleRoomsScreen) pick(title string, which func(deploy.Room) bool) huh.Field {
	var opts []huh.Option[string]
	for _, r := range s.rooms {
		if which(r) {
			opts = append(opts, huh.NewOption(simpleRoomLabel(r), r.ID))
		}
	}
	s.picked = ""
	return huh.NewSelect[string]().Title(title).Options(opts...).Height(min(10, len(opts)+2)).Value(&s.picked)
}

func (s *simpleRoomsScreen) next() tea.Cmd {
	switch s.step {
	case "menu":
		s.sure, s.word = false, ""
		switch s.choice {
		case "block":
			return s.show("block", s.pick("Which room?", func(r deploy.Room) bool { return !r.Blocked }),
				huh.NewConfirm().Title("Stop people joining it?").
					Description("Nobody on "+s.cfg.Domain+" can join it any more; those in it now stay. You can undo this.").
					Affirmative("Yes, stop them").Negative("No").Value(&s.sure))
		case "unblock":
			return s.show("unblock", s.pick("Which room?", func(r deploy.Room) bool { return r.Blocked }),
				huh.NewConfirm().Title("Let people join it again?").Affirmative("Yes").Negative("No").Value(&s.sure))
		case "delete":
			return s.show("delete", s.pick("Which room should be deleted?", func(deploy.Room) bool { return true }),
				huh.NewInput().Title("Type delete to delete it").
					Description("Everyone on "+s.cfg.Domain+" is taken out of it, and its messages are removed from this server; other servers keep their copies. This can't be undone.").
					Value(&s.word).Validate(func(v string) error {
					if strings.TrimSpace(strings.ToLower(v)) != "delete" {
						return fmt.Errorf("type the word delete, or press esc to keep the room")
					}
					return nil
				}))
		case "reload":
			return tea.Batch(s.reload(), s.menu())
		}
	case "block", "unblock":
		if s.sure {
			r, block := s.find(s.picked), s.step == "block"
			done := map[bool]string{true: "Nobody can join " + r.Title() + " now", false: r.Title() + " can be joined again"}[block]
			return tea.Batch(s.menu(), s.change(s.name(), done, "", "", func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
				return blockRoom(ctx, c, login, r.ID, block)
			}))
		}
	case "delete":
		r := s.find(s.picked)
		return tea.Batch(s.menu(), s.change(s.name(), r.Title()+" was deleted", "", "", func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
			return deleteRoom(ctx, c, login, r.ID)
		}))
	case "login":
		s.loggedIn()
		return tea.Batch(s.reload(), s.menu())
	}
	return s.menu()
}

func (s *simpleRoomsScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case simpleMsg:
		cmd, use := s.result(m)
		switch {
		case !use:
			return cmd
		case m.gen != 0:
			s.rooms, s.loaded = m.data.([]deploy.Room), true
			slices.SortStableFunc(s.rooms, func(a, b deploy.Room) int { return b.Members - a.Members })
			if s.step == "menu" {
				return s.menu() // its choices depend on the rooms
			}
			return nil
		}
		return s.reload()
	case tea.KeyPressMsg:
		if m.String() == "esc" && s.step != "menu" {
			return s.menu()
		}
	}
	cmd, filled := s.formUpdate(msg)
	if filled {
		return tea.Batch(cmd, s.next())
	}
	return cmd
}

func (s *simpleRoomsScreen) view(w, h int) string {
	var b strings.Builder
	switch {
	case !s.loaded && s.busy:
		b.WriteString(s.spin.View() + " Looking up the rooms on " + s.cfg.Domain + "…\n")
	case s.loaded:
		line := "There are " + plural(len(s.rooms), "room") + " on " + s.cfg.Domain + "."
		switch n := len(slices.DeleteFunc(slices.Clone(s.rooms), func(r deploy.Room) bool { return !r.Blocked })); n {
		case 0:
		case 1:
			line += " One of them is closed to new people."
		default:
			line += fmt.Sprintf(" %d of them are closed to new people.", n)
		}
		if s.busy {
			line += " " + s.spin.View()
		}
		b.WriteString(line + "\n")
	}
	b.WriteString(s.status(w))
	b.WriteString("\n" + s.form.View())
	used := lipgloss.Height(b.String()) + 2
	if room := h - used; room > 2 && len(s.rooms) > 0 && s.step == "menu" {
		b.WriteString("\n\n" + sSection.Render("Biggest first") + "\n")
		for i, r := range s.rooms {
			if i == room-2 && len(s.rooms) > room-1 {
				b.WriteString(sFaint.Render(fmt.Sprintf("  …and %d more", len(s.rooms)-i)))
				break
			}
			line := "  " + simpleRoomLabel(r)
			if r.Blocked {
				line += sWarn.Render("  closed")
			}
			b.WriteString(truncateANSI(line, w) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
