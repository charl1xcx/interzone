package ui

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

type fieldKind int

const (
	fText fieldKind = iota
	fSecret
	fToggle
	fChoice
	fArea
)

type field struct {
	key     string
	label   string
	help    string
	kind    fieldKind
	section string // rendered as a heading above the field when set

	input   textinput.Model
	area    textarea.Model
	on      bool
	choices []string
	labels  []string // display labels for choices; defaults to choices
	choice  int

	required bool
	hidden   func() bool
	held     [2]time.Time // a "Type x to confirm" field's enter held: since, and the last repeat
	recalled int          // which past text alt+↑ put in, 0 the newest; -1 none (recall.go)
	// locked, when set, says why the field can't be changed; it's shown
	// in place of the help.
	locked string
}

// lock keeps the field as it is, saying why.
func (fl *field) lock(why string) {
	if why != "" {
		fl.locked, fl.help = why, why
	}
}

func (f *field) visible() bool { return f.hidden == nil || !f.hidden() }

func (f *field) Value() string {
	switch f.kind {
	case fToggle:
		if f.on {
			return "true"
		}
		return "false"
	case fChoice:
		return f.choices[f.choice]
	case fArea:
		return f.area.Value()
	default:
		return strings.TrimSpace(f.input.Value())
	}
}

func newInput(value, placeholder string, secret bool) textinput.Model {
	in := textinput.New()
	in.SetValue(value)
	in.Placeholder = placeholder
	in.Prompt = ""
	in.CharLimit = 4096
	inputStyles(&in, lipgloss.NewStyle(), lipgloss.NewStyle().Foreground(cText), lipgloss.NewStyle().Foreground(cFaint))
	cursorColor(&in, cPink)
	if secret {
		in.EchoMode = textinput.EchoPassword
		in.EchoCharacter = '•'
	}
	return in
}

func textField(key, label, value, placeholder, help string) *field {
	return &field{key: key, label: label, help: help, kind: fText, input: newInput(value, placeholder, false), recalled: -1}
}

func secretField(key, label, value, help string) *field {
	return &field{key: key, label: label, help: help, kind: fSecret, input: newInput(value, "", true)}
}

func toggleField(key, label string, on bool, help string) *field {
	return &field{key: key, label: label, help: help, kind: fToggle, on: on}
}

func choiceField(key, label string, choices, labels []string, value, help string) *field {
	if labels != nil && len(labels) != len(choices) {
		panic("choiceField " + key + ": the labels don't match the choices") // an unmatched one can't be picked
	}
	f := &field{key: key, label: label, help: help, kind: fChoice, choices: choices, labels: labels}
	for i, c := range choices {
		if c == value {
			f.choice = i
		}
	}
	return f
}

func areaField(key, label, value, help string) *field {
	ta := textarea.New()
	ta.SetValue(value)
	ta.ShowLineNumbers = false
	ta.Prompt = "│ "
	ta.CharLimit = 0
	ta.SetHeight(max(3, min(8, strings.Count(value, "\n")+2)))
	areaStyles(&ta, lipgloss.NewStyle().Foreground(cPurple), lipgloss.NewStyle().Foreground(cFaint),
		lipgloss.NewStyle().Foreground(cText), lipgloss.NewStyle().Foreground(cMuted))
	ta.Blur()
	return &field{key: key, label: label, help: help, kind: fArea, area: ta}
}

// form is a vertically scrolling list of fields.
type form struct {
	fields []*field
	focus  int
	reveal bool
	width  int
	id     string // prefix of its click zones
}

var formCount int

func newForm(fields ...*field) *form {
	formCount++
	f := &form{fields: fields, id: "form" + strconv.Itoa(formCount) + ":"}
	f.focus = -1
	f.move(1)
	return f
}

func (f *form) get(key string) *field {
	for _, fl := range f.fields {
		if fl.key == key {
			return fl
		}
	}
	return nil
}

func (f *form) value(key string) string {
	if fl := f.get(key); fl != nil {
		return fl.Value()
	}
	return ""
}

func (f *form) current() *field {
	if f.focus < 0 || f.focus >= len(f.fields) {
		return nil
	}
	return f.fields[f.focus]
}

// move shifts focus by dir to the next visible field; it reports false when
// it would run off either end.
func (f *form) move(dir int) bool {
	i := f.focus
	for {
		i += dir
		if i < 0 || i >= len(f.fields) {
			return false
		}
		if f.fields[i].visible() {
			break
		}
	}
	if c := f.current(); c != nil {
		c.input.Blur()
		c.area.Blur()
	}
	f.focus = i
	c := f.fields[i]
	switch c.kind {
	case fText, fSecret:
		c.input.Focus()
	case fArea:
		c.area.Focus()
	}
	return true
}

// atEdge reports whether no visible field follows the focus in direction dir.
func (f *form) atEdge(dir int) bool {
	for i := f.focus + dir; i >= 0 && i < len(f.fields); i += dir {
		if f.fields[i].visible() {
			return false
		}
	}
	return true
}

// typing reports whether the focused field consumes printable keys.
func (f *form) typing() bool {
	c := f.current()
	return c != nil && (c.kind == fText || c.kind == fSecret || c.kind == fArea)
}

type formDoneMsg struct{}

// Update handles navigation and editing. Pressing enter on the last field
// returns formDoneMsg so the screen can advance.
func (f *form) Update(msg tea.Msg) tea.Cmd {
	c := f.current()
	if c == nil {
		return nil
	}
	done := func() tea.Msg { return formDoneMsg{} }
	if k, ok := msg.(tea.KeyPressMsg); ok {
		if (c.kind == fText || c.kind == fArea) && c.locked == "" && k.String() == "alt+e" {
			return editorCmd(c)
		}
		if c.kind == fText && c.locked == "" && (k.String() == "alt+up" || k.String() == "alt+down") {
			c.recall(map[string]int{"alt+up": 1, "alt+down": -1}[k.String()])
			return nil
		}
		switch k.String() {
		case "tab":
			if !f.move(1) {
				f.keepRecall()
				return done
			}
			return nil
		case "shift+tab":
			f.move(-1)
			return nil
		case "ctrl+r":
			f.reveal = !f.reveal
			for _, fl := range f.fields {
				if fl.kind == fSecret {
					if f.reveal {
						fl.input.EchoMode = textinput.EchoNormal
					} else {
						fl.input.EchoMode = textinput.EchoPassword
					}
				}
			}
			return nil
		}
		if c.kind == fArea {
			// Enter adds a line inside the box; the arrows leave it once the
			// cursor is on its first or last line.
			switch k.String() {
			case "up":
				if c.area.Line() == 0 {
					f.move(-1)
					return nil
				}
			case "down":
				if c.area.Line() >= c.area.LineCount()-1 {
					f.move(1) // the last box stays put: the wheel sends ↓ too
					return nil
				}
			}
		} else {
			if k.String() == "enter" && c.holding() {
				return nil
			}
			switch k.String() {
			case "up":
				f.move(-1)
				return nil
			case "down", "enter":
				if !f.move(1) && k.String() == "enter" {
					f.keepRecall()
					return done
				}
				return nil
			}
		}
		if c.locked != "" {
			return nil
		}
		switch c.kind {
		case fToggle:
			if k.String() == "space" || k.String() == "x" || k.String() == "left" || k.String() == "right" {
				c.on = !c.on
			}
			return nil
		case fChoice:
			switch k.String() {
			case "left", "h":
				c.choice = (c.choice + len(c.choices) - 1) % len(c.choices)
			case "right", "l", "space":
				c.choice = (c.choice + 1) % len(c.choices)
			}
			return nil
		}
	}
	var cmd tea.Cmd
	if c.locked != "" {
		return nil
	}
	switch c.kind {
	case fText, fSecret:
		c.input, cmd = c.input.Update(msg)
	case fArea:
		c.area, cmd = c.area.Update(msg)
	}
	return cmd
}

// maxFormWidth keeps inputs and help text at a comfortable reading width.
const maxFormWidth = 96

// View renders the form inside height lines, scrolled so the focused field stays visible.
func (f *form) View(width, height int) string {
	width = min(width, maxFormWidth)
	height = max(height, 3) // callers pass what's left, which a tiny window makes negative
	f.width = width
	var lines []string
	focusStart, focusEnd := 0, 0
	first := true
	for i, fl := range f.fields {
		if !fl.visible() {
			continue
		}
		start := len(lines)
		switch {
		case fl.section != "" && tight:
			if !first {
				lines = append(lines, "")
				start = len(lines)
			}
			lines = append(lines, sectionHeading(fl.section, width))
		case fl.section != "":
			if !first {
				lines = append(lines, "", "")
				start = len(lines)
			}
			lines = append(lines, sectionHeading(fl.section, width), "")
		case !first && !tight:
			lines = append(lines, "")
		}
		first = false
		rendered := ""
		if tight && i != f.focus {
			rendered = f.summaryLine(fl, i, width)
		} else {
			rendered = f.renderField(fl, i, i == f.focus, width)
		}
		lines = append(lines, strings.Split(markLines(f.id+"f"+strconv.Itoa(i), rendered), "\n")...)
		if i == f.focus {
			focusStart, focusEnd = start, len(lines)
		}
	}
	if len(lines) <= height {
		return strings.Join(lines, "\n")
	}
	top := 0
	if focusEnd > height {
		top = focusEnd - height
	}
	if focusStart < top {
		top = focusStart
	}
	top = max(0, min(top, len(lines)-height))
	view := lines[top : top+height]
	if top > 0 {
		view[0] = mark(f.id+"up", sFaint.Render("  ▲ more above"))
	}
	if top+height < len(lines) {
		view[len(view)-1] = mark(f.id+"down", sFaint.Render("  ▼ more below"))
	}
	return strings.Join(view, "\n")
}

// summaryLine is a field on one line, for short screens: its label and
// value. Tapping it moves there.
func (f *form) summaryLine(fl *field, idx int, width int) string {
	label := fl.label
	if fl.required {
		label += "*"
	}
	var v string
	switch fl.kind {
	case fToggle:
		v = sFaint.Render("off")
		if fl.on {
			v = sGood.Render("on")
		}
	case fChoice:
		v = fl.choices[fl.choice]
		if fl.labels != nil {
			v = fl.labels[fl.choice]
		}
		v = sTitle.Render(v)
	case fSecret:
		v = sFaint.Render("••••••")
		if fl.input.Value() == "" {
			v = sFaint.Render("empty")
		}
	case fArea:
		v = sFaint.Render(fmt.Sprintf("%d lines", len(strings.Split(strings.TrimRight(fl.area.Value(), "\n"), "\n"))))
		if fl.area.Value() == "" {
			v = sFaint.Render("empty")
		}
	default:
		v = sTitle.Render(fl.input.Value())
		switch {
		case fl.input.Value() == "" && fl.required:
			v = sBad.Render("required")
		case fl.input.Value() == "":
			v = sFaint.Render("–")
		}
	}
	lw := min(lipgloss.Width(label)+2, max(8, width/2))
	return truncateANSI("   "+lipgloss.NewStyle().Width(lw).Render(sMuted.Render(truncate(label, lw-1)))+v, width)
}

// sectionHeading renders "◆ Title ───────" across the form.
func sectionHeading(title string, width int) string {
	head := sSection.Render("◆ " + title)
	rule := width - lipgloss.Width(head) - 1
	if rule < 3 {
		return head
	}
	return head + " " + sFaint.Render(strings.Repeat("─", rule))
}

func (f *form) renderField(fl *field, idx int, focused bool, width int) string {
	bar := "   "
	label := sMuted.Render(fl.label)
	prompt := sFaint.Render("› ")
	if focused {
		bar = sAccent.Render("▌") + "  "
		label = sTitle.Render(fl.label)
		prompt = sAccent.Render("› ")
	}
	if fl.locked != "" {
		label += "  " + tagChip("locked", cAmber)
	} else if fl.required {
		label += sPink.Render(" *")
	}
	inner := width - 5
	var body string
	switch fl.kind {
	case fToggle:
		box := sFaint.Render("○")
		if fl.on {
			box = sGood.Render("●")
		}
		state := sFaint.Render("off")
		if fl.on {
			state = sGood.Render("on")
		}
		line := bar + box + "  " + label + "  " + state
		if lipgloss.Width(line) > width { // the state goes under the label
			indent := bar + "   "
			label = lipgloss.NewStyle().Width(width - lipgloss.Width(indent)).Render(label)
			line = bar + box + "  " + strings.ReplaceAll(label, "\n", "\n"+indent) + "\n" + indent + state
		}
		return line + helpLine(fl, focused, bar, inner)
	case fChoice:
		var parts []string
		for i, c := range fl.choices {
			name := c
			if fl.labels != nil {
				name = fl.labels[i]
			}
			// The marker says which is chosen without colour (plain mode, screen readers).
			opt := sMuted.Padding(0, 1).Render("○ " + name)
			if i == fl.choice {
				opt = lipgloss.NewStyle().Foreground(cOnAccent).Background(cPurple).Bold(true).Padding(0, 1).Render("◉ " + name)
			}
			parts = append(parts, mark(f.id+"c"+strconv.Itoa(idx)+"."+strconv.Itoa(i), opt))
		}
		// as many to a row as fit
		var rows []string
		for _, p := range parts {
			if n := len(rows); n > 0 && lipgloss.Width(rows[n-1])+2+lipgloss.Width(p) <= inner {
				rows[n-1] += "  " + p
			} else {
				rows = append(rows, p)
			}
		}
		body = strings.Join(rows, "\n")
	case fArea:
		fl.area.SetWidth(max(20, inner))
		body = fl.area.View()
	default:
		fl.input.SetWidth(max(10, inner-3))
		fl.input.SetCursor(fl.input.Position()) // scroll the value to the new width
		v := fl.input.View()
		if !focused && fl.kind == fText && fl.input.Value() != "" {
			v = fl.input.Styles().Blurred.Text.Render(truncate(fl.input.Value(), fl.input.Width())) // from its start
		}
		if !focused && fl.input.Value() == "" && fl.required {
			v = sBad.Render("required")
		}
		body = prompt + v
		if w := fl.confirmWord(); w != "" && focused && fl.input.Value() == "" {
			hint := sFaint.Render("or hold enter")
			if t := holdNow(); t.Sub(fl.held[1]) < holdGap {
				hint = holdBar(float64(fl.held[1].Sub(fl.held[0]))/float64(holdNeed)) + sWarn.Render(" keep holding")
			}
			body += "   " + hint
		}
	}
	out := bar + label + "\n"
	for _, l := range strings.Split(body, "\n") {
		out += bar + l + "\n"
	}
	return strings.TrimRight(out, "\n") + helpLine(fl, focused, bar, inner)
}

// ── Hold enter to confirm ──
//
// A field asking for a word typed to confirm (deactivate, delete, the
// domain) takes enter held for a second instead: a terminal repeats a held
// key, so presses close together for that long are a hold.

var (
	confirmAsk = regexp.MustCompile(`^Type (\S+) to confirm`)
	holdNow    = time.Now
)

const (
	holdGap  = 700 * time.Millisecond // longer between presses: let go (the first repeat can take ~600ms)
	holdNeed = time.Second
)

func holdBar(f float64) string { return bar(f, 12, sWarn) }

// confirmWord is the word the field asks for, "" if it doesn't.
func (fl *field) confirmWord() string {
	if m := confirmAsk.FindStringSubmatch(fl.label); m != nil && fl.kind == fText {
		return m[1]
	}
	return ""
}

// holding takes an enter on a confirm field left empty: true while it's
// being held, until it has been long enough, when the word is filled in
// and the enter goes on as one.
func (fl *field) holding() bool {
	w := fl.confirmWord()
	if w == "" || strings.TrimSpace(fl.input.Value()) != "" {
		return false
	}
	now := holdNow()
	if now.Sub(fl.held[1]) > holdGap {
		fl.held[0] = now
	}
	fl.held[1] = now
	if now.Sub(fl.held[0]) < holdNeed {
		return true
	}
	fl.input.SetValue(w)
	fl.held = [2]time.Time{}
	return false
}

// helpLine wraps the focused field's help text under it.
func helpLine(fl *field, focused bool, bar string, width int) string {
	if fl.help == "" || !focused {
		return ""
	}
	help := lipgloss.NewStyle().Foreground(cMuted).Italic(true).Width(max(20, width)).Render(fl.help)
	return "\n" + bar + strings.ReplaceAll(help, "\n", "\n"+bar)
}

// focusOn moves the focus to field i.
func (f *form) focusOn(i int) {
	if i == f.focus || i < 0 || i >= len(f.fields) || !f.fields[i].visible() {
		return
	}
	f.focus = i - 1
	if !f.move(1) {
		f.focus = i
	}
}

// click handles a click on one of the form's zones: a field takes the
// focus (a toggle also flips), a choice option is picked.
func (f *form) click(id string) (tea.Cmd, bool) {
	rest, ok := strings.CutPrefix(id, f.id)
	if !ok {
		return nil, false
	}
	switch {
	case rest == "up":
		f.move(-1)
	case rest == "down":
		f.move(1)
	case strings.HasPrefix(rest, "c"):
		a, b, _ := strings.Cut(rest[1:], ".")
		i, err1 := strconv.Atoi(a)
		j, err2 := strconv.Atoi(b)
		if err1 != nil || err2 != nil || i >= len(f.fields) || j >= len(f.fields[i].choices) {
			return nil, false
		}
		f.focusOn(i)
		if f.fields[i].locked == "" {
			f.fields[i].choice = j
		}
	case strings.HasPrefix(rest, "f"):
		i, err := strconv.Atoi(rest[1:])
		if err != nil || i >= len(f.fields) {
			return nil, false
		}
		f.focusOn(i)
		if fl := f.fields[i]; fl.kind == fToggle && fl.locked == "" {
			fl.on = !fl.on
		}
	default:
		return nil, false
	}
	return nil, true
}
