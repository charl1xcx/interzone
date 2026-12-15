package ui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Tokens ─────────────────────────────────────────────────────────
//
// The registration tokens people sign up to MAS with: how often each was
// used, until when it works, and the token interzone made for sign-up.
// New ones can be made, limited in uses or time, and any can be revoked
// and brought back.

type tokensMsg struct {
	server string
	gen    int
	list   []deploy.RegToken
	err    error
}

func (tokensMsg) owner() string { return "Tokens" }

type tokenOpMsg struct {
	info string
	err  error
}

func (tokenOpMsg) owner() string { return "Tokens" }

type tokensScreen struct {
	cfg     *config.Config
	server  string
	list    []deploy.RegToken
	loaded  bool
	cursor  int
	form    *form  // a new token
	confirm bool   // revoking or restoring the one under the cursor
	qr      bool   // Q: the token's invite as a QR code
	qrFor   string // i: the token just made, whose QR opens once it's listed
	style   qrStyle
	pngForm bool // the form is the PNG export's size
	narrow  bool

	busy bool
	gen  int
	err  error
	info string
	spin spinner.Model
}

func newTokensScreen() *tokensScreen { return &tokensScreen{spin: newSpinner()} }

func (s *tokensScreen) tool()                {}
func (s *tokensScreen) name() string         { return "Tokens" }
func (s *tokensScreen) title() string        { return "Sign-up tokens on " + s.cfg.Domain }
func (s *tokensScreen) typing() bool         { return s.form != nil && s.form.typing() }
func (s *tokensScreen) handlesEsc() bool     { return s.form != nil || s.confirm || s.qr }
func (s *tokensScreen) leave(*config.Config) {}
func (s *tokensScreen) setCompact(on bool)   { s.narrow = on }
func (s *tokensScreen) activeForm() *form    { return s.form }

func (s *tokensScreen) keys() [][2]string {
	switch {
	case s.form != nil:
		return [][2]string{{"tab/↑↓", "move"}, {"enter", "create"}, {"esc", "cancel"}}
	case s.confirm:
		return [][2]string{{"enter", "do it"}, {"esc", "cancel"}}
	case s.form != nil && s.pngForm:
		return [][2]string{{"←→", "choose"}, {"enter", "save the PNG"}, {"esc", "cancel"}}
	case s.qr:
		return [][2]string{{"c", qrPalettes[(s.style.palette+1)%len(qrPalettes)].name}, {"s", qrShapes[(s.style.shape+1)%len(qrShapes)]},
			{"l", map[bool]string{true: "no logo", false: "logo"}[s.style.logo]}, {"p", "save as PNG"}, {"↑↓", "another token"}, {"Q/esc", "close"}}
	}
	keys := [][2]string{{"↑↓", "select"}, {"n", "new"}, {"i", "invite one person"}}
	if t, ok := s.current(); ok {
		keys = append(keys, [2]string{"x", map[bool]string{true: "restore", false: "revoke"}[t.RevokedAt != nil]}, [2]string{"Q", "QR invite"})
	}
	return append(keys, [2]string{"r", "reload"})
}

func (s *tokensScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.form, s.confirm, s.info = nil, false, ""
	if srv := config.Active(); srv != s.server {
		s.server, s.list, s.loaded, s.cursor = srv, nil, false, 0
		if list, at, ok := loadCache[[]deploy.RegToken]("tokens"); ok {
			s.list, s.loaded = list, true // shown while the fresh list loads
			known(s.name(), at)
		}
	}
	if !deploy.UsesMAS(c) || s.loaded && fresh(s.name()) {
		return nil
	}
	return s.reload()
}

func (s *tokensScreen) reload() tea.Cmd {
	s.busy, s.err = true, nil
	s.gen++
	cfg, srv, gen := *s.cfg.Clone(), s.server, s.gen
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		list, err := deploy.ListTokens(ctx, &cfg)
		return tokensMsg{srv, gen, list, err}
	})
}

// do runs a change, then reloads the list.
func (s *tokensScreen) do(info string, fn func(ctx context.Context, c *config.Config) error) tea.Cmd {
	s.busy, s.err, s.info = true, nil, ""
	changeStarted(s.name())
	cfg := *s.cfg.Clone()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		return tokenOpMsg{info, fn(ctx, &cfg)}
	})
}

func (s *tokensScreen) current() (deploy.RegToken, bool) {
	if s.cursor < 0 || s.cursor >= len(s.list) {
		return deploy.RegToken{}, false
	}
	return s.list[s.cursor], true
}

func (s *tokensScreen) newForm() {
	tok := textField("token", "Token", config.RandomPassword(12), "", "What people type to sign up. Generated for you; change it if you like.")
	tok.required = true
	uses := textField("uses", "Uses", "", "unlimited", "How many accounts it can make. Empty for no limit.")
	days := textField("days", "Days", "", "never expires", "How many days it works for. Empty for no end.")
	s.form = newForm(tok, uses, days)
}

// create makes the token the form describes.
func (s *tokensScreen) create() tea.Cmd {
	tok := strings.TrimSpace(s.form.value("token"))
	num := func(key, what string) (int, bool) {
		v := strings.TrimSpace(s.form.value(key))
		if v == "" {
			return 0, true
		}
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			s.err = fmt.Errorf("%s should be a whole number above 0, or empty", what)
			return 0, false
		}
		return n, true
	}
	uses, ok1 := num("uses", "uses")
	days, ok2 := num("days", "days")
	if tok == "" || !ok1 || !ok2 {
		return nil
	}
	s.form = nil
	return s.do("token "+tok+" made", func(ctx context.Context, c *config.Config) error {
		return deploy.CreateToken(ctx, c, tok, uses, time.Duration(days)*24*time.Hour)
	})
}

func (s *tokensScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case tokensMsg:
		if m.server != s.server || m.gen != s.gen {
			return nil
		}
		s.busy, s.err = false, m.err
		if m.err == nil {
			noteFetched(s.name())
			saveCache("tokens", m.list)
			s.list, s.loaded = m.list, true
			s.cursor = min(s.cursor, max(0, len(s.list)-1))
			if i := slices.IndexFunc(s.list, func(t deploy.RegToken) bool { return t.Token == s.qrFor }); i >= 0 {
				s.cursor = i
				s.openQR()
			}
			s.qrFor = ""
		}
		return nil
	case tokenOpMsg:
		s.busy = false
		if m.err != nil {
			s.err = m.err
			return nil
		}
		s.info = "✓ " + m.info
		return s.reload()
	case spinner.TickMsg:
		return spinning(s.busy, &s.spin, m)
	case formDoneMsg:
		if s.form != nil && s.pngForm {
			return s.savePNG()
		}
		if s.form != nil {
			return s.create()
		}
		return nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if s.form != nil {
		if k.String() == "esc" {
			s.form, s.pngForm = nil, false
			return nil
		}
		return s.form.Update(msg)
	}
	if s.confirm {
		t, ok := s.current()
		switch k.String() {
		case "enter", "y":
			s.confirm = false
			if ok {
				revoke := t.RevokedAt == nil
				info := map[bool]string{true: "token " + t.Token + " revoked", false: "token " + t.Token + " works again"}[revoke]
				return s.do(info, func(ctx context.Context, c *config.Config) error {
					return deploy.RevokeToken(ctx, c, t.Token, revoke)
				})
			}
		case "esc", "n":
			s.confirm = false
		default:
			if next := cursorKey(k.String(), s.cursor, len(s.list)); next != s.cursor { // moving away cancels
				s.confirm, s.cursor = false, next
			}
		}
		return nil
	}
	s.cursor = cursorKey(k.String(), s.cursor, len(s.list))
	if s.qr {
		switch k.String() {
		case "Q", "esc":
			s.qr = false
		case "c":
			s.style.palette = (s.style.palette + 1) % len(qrPalettes)
		case "s":
			s.style.shape = (s.style.shape + 1) % len(qrShapes)
		case "l":
			s.style.logo = !s.style.logo
		case "p":
			s.pngForm, s.err, s.info = true, nil, ""
			size := choiceField("size", "Width", []string{"512", "1024", "2048", "4096", "custom"},
				[]string{"512 px", "1024 px", "2048 px", "4096 px", "other"}, "2048", "The card is half as tall again as it is wide.")
			px := textField("px", "Pixels wide", "", "e.g. 3000", "From 256 to 8192.")
			px.hidden = func() bool { return size.choices[size.choice] != "custom" }
			s.form = newForm(size, px)
		}
		saveViewPrefs(map[string]int{"qr.palette": s.style.palette, "qr.shape": s.style.shape, "qr.logo": map[bool]int{true: 1}[s.style.logo]})
		return nil
	}
	if k.String() == "Q" && len(s.list) > 0 {
		s.openQR()
		return nil
	}
	if s.busy || !deploy.UsesMAS(s.cfg) {
		return nil
	}
	switch k.String() {
	case "r":
		return s.reload()
	case "n":
		s.err, s.info = nil, ""
		s.newForm()
	case "i": // an invite for one person, its QR at once
		tok := config.RandomPassword(12)
		s.err, s.info, s.qrFor = nil, "", tok
		return s.do("invite "+tok+" made: one sign-up, for a week", func(ctx context.Context, c *config.Config) error {
			return deploy.CreateToken(ctx, c, tok, 1, 7*24*time.Hour)
		})
	case "x":
		if _, ok := s.current(); ok {
			s.confirm = true
		}
	}
	return nil
}

func (s *tokensScreen) openQR() {
	p := viewPrefs()
	s.qr, s.style = true, qrStyle{pref(p, "qr.palette", len(qrPalettes)), pref(p, "qr.shape", len(qrShapes)), p["qr.logo"] == 1}
}

func (s *tokensScreen) pickRow(id string) bool {
	_, _, ok := rowClick(id, "row:", &s.cursor, len(s.list))
	return ok
}
func (s *tokensScreen) rowKeys() string { return "x Q" }

func (s *tokensScreen) click(id string) (tea.Cmd, bool) {
	if s.form != nil || s.confirm || s.busy {
		return nil, false
	}
	return listClick(id, &s.cursor, len(s.list), s.update)
}

func (s *tokensScreen) view(w, h int) string {
	if !deploy.UsesMAS(s.cfg) {
		return sMuted.Width(min(w, 70)).Render("Sign-up tokens belong to the Matrix Authentication Service, which this server doesn't use. Synapse with MAS has them; turn MAS on in the setup to use them.")
	}
	if s.form != nil {
		head := sSub.Render("A new sign-up token") + "\n"
		if s.pngForm {
			head = sSub.Render("Save the invite as a PNG") + sMuted.Render("  "+s.style.pal().name+", "+s.style.shapeName()+map[bool]string{true: ", with the logo"}[s.style.logo]) + "\n"
		}
		if s.err != nil {
			head += sBad.Render("✗ "+s.err.Error()) + "\n"
		}
		return head + "\n" + s.form.View(w, h-3)
	}
	top := s.status(w)
	foot := s.footer(w)
	if !s.loaded {
		return top + "\n\n" + foot
	}
	listH := max(3, h-lipgloss.Height(top)-lipgloss.Height(foot)-4)
	var body string
	t, picked := s.current()
	switch {
	case s.qr && picked:
		body = s.qrView(t, w, listH)
	case len(s.list) == 0:
		body = emptyState(artKey, sMuted.Render("No tokens yet. ")+mark("key:n", keyChip("n")+sMuted.Render(" makes one.")), listH)
	case w >= 84 && !s.narrow:
		lw := max(min(56, w*9/20), w-62) // the card needs no more than 60
		card := ""
		if t, ok := s.current(); ok {
			card = s.card(t, w-lw-2)
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(lw+2).Render(s.listView(lw, listH, false)), card)
	default:
		body = s.listView(w, listH, true)
	}
	out := top + "\n\n" + body
	if foot != "" {
		out += "\n\n" + foot
	}
	return out
}

// qrView is Q's invite, the printable card's on screen: the code installs
// an app from the mirror, then the server's name and the token sign up.
func (s *tokensScreen) qrView(t deploy.RegToken, w, h int) string {
	code, err := qrTerm(appsPage, s.cfg.Domain, s.style, animT()*0.004, h)
	if err != nil {
		return sBad.Render("✗ " + err.Error())
	}
	lines := []string{
		sSub.Render("Join " + s.cfg.Domain), "",
		sMuted.Render("1  Scan the code to install an app:"), "   " + sAccent.Render(appsPage), "",
		sMuted.Render("2  In the app, enter the server:"), "   " + sTitle.Render(s.cfg.Domain), "",
		sMuted.Render("3  Sign up with the token:"), "   " + gradient(t.Token),
	}
	if state := t.State(time.Now()); state != "active" {
		lines = append(lines, "", sWarn.Render("This token is "+state+": it won't sign anyone up."))
	} else if !s.cfg.RegistrationOpen() {
		lines = append(lines, "", sWarn.Render("Sign-up is closed: open it on Manage first."))
	}
	lines = append(lines, "", sMuted.Render("Style  ")+sTitle.Render(s.style.pal().name)+sMuted.Render(" · "+s.style.shapeName()+map[bool]string{true: " · logo"}[s.style.logo]),
		mark("key:c", keyChip("c")+" "+sMuted.Render("colour"))+"  "+mark("key:s", keyChip("s")+" "+sMuted.Render("shape"))+"  "+
			mark("key:l", keyChip("l")+" "+sMuted.Render("logo"))+"  "+mark("key:p", keyChip("p")+" "+sMuted.Render("PNG")))
	if s.style.shapeName() != "square" && lipgloss.Height(code) < 30 { // drawn in half blocks: no room for shapes
		lines = append(lines, sFaint.Render("A taller window shows the shape."))
	}
	if seal := sealLines(s.cfg.Domain); seal != nil && w >= lipgloss.Width(code)+44 && len(lines)+len(seal) < h {
		lines = append(append(seal, ""), lines...)
	}
	text := strings.Join(lines, "\n")
	if w < lipgloss.Width(code)+44 {
		return code + "\n\n" + text
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, code, "   ", text)
}

func (s *tokensScreen) animating() bool { return s.qr && s.form == nil } // the foil shimmers

// savePNG writes the invite card at the width the form asks for.
func (s *tokensScreen) savePNG() tea.Cmd {
	w := s.form.value("size")
	if w == "custom" {
		w = strings.TrimSpace(s.form.value("px"))
	}
	px, err := strconv.Atoi(w)
	if err != nil || px < 256 || px > 8192 {
		s.err = fmt.Errorf("the width should be a number of pixels from 256 to 8192")
		return nil
	}
	s.form, s.pngForm = nil, false
	t, _ := s.current()
	st, domain := s.style, s.cfg.Domain
	return func() tea.Msg {
		home, err := os.UserHomeDir()
		if err != nil {
			return failNoteMsg("✗ " + err.Error())
		}
		path := filepath.Join(home, fmt.Sprintf("interzone-invite-%s-%s-%d.png", domain, strings.ReplaceAll(st.pal().name, " ", "-"), px))
		if err := writeQRCard(path, appsPage, domain, t.Token, st, px); err != nil {
			return failNoteMsg("✗ saving the PNG: " + err.Error())
		}
		return noteMsg("✓ saved " + path)
	}
}

// status says whether tokens do anything right now.
func (s *tokensScreen) status(w int) string {
	line := sWarn.Render("○ Sign-up is closed") + sMuted.Render(", so tokens don't work until it's opened on Manage.")
	if s.cfg.RegistrationOpen() {
		line = sGood.Render("● Sign-up is open") + sMuted.Render(" to anyone with an active token.")
	}
	return lipgloss.NewStyle().Width(w).Render(line)
}

func (s *tokensScreen) footer(w int) string {
	var status string
	switch {
	case s.busy:
		status = s.spin.View() + sMuted.Render(" talking to MAS on the server…")
	case s.err != nil:
		status = sBad.Render("✗ " + s.err.Error())
	case s.info != "":
		status = sGood.Render(s.info)
	}
	t, ok := s.current()
	if !s.confirm || !ok {
		return status
	}
	if t.RevokedAt != nil {
		return confirmView(w, sWarn.Render("Let "+t.Token+" work again?"), "", confirmKeys("enter", "restore"))
	}
	return confirmView(w, sWarn.Render("Revoke "+t.Token+"?"),
		sSub.Render("Nobody can sign up with it any more; accounts made with it stay."), "", confirmKeys("enter", "revoke"))
}

func (s *tokensScreen) listView(w, h int, inline bool) string {
	if !inline || tight {
		cols := s.cols(w - colGap)
		row := func(i int) []string { return s.rowCells(s.list[i], cols, i == s.cursor) }
		return tableView(cols, "", len(s.list), row, s.cursor, h, w, func(i int) string { return "row:" + fmt.Sprint(i) })
	}
	var lines []string
	cur := 0
	for i, t := range s.list {
		id := "row:" + fmt.Sprint(i)
		if i == s.cursor {
			cur = len(lines)
			if inline && !tight {
				lines = append(lines, markLines(id, s.card(t, min(w, maxFormWidth))))
				continue
			}
			lines = append(lines, markRow(id, sAccent.Render("▌")+" "+s.rowLine(t, w-2, true), w))
			continue
		}
		lines = append(lines, markRow(id, "  "+s.rowLine(t, w-2, false), w))
	}
	return windowAround(strings.Join(lines, "\n"), cur, h)
}

// stateDot is a dot for whether a token works.
func stateDot(state string) string {
	if state == "active" {
		return sGood.Render("●")
	}
	return sFaint.Render("⊘")
}

func (s *tokensScreen) cols(w int) []col {
	return fitCols(w, "", col{title: "token"}, col{title: "used", w: 9, right: true}, col{title: "state", w: 8}, col{title: "expires", w: 10})
}

func (s *tokensScreen) rowCells(t deploy.RegToken, cols []col, on bool) []string {
	state := t.State(time.Now())
	name := lipgloss.NewStyle().Foreground(cText)
	if on {
		name = sTitle
	}
	if state != "active" {
		name = sFaint
	}
	var tags string
	if t.Token == s.cfg.SignupToken {
		tags = " " + tagChip("interzone", cPink)
	}
	st, expires := sGood.Render(state), sFaint.Render("never")
	if state != "active" {
		st = sFaint.Render(state)
	}
	if t.ExpiresAt != nil {
		expires = sMuted.Render(t.ExpiresAt.Local().Format("2006-01-02"))
	}
	return []string{stateDot(state) + "  " + name.Render(truncate(t.Token, max(4, cols[0].w-3-lipgloss.Width(tags)))) + tags,
		sMuted.Render(tokenUses(t)), st, expires}
}

func (s *tokensScreen) rowLine(t deploy.RegToken, w int, on bool) string {
	cols := s.cols(w)
	return cells(cols, s.rowCells(t, cols, on)...)
}

// tokenUses is how much of a token has been used.
func tokenUses(t deploy.RegToken) string {
	if t.UsageLimit == nil {
		return fmt.Sprintf("%d used", t.TimesUsed)
	}
	return fmt.Sprintf("%d/%d used", t.TimesUsed, *t.UsageLimit)
}

func (s *tokensScreen) card(t deploy.RegToken, w int) string {
	inner := w - 4
	state := t.State(time.Now())
	head := stateDot(state) + "  " + gradient(truncate(t.Token, inner-4))
	if state != "active" {
		head = stateDot(state) + "  " + sFaint.Render(truncate(t.Token, inner-4)) + "  " + tagChip(state, cAmber)
	}
	lines := []string{head}
	if t.Token == s.cfg.SignupToken {
		lines = append(lines, "   "+sMuted.Render("the token interzone made for sign-up"))
	}
	lines = append(lines, "")
	kv := func(k, v string) { lines = append(lines, sMuted.Render(fmt.Sprintf("%-11s", k))+v) }
	limit := sFaint.Render("  no limit")
	if t.UsageLimit != nil {
		limit = sMuted.Render(fmt.Sprintf("  of %d", *t.UsageLimit))
	}
	kv("Used", sTitle.Render(fmt.Sprint(t.TimesUsed))+limit)
	last := sFaint.Render("never")
	if t.LastUsedAt != nil {
		last = sTitle.Render(ago(*t.LastUsedAt))
	}
	kv("Last used", last)
	kv("Made", sTitle.Render(t.CreatedAt.Local().Format("2006-01-02"))+sFaint.Render("  "+ago(t.CreatedAt)))
	expires := sFaint.Render("never")
	if t.ExpiresAt != nil {
		expires = sTitle.Render(t.ExpiresAt.Local().Format("2006-01-02 15:04"))
	}
	kv("Expires", expires)
	if t.RevokedAt != nil {
		kv("Revoked", sTitle.Render(t.RevokedAt.Local().Format("2006-01-02 15:04")))
	}
	lines = append(lines, "")
	act := map[bool]string{true: "restore", false: "revoke"}[t.RevokedAt != nil]
	lines = append(lines, mark("key:x", keyChip("x")+" "+sMuted.Render(act))+"   "+mark("key:n", keyChip("n")+" "+sMuted.Render("new token")))
	return picked(lines, w)
}
