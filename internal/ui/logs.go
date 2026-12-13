package ui

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/logx"
)

// Logs: everything interzone did, on every server, newest first: runs and
// their steps, changes, notes, and at debug, each admin call, remote
// command and line of output. v picks the lowest level shown, L the
// lowest level recorded.

type logsScreen struct {
	cfg     *config.Config
	all     []logx.Entry
	entries []logx.Entry
	show    slog.Level // the lowest shown
	find    searchBox
	cursor  int
}

func newLogsScreen() *logsScreen {
	return &logsScreen{find: newSearchBox("message, step, server…")}
}

func (s *logsScreen) refilter() {
	var keep []logx.Entry
	for _, e := range s.all {
		if e.Level >= s.show {
			keep = append(keep, e)
		}
	}
	s.entries = filter(&s.find, keep, func(e logx.Entry) []string {
		out := []string{e.Msg, e.Server}
		for _, a := range e.Attrs {
			out = append(out, a[1])
		}
		return out
	})
	s.cursor = min(s.cursor, max(0, len(s.entries)-1))
}

func (s *logsScreen) tool()                {}
func (s *logsScreen) name() string         { return "Logs" }
func (s *logsScreen) title() string        { return "What interzone did" }
func (s *logsScreen) typing() bool         { return s.find.on }
func (s *logsScreen) handlesEsc() bool     { return s.find.active() }
func (s *logsScreen) leave(*config.Config) {}
func (s *logsScreen) keys() [][2]string {
	if s.find.on {
		return s.find.keys()
	}
	keys := [][2]string{{"↑↓", "select"}, {"/", "search"}, {"v", "show " + nextLevel(s.show).String()}, {"L", "record " + nextLevel(logx.Level()).String()}, {"b", "help bundle"}, {"r", "reload"}}
	if s.find.active() {
		keys = append(keys, s.find.keys()...)
	}
	return keys
}

func nextLevel(l slog.Level) slog.Level {
	i := slices.Index(logx.Levels, l)
	return logx.Levels[(i+1)%len(logx.Levels)]
}

func (s *logsScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.all = logx.Read(5000)
	s.refilter()
	return nil
}

func (s *logsScreen) update(msg tea.Msg) tea.Cmd {
	cmd, used := s.find.update(msg)
	if used {
		s.refilter()
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || used {
		return cmd
	}
	switch k.String() {
	case "up", "k", "down", "j", "pgup", "pgdown", "home", "end":
		s.cursor = cursorKey(k.String(), s.cursor, len(s.entries))
	case "v":
		s.show = nextLevel(s.show)
		s.refilter()
	case "L":
		logx.SetLevel(nextLevel(logx.Level()))
		return s.enter(s.cfg)
	case "b":
		return s.bundle()
	case "r":
		return s.enter(s.cfg)
	}
	return nil
}

func (s *logsScreen) click(id string) (tea.Cmd, bool) {
	_, _, ok := rowClick(id, "row:", &s.cursor, len(s.entries))
	return nil, ok
}

func levelStyle(l slog.Level) string {
	name := strings.ToLower(l.String())
	switch {
	case l >= slog.LevelError:
		return sBad.Render(name)
	case l >= slog.LevelWarn:
		return sWarn.Render(name)
	case l >= slog.LevelInfo:
		return sGood.Render(name)
	}
	return sFaint.Render(name)
}

func (s *logsScreen) view(w, h int) string {
	head := s.find.chip(w) + "   " + sTitle.Render(plural(len(s.entries), "entry")) +
		sMuted.Render(" · showing "+strings.ToLower(s.show.String())+" and up · recording "+strings.ToLower(logx.Level().String())+" and up · "+logx.File())
	if len(s.all) == 0 {
		return head + "\n\n" + sMuted.Width(min(w, 70)).Render("Nothing logged yet. Runs, their steps, changes and notes are logged at info; L records debug too: each admin call, remote command and line of output.")
	}
	if len(s.entries) == 0 {
		return head + "\n\n" + sMuted.Render("No entry matches; v shows more levels.")
	}
	cols := fitCols(w-colGap, "", col{title: "when", w: 14}, col{title: "level", w: 5}, col{title: "server", w: 12}, col{title: "what"})
	row := func(i int) []string {
		e := s.entries[i]
		what := e.Msg
		for _, a := range e.Attrs {
			what += "  " + a[0] + "=" + a[1]
		}
		what = truncate(what, max(1, cols[3].w))
		if i == s.cursor {
			what = sTitle.Render(what)
		} else {
			what = sMuted.Render(what)
		}
		return []string{sMuted.Render(e.At.Local().Format("Jan 2 15:04:05")), levelStyle(e.Level), sFaint.Render(truncate(e.Server, 12)), what}
	}
	e := s.entries[s.cursor]
	card := []string{truncateANSI(levelStyle(e.Level)+" "+sTitle.Render(e.Msg), w),
		sMuted.Render(e.At.Local().Format("Mon 2 Jan 2006 15:04:05.000") + " · " + e.Server)}
	for _, a := range e.Attrs {
		card = append(card, truncateANSI(sFaint.Render(fmt.Sprintf("%-8s ", a[0]))+a[1], w))
	}
	card = card[:min(len(card), 8)]
	listH := max(3, h-4-len(card))
	return head + "\n\n" + tableView(cols, "", len(s.entries), row, s.cursor, listH, w, func(i int) string { return "row:" + fmt.Sprint(i) }) +
		"\n\n" + strings.Join(card, "\n")
}
