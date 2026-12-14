package ui

import (
	"fmt"
	"log/slog"
	"reflect"
	"strings"
	"unsafe"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
)

// logMsg puts what reaches the app in the log: keys and clicks at info,
// what else arrives at debug, and any error a message carries as a
// warning. What's typed into a field is never logged, only that a key
// was: it may be a password.
func (a *App) logMsg(msg tea.Msg) {
	screen := a.cur().name()
	switch m := msg.(type) {
	case tea.KeyPressMsg:
		k := m.String()
		if (a.gotoOpen || a.cur().typing()) && len([]rune(m.Text)) > 0 {
			slog.Debug("typed", "screen", screen)
			return
		}
		slog.Info("key", "key", k, "screen", screen)
		return
	case tea.MouseClickMsg:
		slog.Info("click", "on", strings.Join(hits(m), " "), "at", fmt.Sprintf("%d,%d", m.Mouse().X, m.Mouse().Y), "screen", screen)
		return
	case tea.MouseWheelMsg:
		slog.Debug("wheel", "screen", screen)
		return
	case tea.MouseMotionMsg, tea.MouseReleaseMsg, spinner.TickMsg, animTickMsg, redrawMsg, hueMsg, tea.KeyReleaseMsg, tea.PasteMsg, noteMsg, failNoteMsg, logsFollowMsg:
		return // many a second, told key by key, or logged where handled
	case tea.WindowSizeMsg:
		slog.Debug("window", "size", fmt.Sprintf("%dx%d", m.Width, m.Height))
		return
	case formDoneMsg:
		slog.Info("form sent", "screen", screen)
		return
	}
	name := fmt.Sprintf("%T", msg)
	name = name[strings.LastIndex(name, ".")+1:]
	if strings.Contains(strings.ToLower(name), "tick") {
		slog.Debug("timer", "what", name, "screen", screen)
		return
	}
	attrs := []any{"what", name, "screen", screen}
	if err := msgErr(msg); err != nil {
		attrs = append(attrs, "err", err.Error()) // the screen showing it is a warning: logShown
	}
	slog.Debug("message", attrs...)
}

// msgErr is the error a message carries in a field, if any.
func msgErr(msg tea.Msg) error {
	v := reflect.ValueOf(msg)
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	if v.Kind() != reflect.Struct {
		return nil
	}
	cp := reflect.New(v.Type()).Elem() // addressable, so unexported fields can be read
	cp.Set(v)
	errType := reflect.TypeFor[error]()
	for i := range cp.NumField() {
		f := cp.Field(i)
		if f.Type() != errType || f.IsNil() {
			continue
		}
		if err, ok := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface().(error); ok {
			return err
		}
	}
	return nil
}

// logShown logs what each screen newly says, its error or its note,
// however it came to say it.
func (a *App) logShown() {
	for _, s := range a.screens {
		a.logShownBy(s)
	}
}

func (a *App) logShownBy(s screen) {
	v := reflect.ValueOf(s)
	if v.Kind() != reflect.Pointer || v.Elem().Kind() != reflect.Struct {
		return
	}
	v = v.Elem()
	var errText, info string
	if f := v.FieldByName("err"); f.IsValid() && f.Type() == reflect.TypeFor[error]() && !f.IsNil() {
		if err, ok := reflect.NewAt(f.Type(), unsafe.Pointer(f.UnsafeAddr())).Elem().Interface().(error); ok {
			errText = err.Error()
		}
	}
	if f := v.FieldByName("info"); f.IsValid() && f.Kind() == reflect.String {
		info = f.String()
	}
	if a.shown == nil {
		a.shown = map[string][2]string{}
	}
	was := a.shown[s.name()]
	if errText != "" && errText != was[0] {
		slog.Warn(errText, "screen", s.name())
	}
	if info != "" && info != was[1] {
		slog.Info(strings.TrimPrefix(info, "✓ "), "screen", s.name())
	}
	a.shown[s.name()] = [2]string{errText, info}
}
