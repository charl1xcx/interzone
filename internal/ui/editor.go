package ui

import (
	"cmp"
	"os"
	"os/exec"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ── $EDITOR ────────────────────────────────────────────────────────
//
// alt+e in a text field or box opens it in $VISUAL or $EDITOR (vi when
// neither is set); what's saved comes back into the field.

type editedMsg struct {
	fl   *field
	text string
	err  error
}

// editorCmd is the editor on a file of fl's text.
func editorCmd(fl *field) tea.Cmd {
	c, done, err := editorExec(fl)
	if err != nil {
		return func() tea.Msg { return editedMsg{fl: fl, err: err} }
	}
	return tea.ExecProcess(c, done)
}

// editorExec is the editor's command, and what to do once it's quit.
func editorExec(fl *field) (*exec.Cmd, func(error) tea.Msg, error) {
	f, err := os.CreateTemp("", "interzone-*.txt")
	if err != nil {
		return nil, nil, err
	}
	text := fl.input.Value()
	if fl.kind == fArea {
		text = fl.area.Value()
	}
	_, _ = f.WriteString(text)
	_ = f.Close()
	args := strings.Fields(cmp.Or(os.Getenv("VISUAL"), os.Getenv("EDITOR"), "vi")) // "code --wait" has flags
	return exec.Command(args[0], append(args[1:], f.Name())...), func(err error) tea.Msg {
		defer os.Remove(f.Name())
		b, rerr := os.ReadFile(f.Name())
		return editedMsg{fl, string(b), cmp.Or(err, rerr)}
	}, nil
}

// edited puts the editor's text in the field.
func (a *App) edited(m editedMsg) {
	if m.err != nil {
		a.status = sBad.Render("✗ the editor: " + m.err.Error())
		return
	}
	if m.fl.kind == fArea {
		m.fl.area.SetValue(strings.TrimRight(m.text, "\n"))
		return
	}
	m.fl.input.SetValue(strings.Join(strings.Fields(m.text), " ")) // one line
	m.fl.input.CursorEnd()
}
