package ui

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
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

type peopleMsg struct {
	gen   int
	list  *deploy.UserList
	token string
	err   error
}

func (peopleMsg) owner() string { return "People" }

type peopleOpMsg struct {
	done, who, password string
	token               string
	err                 error
}

func (peopleOpMsg) owner() string { return "People" }

type peopleScreen struct {
	cfg   *config.Config
	login deploy.AdminLogin
	list  *deploy.UserList
	gen   int
	busy  bool
	spin  spinner.Model

	form *huh.Form
	step string // menu, add, reset, remove or login: what form is showing
	// What the form fills in.
	choice, uname, who, pass string
	sure, admin              bool

	done, who2, password string // the last change, and a new password to hand over
	err                  error
}

// The server calls; tests swap them out.
var listUsers, updateUser = deploy.ListUsers, deploy.UpdateUser

func newPeopleScreen() *peopleScreen { return &peopleScreen{spin: newSpinner()} }

func (s *peopleScreen) tool()                {}
func (s *peopleScreen) name() string         { return "People" }
func (s *peopleScreen) title() string        { return "People on " + s.cfg.Domain }
func (s *peopleScreen) leave(*config.Config) {}
func (s *peopleScreen) typing() bool         { return s.step == "add" || s.step == "login" }
func (s *peopleScreen) handlesEsc() bool     { return s.step != "menu" }
func (s *peopleScreen) keys() [][2]string {
	return [][2]string{{"↑↓", "choose"}, {"enter", "next"}}
}
func (s *peopleScreen) setCompact(bool) {}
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
	s.cfg = c
	s.login = deploy.AdminLogin{User: c.AdminUser, Password: c.AdminPassword, Token: c.AdminToken}
	s.done, s.password, s.err = "", "", nil
	if s.list == nil {
		if list, _, ok := loadCache[deploy.UserList]("userlist"); ok {
			s.list = &list // shown while the fresh list loads
		}
	}
	return tea.Batch(s.reload(), s.menu())
}

func (s *peopleScreen) reload() tea.Cmd {
	s.busy = true
	s.gen++
	cfg, login, gen := *s.cfg.Clone(), s.login, s.gen
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		list, err := listUsers(ctx, &cfg, &login)
		return peopleMsg{gen, list, login.Token, err}
	})
}

func (s *peopleScreen) saveToken(t string) {
	s.login.Token = t
	if s.cfg.AdminToken != t {
		s.cfg.AdminToken = t
		_ = s.cfg.Save()
	}
}

// show puts up a form; the fields write into s.
func (s *peopleScreen) show(step string, fields ...huh.Field) tea.Cmd {
	s.step = step
	s.form = huh.NewForm(huh.NewGroup(fields...)).WithTheme(huhTheme()).WithShowHelp(false).WithWidth(60)
	return s.form.Init()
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
	s.who = ""
	return huh.NewSelect[string]().Title(title).Options(opts...).Value(&s.who)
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
			return s.run(s.who+" has a new password", s.who, map[string]any{"password": pw, "logout_devices": true}, pw)
		}
	case "remove":
		if s.sure {
			return s.run(s.who+" was removed", s.who, map[string]any{"deactivated": true}, "")
		}
	case "login":
		s.login.Password, s.login.Token = s.pass, ""
		s.pass = ""
		if s.cfg.AdminUser == "" && s.login.User != "" {
			s.cfg.AdminUser = s.login.User
			_ = s.cfg.Save()
		}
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
	s.busy, s.done, s.password, s.err = true, "", "", nil
	cfg, login := *s.cfg.Clone(), s.login
	return tea.Batch(s.spin.Tick, s.menu(), func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := updateUser(ctx, &cfg, &login, who, body)
		return peopleOpMsg{done: done, who: who, password: pw, token: login.Token, err: err}
	})
}

func (s *peopleScreen) askLogin() tea.Cmd {
	s.login.User, s.pass = s.cfg.AdminUser, ""
	return s.show("login",
		huh.NewInput().Title("Your admin username").Value(&s.login.User),
		huh.NewInput().Title("Your password").Description("Used once to sign in; interzone keeps the session, not the password.").
			EchoMode(huh.EchoModePassword).Value(&s.pass))
}

func (s *peopleScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case peopleMsg:
		if m.gen != s.gen {
			return nil
		}
		s.busy = false
		s.saveToken(m.token)
		s.err = m.err
		if _, bad := m.err.(deploy.ErrAdminLogin); bad && !deploy.UsesMAS(s.cfg) {
			s.err = nil
			return s.askLogin()
		}
		if m.err == nil {
			saveCache("userlist", *m.list)
			s.list = m.list
		}
		return nil
	case peopleOpMsg:
		s.busy = false
		s.saveToken(m.token)
		if m.err != nil {
			s.err = m.err
			if _, bad := m.err.(deploy.ErrAdminLogin); bad && !deploy.UsesMAS(s.cfg) {
				s.err = nil
				return s.askLogin()
			}
			return nil
		}
		s.done, s.who2, s.password = m.done, m.who, m.password
		return s.reload()
	case spinner.TickMsg:
		return spinning(s.busy, &s.spin, m)
	case tea.KeyPressMsg:
		if m.String() == "esc" && s.step != "menu" {
			return s.menu()
		}
	}
	if s.form == nil {
		return nil
	}
	f, cmd := s.form.Update(msg)
	s.form = f.(*huh.Form)
	if s.form.State == huh.StateCompleted {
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
	if s.err != nil {
		b.WriteString("\n" + sBad.Render("Something went wrong: "+s.err.Error()) + "\n")
	}
	if s.done != "" {
		b.WriteString("\n" + sGood.Render("✓ "+s.done) + "\n")
		if s.password != "" {
			card := sTitle.Render(s.password) + "\n" + sMuted.Width(min(56, w-6)).Render(
				"Give this password to "+s.who2+" in person or by a private message. It's shown only now; they can change it in their app.")
			b.WriteString(sPanelFocus.Padding(0, 2).Render(card) + "\n")
		}
	}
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

// huhTheme is Huh's look in interzone's colours, so forms match the theme.
func huhTheme() huh.Theme {
	return huh.ThemeFunc(func(isDark bool) *huh.Styles {
		t := huh.ThemeBase(isDark)
		t.Focused.Base = t.Focused.Base.BorderForeground(cPurple)
		t.Focused.Title = t.Focused.Title.Foreground(cPurple).Bold(true)
		t.Focused.Description = t.Focused.Description.Foreground(cMuted)
		t.Focused.ErrorIndicator = t.Focused.ErrorIndicator.Foreground(cRed)
		t.Focused.ErrorMessage = t.Focused.ErrorMessage.Foreground(cRed)
		t.Focused.SelectSelector = t.Focused.SelectSelector.Foreground(cPink)
		t.Focused.Option = t.Focused.Option.Foreground(cText)
		t.Focused.SelectedOption = t.Focused.SelectedOption.Foreground(cMint)
		t.Focused.FocusedButton = t.Focused.FocusedButton.Foreground(cOnAccent).Background(cPurple)
		t.Focused.BlurredButton = t.Focused.BlurredButton.Foreground(cText).Background(cFaint)
		t.Focused.TextInput.Cursor = t.Focused.TextInput.Cursor.Foreground(cMint)
		t.Focused.TextInput.Placeholder = t.Focused.TextInput.Placeholder.Foreground(cFaint)
		t.Focused.TextInput.Prompt = t.Focused.TextInput.Prompt.Foreground(cPink)
		t.Blurred = t.Focused
		t.Blurred.Base = t.Focused.Base.BorderStyle(lipgloss.HiddenBorder())
		t.Group.Title, t.Group.Description = t.Focused.Title, t.Focused.Description
		return t
	})
}
