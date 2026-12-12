package ui

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"interzone/internal/catalog"
	"interzone/internal/config"
)

// ── Components ─────────────────────────────────────────────────────
//
// The list to pick from; enter moves on to Settings.

type componentsScreen struct {
	cfg       *config.Config
	selected  map[string]bool
	cat       int
	cursor    int
	offset    int
	filter    textinput.Model
	filtering bool

	saver *presetSaver
}

func newComponentsScreen() *componentsScreen {
	in := textinput.New()
	in.Prompt = "/ "
	in.PromptStyle = sAccent
	in.Placeholder = "search every component…"
	in.PlaceholderStyle = sFaint
	return &componentsScreen{filter: in}
}

func (s *componentsScreen) name() string { return "Components" }
func (s *componentsScreen) title() string {
	if s.saver != nil {
		return "Save as a preset"
	}
	return "Pick what you want on your server"
}
func (s *componentsScreen) typing() bool {
	if s.saver != nil {
		return s.saver.form.typing()
	}
	return s.filtering
}
func (s *componentsScreen) handlesEsc() bool { return s.saver != nil }
func (s *componentsScreen) activeForm() *form {
	if s.saver != nil {
		return s.saver.form
	}
	return nil
}

func (s *componentsScreen) keys() [][2]string {
	if s.saver != nil {
		return s.saver.keys()
	}
	if s.filtering {
		return [][2]string{{"type", "search"}, {"↑↓", "move"}, {"space", "toggle"}, {"enter", "done"}}
	}
	return [][2]string{{"←→", "category"}, {"↑↓", "move"}, {"space", "toggle"}, {"/", "search"}, {"p", "save as preset"}, {"enter", "next"}}
}

func (s *componentsScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.saver = nil
	s.selected = map[string]bool{}
	for k, v := range c.Components {
		s.selected[k] = v
	}
	return nil
}

func (s *componentsScreen) leave(c *config.Config) {
	c.Components = s.selected
	c.FillGenerated()
}

// items returns what the list currently shows: a category, or search results.
func (s *componentsScreen) items() []catalog.Component {
	var out []catalog.Component
	q := strings.ToLower(strings.TrimSpace(s.filter.Value()))
	for _, c := range catalog.Components {
		if q != "" {
			if strings.Contains(strings.ToLower(c.Name+" "+c.Description+" "+c.Category), q) {
				out = append(out, c)
			}
		} else if c.Category == catalog.Categories[s.cat] {
			out = append(out, c)
		}
	}
	return out
}

func (s *componentsScreen) available(c catalog.Component) bool {
	return c.Supports(s.cfg.Homeserver)
}

// toggles reports whether c can be ticked or unticked now.
func (s *componentsScreen) toggles(c catalog.Component) bool {
	return s.available(c) && s.cfg.Locked(c.ID) == ""
}

func (s *componentsScreen) update(msg tea.Msg) tea.Cmd {
	if s.saver != nil {
		cmd, done := s.saver.update(s.cfg, msg)
		if done {
			s.saver = nil
		}
		return cmd
	}
	k, ok := msg.(tea.KeyMsg)
	if !ok {
		return nil
	}
	items := s.items()
	switch k.String() {
	case "up": // not ctrl+k: that's Go-to, everywhere
		s.cursor = max(0, s.cursor-1)
		return nil
	case "down", "ctrl+j":
		s.cursor = max(0, min(len(items)-1, s.cursor+1))
		return nil
	case " ", "ctrl+@":
		if s.cursor >= 0 && s.cursor < len(items) {
			it := items[s.cursor]
			if s.toggles(it) {
				s.selected[it.ID] = !s.selected[it.ID]
			}
		}
		return nil
	}
	if s.filtering {
		switch k.String() {
		case "enter", "esc":
			s.filtering = false
			s.filter.Blur()
			if k.String() == "esc" {
				s.filter.SetValue("")
				s.cursor = 0
			}
			return nil
		}
		var cmd tea.Cmd
		s.filter, cmd = s.filter.Update(msg)
		s.cursor = 0
		return cmd
	}
	switch k.String() {
	case "esc":
		s.filter.SetValue("")
		s.cursor, s.offset = 0, 0
	case "left", "h", "shift+tab":
		s.filter.SetValue("")
		s.cat = (s.cat + len(catalog.Categories) - 1) % len(catalog.Categories)
		s.cursor, s.offset = 0, 0
	case "right", "l", "tab":
		s.filter.SetValue("")
		s.cat = (s.cat + 1) % len(catalog.Categories)
		s.cursor, s.offset = 0, 0
	case "k":
		s.cursor = max(0, s.cursor-1)
	case "j":
		s.cursor = max(0, min(len(items)-1, s.cursor+1))
	case "p":
		s.leave(s.cfg)
		p, ok := currentPreset(s.cfg)
		s.saver = newPresetSaver(s.cfg, p, ok)
	case "/":
		s.filtering = true
		s.filter.SetValue("")
		return s.filter.Focus()
	case "enter":
		return func() tea.Msg { return formDoneMsg{} } // on to Settings
	}
	return nil
}

func (s *componentsScreen) view(w, h int) string {
	if s.saver != nil {
		return s.saver.view(w, h)
	}
	// Category tabs.
	var tabs []string
	for i, cat := range catalog.Categories {
		n, on := 0, 0
		for _, c := range catalog.Components {
			if c.Category == cat {
				n++
				if s.selected[c.ID] && s.available(c) {
					on++
				}
			}
		}
		label := cat + "  " + fmt.Sprintf("%d/%d", on, n)
		tab := sMuted.Padding(0, 2).Render(label)
		if i == s.cat && s.filter.Value() == "" {
			tab = lipgloss.NewStyle().Foreground(cOnAccent).Background(cPurple).Bold(true).Padding(0, 2).Render(label)
		}
		tabs = append(tabs, mark("cat:"+strconv.Itoa(i), tab))
	}

	count := 0
	for _, c := range catalog.Components {
		if s.selected[c.ID] && s.available(c) {
			count++
		}
	}
	total := badge(fmt.Sprintf("%d selected", count), cMint)

	top := tabStrip(tabs, s.cat, w-lipgloss.Width(total)-4)
	if s.filtering || s.filter.Value() != "" {
		top = s.filter.View()
	}
	top = mark("compfilter", top)
	top += strings.Repeat(" ", max(2, w-lipgloss.Width(top)-lipgloss.Width(total))) + total

	items := s.items()
	s.cursor = max(0, min(s.cursor, len(items)-1))
	listH := max(3, h-lipgloss.Height(top)-1)

	if len(items) == 0 {
		return top + "\n\n" + sMuted.Render("   nothing matches")
	}

	// Items are separated by a blank line and differ in height (the current
	// one shows its full description), so scroll by whole items.
	gap := 1 // the blank line between items
	if tight {
		gap = 0
	}
	blocks := make([]string, len(items))
	for i, it := range items {
		blocks[i] = markRow("comp:"+strconv.Itoa(i), s.row(it, i, i == s.cursor, w), w)
	}
	used := func(from, to int) int {
		n := 0
		for i := from; i <= to; i++ {
			n += lipgloss.Height(blocks[i]) + gap
		}
		return n - gap
	}
	s.offset = min(s.offset, s.cursor)
	for s.offset < s.cursor && used(s.offset, s.cursor) > listH {
		s.offset++
	}
	var rows []string
	n := 0
	for i := s.offset; i < len(items); i++ {
		bh := lipgloss.Height(blocks[i])
		if n > 0 && n+bh+gap > listH {
			break
		}
		if n > 0 && gap > 0 {
			rows = append(rows, "")
			n++
		}
		rows = append(rows, blocks[i])
		n += bh
	}
	list := strings.Join(rows, "\n")
	if s.offset > 0 {
		list = sFaint.Render("   ▲ more") + "\n" + list
	}
	if tight {
		return top + "\n" + list
	}
	return top + "\n\n" + list
}

// tabStrip fits the tabs on one line, keeping the current tab visible and
// marking hidden ones with arrows.
func tabStrip(tabs []string, cur, w int) string {
	lo, hi := cur, cur+1
	width := lipgloss.Width(tabs[cur]) + 4
	for {
		grew := false
		if hi < len(tabs) && width+lipgloss.Width(tabs[hi]) <= w {
			width += lipgloss.Width(tabs[hi])
			hi++
			grew = true
		}
		if lo > 0 && width+lipgloss.Width(tabs[lo-1]) <= w {
			lo--
			width += lipgloss.Width(tabs[lo])
			grew = true
		}
		if !grew {
			break
		}
	}
	left, right := "  ", "  "
	if lo > 0 {
		left = mark("key:←", sAccent.Render("‹ "))
	}
	if hi < len(tabs) {
		right = mark("key:→", sAccent.Render(" ›"))
	}
	return left + strings.Join(tabs[lo:hi], "") + right
}

// row renders one component: a name line with tags and a description.
// The current one is a card with its full description, DNS name and docs.
func (s *componentsScreen) row(c catalog.Component, i int, cur bool, w int) string {
	box := sFaint.Render("○")
	if s.selected[c.ID] {
		box = sGood.Render("●")
	}
	style := lipgloss.NewStyle().Foreground(cText)
	var tags []string
	if !s.available(c) {
		box = sFaint.Render("⊘")
		style = sFaint
		var only []string
		for _, h := range c.Homeservers {
			only = append(only, homeserverName(h))
		}
		tags = append(tags, tagChip(strings.Join(only, " or ")+" only", cMuted))
	}
	locked := s.available(c) && s.cfg.Locked(c.ID) != ""
	if locked {
		tags = append(tags, tagChip("locked", cAmber))
	}
	if c.Status != "" {
		tags = append(tags, tagChip(c.Status, cAmber))
	}
	if c.Suggested && s.available(c) {
		tags = append(tags, tagChip("suggested", cMint))
	}
	if len(c.Fields) > 0 && s.available(c) {
		tags = append(tags, tagChip("needs settings", cPink))
	}
	if s.filter.Value() != "" {
		tags = append(tags, tagChip(c.Category, cMuted))
	}
	tagLine := strings.Join(tags, " ")
	boxMark := mark("compbox:"+strconv.Itoa(i), box)

	if !cur {
		line := "  " + boxMark + "  " + style.Render(c.Name) // in line with the card's
		if len(tags) > 0 && lipgloss.Width(line+"   "+tagLine) <= w {
			line += "   " + tagLine
			tagLine = ""
		}
		desc := "     "
		if tagLine != "" { // too narrow to follow the name: they lead the next line
			desc += tagLine + " "
		}
		return truncateANSI(line, w) + "\n" + desc + sFaint.Render(truncate(c.Description, w-lipgloss.Width(desc)))
	}

	// The current one: a card with everything about it.
	cw := min(w, maxFormWidth)
	inner := cw - 4
	head := boxMark + "  " + gradient(truncate(c.Name, inner-3))
	if !s.available(c) {
		head = boxMark + "  " + sFaint.Render(truncate(c.Name, inner-3))
	}
	lines := []string{head}
	if len(tags) > 0 && lipgloss.Width(head+"   "+tagLine) <= inner {
		lines[0] += "   " + tagLine
	} else if len(tags) > 0 {
		lines = append(lines, truncateANSI("   "+tagLine, inner))
	}
	if tight { // keyboard up: one line, no DNS or docs
		lines = append(lines, "   "+sSub.Render(truncate(c.Description, inner-3)))
		return picked(lines, cw)
	}
	for _, l := range strings.Split(sSub.Width(inner-3).Render(c.Description), "\n") {
		lines = append(lines, "   "+l)
	}
	if locked {
		for _, l := range strings.Split(sWarn.Width(inner-3).Render(s.cfg.Locked(c.ID)), "\n") {
			lines = append(lines, "   "+l)
		}
	}
	var meta []string
	if c.Subdomain != "" {
		meta = append(meta, sMuted.Render("DNS ")+sPink.Render(c.Subdomain+".<domain>"))
	}
	if c.Doc != "" {
		meta = append(meta, sFaint.Render("docs/"+c.Doc))
	}
	if len(meta) > 0 {
		lines = append(lines, "", "   "+strings.Join(meta, sFaint.Render("   ·   ")))
	}
	return picked(lines, cw)
}

// ── Settings ───────────────────────────────────────────────────────
//
// What the picked components (and the admin account) need on the left,
// and the hand-written extra vars, one box per component, on the right.
// tab runs off the end of one side onto the other.

type settingsScreen struct {
	form  *form
	adv   *form             // Advanced: the extra vars
	right bool              // the keys go to adv
	plain bool              // adv is one box of plain text, not one per role
	vars  map[string]string // form key → vars.yml variable
	extra []config.ExtraGroup
	cfg   *config.Config
}

func (s *settingsScreen) name() string  { return "Settings" }
func (s *settingsScreen) title() string { return "Fill in the details" }
func (s *settingsScreen) typing() bool  { return s.activeForm().typing() }
func (s *settingsScreen) activeForm() *form {
	if s.right {
		return s.adv
	}
	return s.form
}
func (s *settingsScreen) keys() [][2]string {
	if c := s.activeForm().current(); c != nil && c.kind == fArea {
		k := [][2]string{{"enter", "new line"}, {"tab", "leave box"}, {"ctrl+n", "next step"}}
		if s.right {
			k = append(k, [2]string{"ctrl+o", s.plainLabel()})
		}
		return k
	}
	return [][2]string{{"tab/↑↓", "move"}, {"space", "toggle"}, {"ctrl+r", "reveal secrets"}, {"enter", "next"}}
}

func (s *settingsScreen) enter(c *config.Config) tea.Cmd {
	c.FillGenerated()
	var fields []*field
	switch c.Homeserver {
	case "synapse", "dendrite":
		u := textField("admin.user", "Admin username", c.AdminUser, "admin", "Created automatically after install.")
		u.section = "Your admin account"
		fields = append(fields, u, secretField("admin.pass", "Admin password", c.AdminPassword, "Generated for you. Press ctrl+r to see it."))
	case "continuwuity", "tuwunel":
		t := secretField("admin.pass", "Registration token", c.AdminPassword,
			"Use this token in any client to register your first account.")
		t.section = "Your admin account"
		fields = append(fields, t)
	}

	s.vars = map[string]string{}
	for _, comp := range catalog.Components {
		if !c.Enabled(comp) || len(comp.Fields) == 0 {
			continue
		}
		for i, f := range comp.Fields {
			key := comp.ID + "." + f.Var
			s.vars[key] = f.Var
			v := c.Values[f.Var]
			var fl *field
			switch f.Kind {
			case catalog.Bool:
				fl = toggleField(key, f.Label, v == "true", f.Help)
			case catalog.Secret, catalog.Hex64:
				fl = secretField(key, f.Label, v, f.Help)
			case catalog.YAML:
				fl = areaField(key, f.Label, v, f.Help)
			case catalog.List:
				fl = textField(key, f.Label, v, "comma, separated, values", f.Help)
			default:
				fl = textField(key, f.Label, v, f.Default, f.Help)
			}
			fl.required = f.Required
			if f.ShowIf != "" {
				dep := comp.ID + "." + f.ShowIf
				fl.hidden = func() bool { return s.form.value(dep) != "true" }
			}
			if i == 0 {
				fl.section = comp.Name
			}
			fields = append(fields, fl)
		}
	}
	first := true
	for _, comp := range catalog.Components {
		hv := comp.HostVar()
		if !c.Enabled(comp) || hv == "" {
			continue
		}
		def := comp.Subdomain + "." + c.Domain
		key := "host." + comp.ID
		s.vars[key] = hv
		fl := textField(key, comp.Name, c.Values[hv], def, "Default "+def+". Leave empty to keep it, or type any hostname pointed at the server.")
		if first {
			fl.section, first = "Addresses", false
		}
		fields = append(fields, fl)
	}
	s.form = newForm(fields...)

	s.cfg = c
	s.buildAdv()
	s.side(false)
	return nil
}

// buildAdv makes the Advanced form from the config's extra vars: a box
// per playbook role holding some, or all of them as plain text.
func (s *settingsScreen) buildAdv() {
	s.extra = []config.ExtraGroup{{Name: "Extra vars.yml lines", Text: strings.TrimSpace(s.cfg.ExtraYAML)}}
	if !s.plain {
		s.extra = s.cfg.ExtraGroups()
	}
	var boxes []*field
	for i, g := range s.extra {
		help := "Extra vars.yml lines for " + g.Name + " from the MDAD docs, written at the end of vars.yml as-is. They win over interzone's own."
		if s.plain || g.Name == "Other" {
			help = "Anything from the MDAD docs, written at the end of vars.yml as-is. They win over interzone's own; " +
				"ctrl+o sorts them by component."
		}
		b := areaField("extra."+strconv.Itoa(i), g.Name, g.Text, help)
		if i == 0 {
			b.section = "Advanced"
		}
		boxes = append(boxes, b)
	}
	s.adv = newForm(boxes...)
}

// togglePlain switches Advanced between a box per component and plain text.
func (s *settingsScreen) togglePlain() {
	s.saveExtra(s.cfg)
	s.plain = !s.plain
	s.buildAdv()
	s.side(s.right)
}

func (s *settingsScreen) saveExtra(c *config.Config) {
	for i := range s.extra {
		s.extra[i].Text = s.adv.value("extra." + strconv.Itoa(i))
	}
	c.ExtraYAML = config.JoinExtra(s.extra)
}

func (s *settingsScreen) plainLabel() string {
	if s.plain {
		return "by component"
	}
	return "plain text"
}

// side gives the keys to the left (false) or right form, entering it at
// its last field when coming back from the right.
func (s *settingsScreen) side(right bool) {
	from, to := s.form, s.adv
	if !right {
		from, to = to, from
	}
	if c := from.current(); c != nil {
		c.input.Blur()
		c.area.Blur()
	}
	from.focus = -1
	if to.current() == nil {
		if right {
			to.move(1)
		} else {
			to.focus = len(to.fields)
			to.move(-1)
		}
	}
	s.right = right
}

func (s *settingsScreen) leave(c *config.Config) {
	f := s.form
	if fl := f.get("admin.user"); fl != nil {
		c.AdminUser = fl.Value()
	}
	if fl := f.get("admin.pass"); fl != nil {
		c.AdminPassword = fl.Value()
	}
	for key, v := range s.vars {
		c.Values[v] = f.value(key)
	}
	s.saveExtra(c)
}

func (s *settingsScreen) update(msg tea.Msg) tea.Cmd {
	f := s.activeForm()
	if k, ok := msg.(tea.KeyMsg); ok {
		c := f.current()
		switch {
		case k.String() == "ctrl+o":
			s.togglePlain()
			return nil
		case !s.right && f.atEdge(1) && (k.String() == "tab" || k.String() == "enter" && c != nil && c.kind != fArea):
			s.side(true)
			return nil
		case s.right && f.atEdge(-1) && k.String() == "shift+tab":
			s.side(false)
			return nil
		}
	}
	return f.Update(msg)
}

func (s *settingsScreen) click(id string) (tea.Cmd, bool) {
	switch id {
	case "settings:plain":
		s.togglePlain()
		return nil, true
	case "settings:left", "settings:right":
		s.side(id == "settings:right")
		return nil, true
	}
	for _, f := range []*form{s.form, s.adv} {
		if strings.HasPrefix(id, f.id) {
			s.side(f == s.adv)
			return f.click(id)
		}
	}
	return nil, false
}

// splitWidth is the narrowest the two sides are shown side by side.
const splitWidth = 80

func (s *settingsScreen) view(w, h int) string {
	if w < splitWidth { // one side at a time, with tabs to switch
		tab := func(id, name string, on bool) string {
			if on {
				return mark(id, lipgloss.NewStyle().Foreground(cOnAccent).Background(cPurple).Bold(true).Padding(0, 1).Render(name))
			}
			return mark(id, sMuted.Padding(0, 1).Render(name))
		}
		head := tab("settings:left", "Details", !s.right) + " " + tab("settings:right", "Advanced", s.right)
		if s.right {
			return head + "\n\n" + s.advView(w, h-2)
		}
		return head + "\n\n" + s.form.View(w, h-2)
	}
	lw := (w - 3) / 2
	left := lipgloss.NewStyle().Width(lw).Render(s.form.View(lw, h))
	right := lipgloss.NewStyle().Width(w - lw - 3).Render(s.advView(w-lw-3, h))
	bar := strings.TrimRight(strings.Repeat(" "+sFaint.Render("│")+" \n", h), "\n")
	return lipgloss.JoinHorizontal(lipgloss.Top, left, bar, right)
}

// advView is the Advanced form under its plain-text/by-component button.
func (s *settingsScreen) advView(w, h int) string {
	button := mark("settings:plain", sAccent.Render("⇄ ")+sMuted.Render("show as "+s.plainLabel())+sFaint.Render("  ctrl+o"))
	if s.plain { // the one box takes all the height the rest leaves
		a := &s.adv.fields[0].area
		a.MaxHeight = 0
		a.SetHeight(1)
		used := strings.Count(s.adv.View(w, 1<<16), "\n") + 1
		a.SetHeight(max(3, h-1-used+1))
	}
	return button + "\n" + s.adv.View(w, h-1)
}
