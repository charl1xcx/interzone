package ui

import (
	"context"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// simpleBase is what Simple mode's screens share: the admin login, a
// short Huh form at a time, and a load or a change on the server with a
// spinner while it runs.
type simpleBase struct {
	cfg   *config.Config
	login deploy.AdminLogin
	gen   int // of the last load, so an older one is dropped
	busy  bool
	spin  spinner.Model

	form *huh.Form
	step string // which form is showing; "menu" is the screen's first
	pass string // the login form's password

	done, who, password string // the last change, and a new password for who
	err                 error
}

// simpleMsg is a load's data or a change's result, for the screen named to.
type simpleMsg struct {
	to                  string
	gen                 int // a load's; 0 for a change
	data                any
	done, who, password string
	token               string
	err                 error
}

func (m simpleMsg) owner() string { return m.to }

func (b *simpleBase) begin(c *config.Config) {
	b.cfg = c
	b.login = deploy.AdminLogin{User: c.AdminUser, Password: c.AdminPassword, Token: c.AdminToken}
	b.done, b.password, b.err = "", "", nil
}

func (b *simpleBase) leave(*config.Config) {}
func (b *simpleBase) tool()                {}
func (b *simpleBase) handlesEsc() bool     { return b.step != "menu" }
func (b *simpleBase) setCompact(bool)      {}
func (b *simpleBase) keys() [][2]string    { return [][2]string{{"↑↓", "choose"}, {"enter", "next"}} }

func (b *simpleBase) load(to string, fn func(context.Context, *config.Config, *deploy.AdminLogin) (any, error)) tea.Cmd {
	b.busy = true
	b.gen++
	cfg, login, gen := *b.cfg.Clone(), b.login, b.gen
	return tea.Batch(b.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		data, err := fn(ctx, &cfg, &login)
		return simpleMsg{to: to, gen: gen, data: data, token: login.Token, err: err}
	})
}

// change runs fn; done (and a new password for who) is shown when it worked.
func (b *simpleBase) change(to, done, who, password string, fn func(context.Context, *config.Config, *deploy.AdminLogin) error) tea.Cmd {
	b.busy, b.done, b.password, b.err = true, "", "", nil
	cfg, login := *b.cfg.Clone(), b.login
	return tea.Batch(b.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		err := fn(ctx, &cfg, &login)
		return simpleMsg{to: to, done: done, who: who, password: password, token: login.Token, err: err}
	})
}

// result takes in what a load or change brought back. It reports false
// when the screen has nothing more to do with it: an old load, an error,
// or a login to ask for (cmd puts up its form).
func (b *simpleBase) result(m simpleMsg) (cmd tea.Cmd, use bool) {
	if m.gen != 0 && m.gen != b.gen {
		return nil, false
	}
	b.busy = false
	b.login.Token = m.token
	if b.cfg.AdminToken != m.token {
		b.cfg.AdminToken = m.token
		_ = b.cfg.Save()
	}
	if _, bad := m.err.(deploy.ErrAdminLogin); bad && !deploy.UsesMAS(b.cfg) {
		return b.askLogin(), false
	}
	if b.err = m.err; m.err != nil {
		return nil, false
	}
	if m.gen == 0 {
		b.done, b.who, b.password = m.done, m.who, m.password
	}
	return nil, true
}

// show puts up a form; its fields write into the screen.
func (b *simpleBase) show(step string, fields ...huh.Field) tea.Cmd {
	b.step = step
	b.form = huh.NewForm(huh.NewGroup(fields...)).WithTheme(huhTheme()).WithShowHelp(false).WithWidth(60)
	return b.form.Init()
}

func (b *simpleBase) askLogin() tea.Cmd {
	b.login.User, b.pass = b.cfg.AdminUser, ""
	return b.show("login",
		huh.NewInput().Title("Your admin username").Value(&b.login.User),
		huh.NewInput().Title("Your password").Description("Used once to sign in; interzone keeps the session, not the password.").
			EchoMode(huh.EchoModePassword).Value(&b.pass))
}

// loggedIn takes the login form's answers; the screen loads again after.
func (b *simpleBase) loggedIn() {
	b.login.Password, b.login.Token, b.pass = b.pass, "", ""
	if b.cfg.AdminUser == "" && b.login.User != "" {
		b.cfg.AdminUser = b.login.User
		_ = b.cfg.Save()
	}
}

// formUpdate passes msg to the form, and reports when it's been filled in.
func (b *simpleBase) formUpdate(msg tea.Msg) (tea.Cmd, bool) {
	if sp, ok := msg.(spinner.TickMsg); ok {
		return spinning(b.busy, &b.spin, sp), false
	}
	if b.form == nil {
		return nil, false
	}
	f, cmd := b.form.Update(msg)
	b.form = f.(*huh.Form)
	return cmd, b.form.State == huh.StateCompleted
}

// status is the last error, or what was done, with a new password to
// hand over.
func (b *simpleBase) status(w int) string {
	out := ""
	if b.err != nil {
		out += "\n" + sBad.Render("Something went wrong: "+b.err.Error()) + "\n"
	}
	if b.done != "" {
		out += "\n" + sGood.Render("✓ "+b.done) + "\n"
		if b.password != "" {
			card := sTitle.Render(b.password) + "\n" + sMuted.Width(min(56, w-6)).Render(
				"Give this password to "+b.who+" in person or by a private message. It's shown only now; they can change it in their app.")
			out += sPanelFocus.Padding(0, 2).Render(card) + "\n"
		}
	}
	return out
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
