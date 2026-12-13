package ui

import (
	"cmp"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/logx"
)

// Logs: everything interzone did, on every server, newest first: keys
// pressed, clicks, screens opened, forms sent, errors and notes shown,
// runs and their steps, changes, and at debug every message, admin call,
// command, HTTP request and line of output. v picks the lowest level
// shown, L the lowest recorded.

type logsScreen struct {
	cfg     *config.Config
	all     []logx.Entry
	entries []logx.Entry // those shown, sorted
	show    slog.Level   // the lowest shown
	sortBy  int
	rev     bool
	find    searchBox
	cursor  int
	follow  bool // f: new entries come in as they're logged
	gen     int
	undo    undoer
	note    string // what u last did
	noteErr error
}

// changed is the selected entry's change, if it's one that worked: what u would undo.
func (s *logsScreen) changed() string {
	if s.cursor < len(s.entries) && s.entries[s.cursor].Msg == "changed" {
		return attr(s.entries[s.cursor], "what")
	}
	return ""
}

// logsFollowMsg is f's once a second; it's not itself logged, or the log
// would fill with its own reading.
type logsFollowMsg int

func (logsFollowMsg) owner() string { return "Logs" }

func (s *logsScreen) followTick() tea.Cmd {
	gen := s.gen
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return logsFollowMsg(gen) })
}

// showMsg asks the app to show what a log entry is about: someone, a
// room, or the screen it happened on.
type showMsg struct{ user, room, screen string }

var matrixID = regexp.MustCompile(`(^|[\s=(])([@!#][\w.=/+-]+:[\w.-]+\.[a-z]{2,}(:\d+)?)`)

// about is what an entry names: a person or room first, or else its screen.
func about(e logx.Entry) showMsg {
	texts := []string{e.Msg}
	for _, a := range e.Attrs {
		texts = append(texts, a[1])
	}
	for _, t := range texts {
		if m := matrixID.FindStringSubmatch(t); m != nil {
			if m[2][0] == '@' {
				return showMsg{user: m[2]}
			}
			return showMsg{room: m[2]}
		}
	}
	return showMsg{screen: cmp.Or(attr(e, "to"), attr(e, "screen"), attr(e, "from"))}
}

func newLogsScreen() *logsScreen {
	return &logsScreen{show: slog.LevelDebug, find: newSearchBox("message, detail, screen, server…")}
}

// logSorts are what s orders the list by.
var logSorts = []string{"when", "level", "server", "screen", "what", "details", "took"}

// attr is an entry's attribute, "" without it.
func attr(e logx.Entry, key string) string {
	for _, a := range e.Attrs {
		if a[0] == key {
			return a[1]
		}
	}
	return ""
}

// details are the attributes the columns don't show: screen and took
// have columns of their own.
func details(e logx.Entry, cols []col) string {
	shown := map[string]bool{}
	for _, c := range cols {
		if c.title == "screen" || c.title == "took" {
			shown[c.title] = true
		}
	}
	var out []string
	for _, a := range e.Attrs {
		if !shown[a[0]] && a[1] != "" && a[1] != "null" {
			out = append(out, a[0]+"="+a[1])
		}
	}
	return strings.Join(out, "  ")
}

func (s *logsScreen) refilter() {
	var keep []logx.Entry
	for _, e := range s.all {
		if e.Level >= s.show {
			keep = append(keep, e)
		}
	}
	keep = filter(&s.find, keep, func(e logx.Entry) []string {
		out := []string{e.Msg, e.Server, strings.ToLower(e.Level.String())}
		for _, a := range e.Attrs {
			out = append(out, a[1])
		}
		return out
	})
	by := logSorts[s.sortBy]
	slices.SortStableFunc(keep, func(a, b logx.Entry) int {
		var c int
		switch by {
		case "level":
			c = cmp.Compare(b.Level, a.Level) // the worst first
		case "server":
			c = strings.Compare(a.Server, b.Server)
		case "screen":
			c = strings.Compare(attr(a, "screen"), attr(b, "screen"))
		case "what":
			c = strings.Compare(strings.ToLower(a.Msg), strings.ToLower(b.Msg))
		case "details":
			c = strings.Compare(details(a, nil), details(b, nil))
		case "took": // the slowest first
			ta, _ := time.ParseDuration(attr(a, "took"))
			tb, _ := time.ParseDuration(attr(b, "took"))
			c = cmp.Compare(tb, ta)
		}
		if c == 0 {
			c = b.At.Compare(a.At) // then the newest first
		}
		if s.rev {
			c = -c
		}
		return c
	})
	s.entries = keep
	s.cursor = min(s.cursor, max(0, len(s.entries)-1))
}

func (s *logsScreen) tool()                {}
func (s *logsScreen) name() string         { return "Logs" }
func (s *logsScreen) title() string        { return "What interzone did" }
func (s *logsScreen) typing() bool         { return s.find.on }
func (s *logsScreen) handlesEsc() bool     { return s.find.active() || s.undo.ask != "" }
func (s *logsScreen) leave(*config.Config) { s.follow = false; s.gen++ }
func (s *logsScreen) keys() [][2]string {
	if s.find.on {
		return s.find.keys()
	}
	if s.undo.ask != "" {
		return s.undo.keys(s.cfg, "")
	}
	keys := append([][2]string{{"↑↓", "select"}}, s.undo.keys(s.cfg, s.changed())...)
	if len(s.entries) > 0 {
		if a := about(s.entries[s.cursor]); a != (showMsg{}) {
			keys = append(keys, [2]string{"enter", "show " + cmp.Or(a.user, a.room, a.screen)})
		}
	}
	keys = append(keys, [][2]string{{"/", "search"}, {"f", map[bool]string{true: "stop following", false: "follow"}[s.follow]}, {"v", "show " + strings.ToLower(nextLevel(s.show).String()) + " and up"},
		{"s", "sort: " + logSorts[(s.sortBy+1)%len(logSorts)]}, {"S", "reverse"}, {"L", "record " + strings.ToLower(nextLevel(logx.Level()).String()) + " and up"},
		{"b", "help bundle"}, {"r", "reload"}}...)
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
	if m, ok := msg.(undoneMsg); ok {
		s.note, s.noteErr = s.undo.done(m, s.cfg)
		return s.enter(s.cfg)
	}
	if k, ok := msg.(tea.KeyPressMsg); ok && !s.find.on {
		if cmd, used := s.undo.key(k.String(), s.name(), s.cfg, s.changed()); used {
			s.note, s.noteErr = "", nil
			return cmd
		}
	}
	if m, ok := msg.(logsFollowMsg); ok {
		if !s.follow || int(m) != s.gen {
			return nil
		}
		top := s.cursor == 0
		s.all = logx.Read(5000)
		s.refilter()
		if top {
			s.cursor = 0
		}
		return s.followTick()
	}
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
	case "s":
		s.sortBy, s.rev, s.cursor = (s.sortBy+1)%len(logSorts), false, 0
		s.refilter()
	case "S":
		s.rev, s.cursor = !s.rev, 0
		s.refilter()
	case "L":
		logx.SetLevel(nextLevel(logx.Level()))
		return s.enter(s.cfg)
	case "f":
		s.follow, s.gen = !s.follow, s.gen+1
		if s.follow {
			s.sortBy, s.rev, s.cursor = 0, false, 0 // the newest on top, as they come
			s.all = logx.Read(5000)
			s.refilter()
			return s.followTick()
		}
	case "enter":
		if len(s.entries) > 0 {
			if a := about(s.entries[s.cursor]); a != (showMsg{}) {
				return func() tea.Msg { return a }
			}
		}
	case "b":
		return s.bundle()
	case "r":
		return s.enter(s.cfg)
	}
	return nil
}

func (s *logsScreen) click(id string) (tea.Cmd, bool) {
	if again, ok := sortClick(id, logSorts, nil, &s.sortBy); ok {
		k := map[bool]string{false: "s", true: "S"}[again]
		return s.update(tea.KeyPressMsg{Code: rune(k[0]), Text: k}), true
	}
	_, _, ok := rowClick(id, "row:", &s.cursor, len(s.entries))
	return nil, ok
}

// allCols are the list's columns; the time always shows.
func (s *logsScreen) allCols() []col {
	return []col{{title: "when", w: 14}, {title: "level", w: 5}, {title: "server", w: 12}, {title: "screen", w: 12, off: true},
		{title: "what"}, {title: "details", w: 44}, {title: "took", w: 8, right: true, off: true}}
}

func (s *logsScreen) cells(e logx.Entry, cols []col) []string {
	return []string{e.At.Local().Format("01-02 15:04:05"), strings.ToLower(e.Level.String()), e.Server, attr(e, "screen"),
		e.Msg, details(e, cols), attr(e, "took")}
}

// exportRows are the entries shown, as sorted, for E.
func (s *logsScreen) exportRows() [][]string {
	all := s.allCols()
	var out [][]string
	for _, e := range s.entries {
		c := s.cells(e, all)
		c[0] = e.At.Format("2006-01-02T15:04:05.000Z07:00")
		out = append(out, c)
	}
	return out
}

func (s *logsScreen) viewState() map[string]string {
	return map[string]string{"sort": logSorts[s.sortBy], "reversed": strconv.FormatBool(s.rev), "level": s.show.String(), "search": s.find.in.Value()}
}

func (s *logsScreen) useView(v map[string]string) {
	s.sortBy, s.rev = max(0, slices.Index(logSorts, v["sort"])), v["reversed"] == "true"
	_ = s.show.UnmarshalText([]byte(cmp.Or(v["level"], "DEBUG")))
	s.find.in.SetValue(v["search"])
	s.cursor = 0
	s.refilter()
}

func levelStyle(l slog.Level) lipgloss.Style {
	switch {
	case l >= slog.LevelError:
		return sBad
	case l >= slog.LevelWarn:
		return sWarn
	case l >= slog.LevelInfo:
		return sGood
	}
	return sFaint
}

func (s *logsScreen) view(w, h int) string {
	head := truncateANSI(s.find.chip(w)+"   "+sTitle.Render(fmt.Sprintf("%d %s", len(s.entries), noun(len(s.entries), "entry", "entries")))+
		sMuted.Render(" · showing "+strings.ToLower(s.show.String())+" and up · recording "+strings.ToLower(logx.Level().String())+" and up")+
		map[bool]string{true: sGood.Render(" · ● following"), false: ""}[s.follow], w)
	if len(s.all) == 0 {
		return head + "\n\n" + sMuted.Width(min(w, 70)).Render("Nothing logged yet. Everything interzone does is: keys, clicks, screens, forms, errors and notes, runs and changes, and at debug every message, admin call, command, HTTP request and line of output.")
	}
	if len(s.entries) == 0 {
		return head + "\n\n" + sMuted.Render("No entry matches; v shows more levels.")
	}
	e := s.entries[s.cursor]
	card := []string{truncateANSI(levelStyle(e.Level).Render(strings.ToLower(e.Level.String()))+" "+sTitle.Render(e.Msg), w),
		sMuted.Render(e.At.Local().Format("Mon 2 Jan 2006 15:04:05.000") + " · " + e.Server)}
	for _, a := range e.Attrs {
		val := strings.Split(lipgloss.NewStyle().Width(max(20, w-10)).Render(a[1]), "\n")
		card = append(card, sFaint.Render(fmt.Sprintf("%-9s ", truncate(a[0], 9)))+val[0])
		for _, more := range val[1:] {
			card = append(card, "          "+more)
		}
	}
	if len(card) > 9 {
		card = append(card[:8], sFaint.Render("…"))
	}
	card = append(card, sFaint.Render(truncate("kept in "+logx.File(), w)))
	switch {
	case s.undo.ask != "":
		card = append(card, "", s.undo.view(w, s.cfg))
	case s.undo.busy:
		card = append(card, "", sMuted.Render("undoing…"))
	case s.noteErr != nil:
		card = append(card, "", sBad.Render("✗ "+s.noteErr.Error()))
	case s.note != "":
		card = append(card, "", sGood.Render(s.note))
	}

	sorted := logSorts[s.sortBy]
	cols := shownCols(s.name(), w-colGap, sorted, s.allCols()...)
	row := func(i int) []string {
		e := s.entries[i]
		c := s.cells(e, cols)
		lvl := levelStyle(e.Level)
		what := sMuted
		if i == s.cursor {
			what = sTitle
		}
		return []string{sMuted.Render(c[0]), lvl.Render(c[1]), sFaint.Render(c[2]), sFaint.Render(c[3]), what.Render(c[4]), sFaint.Render(c[5]), sMuted.Render(c[6])}
	}
	listH := max(3, h-4-lipgloss.Height(strings.Join(card, "\n")))
	return head + "\n\n" + tableView(cols, sortedTitle(sorted, s.rev), len(s.entries), row, s.cursor, listH, w, func(i int) string { return "row:" + fmt.Sprint(i) }) +
		"\n\n" + strings.Join(card, "\n")
}
