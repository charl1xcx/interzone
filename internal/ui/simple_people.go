package ui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── People (Simple mode) ─────────────────────────────────────────────
//
// Who uses the server, and the three things most people need: add
// someone, give someone a new password, remove someone. Each is a short
// Huh form in plain words; Users in Advanced mode does everything else.

type peopleScreen struct {
	simpleBase
	list *deploy.UserList
	// What the forms fill in.
	choice, uname, picked string
	sure, admin           bool
}

// The server calls; tests swap them out.
var listUsers, updateUser = deploy.ListUsers, deploy.UpdateUser

func newPeopleScreen() *peopleScreen {
	return &peopleScreen{simpleBase: simpleBase{spin: newSpinner()}}
}

func (s *peopleScreen) name() string  { return "People" }
func (s *peopleScreen) title() string { return "People on " + s.cfg.Domain }
func (s *peopleScreen) typing() bool  { return s.step == "add" || s.step == "login" }

func (s *peopleScreen) people() []deploy.MatrixUser {
	if s.list == nil {
		return nil
	}
	var out []deploy.MatrixUser
	for _, u := range s.list.Users {
		if u.Bridge == "" && !u.Deactivated {
			out = append(out, u)
		}
	}
	slices.SortFunc(out, func(a, b deploy.MatrixUser) int { return strings.Compare(a.ID, b.ID) })
	return out
}

func (s *peopleScreen) enter(c *config.Config) tea.Cmd {
	s.begin(c)
	if s.list == nil {
		if list, _, ok := loadCache[deploy.UserList]("userlist"); ok {
			s.list = &list // shown while the fresh list loads
		}
	}
	return tea.Batch(s.reload(), s.menu())
}

func (s *peopleScreen) reload() tea.Cmd {
	return s.load("People", func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) (any, error) {
		return listUsers(ctx, c, login)
	})
}

func (s *peopleScreen) menu() tea.Cmd {
	s.choice = ""
	opts := []huh.Option[string]{huh.NewOption("Add someone", "add")}
	if len(s.people()) > 0 {
		opts = append(opts, huh.NewOption("Give someone a new password", "reset"), huh.NewOption("Remove someone", "remove"))
	}
	return s.show("menu", huh.NewSelect[string]().Title("What would you like to do?").Options(opts...).Value(&s.choice))
}

func (s *peopleScreen) pick(title string) huh.Field {
	var opts []huh.Option[string]
	for _, u := range s.people() {
		opts = append(opts, huh.NewOption(personName(u), u.ID))
	}
	s.picked = ""
	return huh.NewSelect[string]().Title(title).Options(opts...).Value(&s.picked)
}

var simpleUserName = regexp.MustCompile(`^[a-z0-9._=/+-]+$`)

func (s *peopleScreen) next() tea.Cmd {
	switch s.step {
	case "menu":
		switch s.choice {
		case "add":
			s.uname, s.admin = "", false
			return s.show("add",
				huh.NewInput().Title("Their username").
					Description("What they sign in with, like anna. They'll be @name:"+s.cfg.Domain+".").
					Value(&s.uname).Validate(s.validName),
				huh.NewConfirm().Title("Should they be able to look after the server too?").
					Description("Most people shouldn't. You can change this later.").
					Affirmative("Yes").Negative("No").Value(&s.admin))
		case "reset":
			s.sure = false
			return s.show("reset", s.pick("Who needs a new password?"),
				huh.NewConfirm().Title("Make a new password for them?").
					Description("Their old one stops working, and they're signed out of their apps.").
					Affirmative("Yes, make one").Negative("No").Value(&s.sure))
		case "remove":
			s.sure = false
			return s.show("remove", s.pick("Who should be removed?"),
				huh.NewConfirm().Title("Remove them?").
					Description("They can't sign in any more and leave every room. Their messages stay.").
					Affirmative("Yes, remove").Negative("No").Value(&s.sure))
		}
	case "add":
		id := "@" + strings.ToLower(strings.TrimSpace(s.uname)) + ":" + s.cfg.Domain
		pw := config.RandomPassword(16)
		return s.run(id+" can now sign in", id, map[string]any{"password": pw, "admin": s.admin}, pw)
	case "reset":
		if s.sure {
			pw := config.RandomPassword(16)
			return s.run(s.picked+" has a new password", s.picked, map[string]any{"password": pw, "logout_devices": true}, pw)
		}
	case "remove":
		if s.sure {
			return s.run(s.picked+" was removed", s.picked, map[string]any{"deactivated": true}, "")
		}
	case "login":
		s.loggedIn()
		return tea.Batch(s.reload(), s.menu())
	}
	return s.menu()
}

func (s *peopleScreen) validName(v string) error {
	v = strings.ToLower(strings.TrimSpace(v))
	if !simpleUserName.MatchString(v) {
		return fmt.Errorf("use letters, numbers, and . _ - only")
	}
	for _, u := range s.people() {
		if u.ID == "@"+v+":"+s.cfg.Domain {
			return fmt.Errorf("someone already has that name")
		}
	}
	return nil
}

func (s *peopleScreen) run(done, who string, body map[string]any, pw string) tea.Cmd {
	return tea.Batch(s.menu(), s.change("People", done, who, pw, func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
		return updateUser(ctx, c, login, who, body)
	}))
}

func (s *peopleScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case simpleMsg:
		cmd, use := s.result(m)
		switch {
		case !use:
			return cmd
		case m.gen != 0:
			list := m.data.(*deploy.UserList)
			saveCache("userlist", *list)
			s.list = list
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

// personName is "Anna (@anna:example.org)", or just the ID without a name.
func personName(u deploy.MatrixUser) string {
	if u.DisplayName != "" && u.DisplayName != strings.SplitN(strings.TrimPrefix(u.ID, "@"), ":", 2)[0] {
		return u.DisplayName + " (" + u.ID + ")"
	}
	return u.ID
}

func (s *peopleScreen) view(w, h int) string {
	var b strings.Builder
	people := s.people()
	switch {
	case s.list == nil && s.busy:
		b.WriteString(s.spin.View() + " Looking up who uses " + s.cfg.Domain + "…\n")
	case s.list != nil:
		line := fmt.Sprintf("%d people use %s.", len(people), s.cfg.Domain)
		if len(people) == 1 {
			line = "Only one person uses " + s.cfg.Domain + "."
		}
		if s.busy {
			line += " " + s.spin.View()
		}
		b.WriteString(line + "\n")
	}
	b.WriteString(s.status(w))
	b.WriteString("\n" + s.form.View())
	// Who's here, under the form while there's room.
	used := lipgloss.Height(b.String()) + 2
	if room := h - used; room > 2 && len(people) > 0 && s.step == "menu" {
		b.WriteString("\n\n" + sSection.Render("Everyone") + "\n")
		for i, u := range people {
			if i == room-2 && len(people) > room-1 {
				b.WriteString(sFaint.Render(fmt.Sprintf("  …and %d more", len(people)-i)))
				break
			}
			line := "  " + personName(u)
			if u.Admin {
				line += sMuted.Render("  looks after the server")
			}
			b.WriteString(truncateANSI(line, w) + "\n")
		}
	}
	return strings.TrimRight(b.String(), "\n")
}
