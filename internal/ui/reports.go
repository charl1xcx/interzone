package ui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Manage › Reports ───────────────────────────────────────────────
//
// The messages people reported to this server's admins, newest first,
// with what they said. x dismisses a report; on a sender of this
// server's, m deletes their messages in the room and d deactivates them;
// b blocks the room. Synapse only; it signs in as Users does.

type reportsMsg struct {
	server  string
	gen     int
	reports []deploy.Report
	token   string
	err     error
}

func (reportsMsg) owner() string { return "Reports" }

type reportOpMsg struct {
	info, token string
	err         error
}

func (reportOpMsg) owner() string { return "Reports" }

type reportsScreen struct {
	cfg     *config.Config
	server  string
	all     []deploy.Report
	reports []deploy.Report // those the search leaves
	find    searchBox
	loaded  bool
	cursor  int
	confirm string         // "redact", "deactivate" or "block", for the marked reports or the one under the cursor
	picked  map[int64]bool // space: reports marked for x, m, d and b
	queue   bool           // enter: one report at a time, each dealt with in turn

	busy bool
	gen  int
	err  error
	info string
	spin spinner.Model
	seen int64 // the newest report's ID when Reports was last open, for the sidebar's dot
}

func newReportsScreen() *reportsScreen {
	return &reportsScreen{spin: newSpinner(), find: newSearchBox("room, person or reason…")}
}

func (s *reportsScreen) refilter() {
	s.reports = filter(&s.find, s.all, func(r deploy.Report) []string {
		return []string{roomLabel(r), r.Room, r.Sender, r.Reporter, r.Reason, r.Body}
	})
	s.cursor = min(s.cursor, max(0, len(s.reports)-1))
}

func (s *reportsScreen) tool()         {}
func (s *reportsScreen) name() string  { return "Reports" }
func (s *reportsScreen) title() string { return "Reports on " + s.cfg.Domain }
func (s *reportsScreen) typing() bool  { return s.find.on }
func (s *reportsScreen) handlesEsc() bool {
	return s.confirm != "" || s.find.active() || len(s.picked) > 0 || s.queue
}

// targets are the marked reports, in the list's order, or else the one
// under the cursor.
func (s *reportsScreen) targets() []deploy.Report {
	var out []deploy.Report
	for _, r := range s.all {
		if s.picked[r.ID] {
			out = append(out, r)
		}
	}
	if len(out) == 0 {
		if r, ok := s.current(); ok {
			out = append(out, r)
		}
	}
	return out
}

// senders are the targets' senders of this server's, each once.
func (s *reportsScreen) senders() []string {
	var out []string
	for _, r := range s.targets() {
		if s.local(r) && !slices.Contains(out, r.Sender) {
			out = append(out, r.Sender)
		}
	}
	return out
}

// rooms are the targets' rooms, each once.
func (s *reportsScreen) rooms() []deploy.Report {
	var out []deploy.Report
	for _, r := range s.targets() {
		if !slices.ContainsFunc(out, func(o deploy.Report) bool { return o.Room == r.Room }) {
			out = append(out, r)
		}
	}
	return out
}

// fiveNames lists names for a confirmation: up to five, then how many more.
func fiveNames(names []string) string {
	out := strings.Join(names[:min(5, len(names))], ", ")
	if len(names) > 5 {
		out += fmt.Sprintf(" and %d more", len(names)-5)
	}
	return out
}

// some says what a batch is about: the one, or how many.
func some(names []string, many string) string {
	if len(names) == 1 {
		return names[0]
	}
	return fmt.Sprintf("%d %s", len(names), many)
}
func (s *reportsScreen) leave(*config.Config) {}

func (s *reportsScreen) current() (deploy.Report, bool) {
	if s.cursor < 0 || s.cursor >= len(s.reports) {
		return deploy.Report{}, false
	}
	return s.reports[s.cursor], true
}

// local is whether the report's sender is one of this server's people.
func (s *reportsScreen) local(r deploy.Report) bool {
	return strings.HasSuffix(r.Sender, ":"+s.cfg.Domain)
}

func (s *reportsScreen) keys() [][2]string {
	if s.confirm != "" {
		return [][2]string{{"y", "do it"}, {"esc", "cancel"}}
	}
	if s.find.on {
		return s.find.keys()
	}
	if r, ok := s.current(); ok && s.queue {
		keys := [][2]string{{"x", "dismiss"}}
		if s.local(r) {
			keys = append(keys, [2]string{"m", "delete their messages"}, [2]string{"d", "deactivate sender"})
		}
		return append(keys, [2]string{"b", "block room"}, [2]string{"n", "skip"}, [2]string{"esc", "back to the list"})
	}
	keys := [][2]string{{"↑↓", "select"}, {"/", "search"}, {"enter", "one by one"}}
	if s.find.active() {
		keys = append(keys, s.find.keys()...)
	}
	if n := len(s.picked); n > 0 {
		keys = append(keys, [2]string{"x", "dismiss the " + plural(n, "marked")})
		if len(s.senders()) > 0 {
			keys = append(keys, [2]string{"m", "delete their messages there"}, [2]string{"d", "deactivate their senders"})
		}
		keys = append(keys, [2]string{"b", "block their rooms"}, [2]string{"esc", "unmark all"})
	} else if r, ok := s.current(); ok {
		keys = append(keys, [2]string{"x", "dismiss"})
		if s.local(r) {
			keys = append(keys, [2]string{"m", "delete their messages here"}, [2]string{"d", "deactivate sender"})
		}
		keys = append(keys, [2]string{"b", "block room"})
	}
	if r, ok := s.current(); ok {
		keys = append(keys, [2]string{"space", map[bool]string{true: "unmark", false: "mark"}[s.picked[r.ID]]})
	}
	return append(append(keys, [2]string{"r", "reload"}), viaKeys(s.cfg, s.name())...)
}

func (s *reportsScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.confirm, s.info = "", ""
	if srv := config.Active(); srv != s.server {
		s.server, s.all, s.reports, s.loaded, s.cursor = srv, nil, nil, false, 0
		s.find.in.SetValue("")
		if all, at, ok := loadCache[[]deploy.Report]("reports"); ok {
			s.all, s.loaded = all, true // shown while the fresh ones load
			s.seen, _, _ = loadCache[int64]("reports-seen")
			s.refilter()
			known(s.name(), at)
		}
	}
	if c.Homeserver != "synapse" || s.loaded && fresh(s.name()) {
		return nil
	}
	return s.reload()
}

func (s *reportsScreen) login() deploy.AdminLogin {
	return deploy.AdminLogin{User: s.cfg.AdminUser, Password: s.cfg.AdminPassword, Token: s.cfg.AdminToken, Via: s.cfg.AdminVia["Reports"]}
}

func (s *reportsScreen) saveToken(t string) {
	if t != "" && s.cfg.AdminToken != t {
		s.cfg.AdminToken = t
		_ = s.cfg.Save()
	}
}

func (s *reportsScreen) reload() tea.Cmd {
	s.busy, s.err = true, nil
	s.gen++
	cfg, login, srv, gen := *s.cfg.Clone(), s.login(), s.server, s.gen
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		rs, err := deploy.ListReports(ctx, &cfg, &login)
		return reportsMsg{srv, gen, rs, login.Token, err}
	})
}

func (s *reportsScreen) do(info string, fn func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error) tea.Cmd {
	s.busy, s.err, s.info = true, nil, ""
	changeStarted(s.name())
	cfg, login := *s.cfg.Clone(), s.login()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		err := fn(ctx, &cfg, &login)
		return reportOpMsg{info, login.Token, err}
	})
}

func (s *reportsScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case reportsMsg:
		if m.server != s.server || m.gen != s.gen {
			return nil
		}
		s.busy, s.err = false, m.err
		s.saveToken(m.token)
		if m.err == nil {
			noteFetched(s.name())
			s.all, s.loaded = m.reports, true
			saveCache("reports", s.all)
			s.seen, _, _ = loadCache[int64]("reports-seen")
			s.refilter()
			s.queue = s.queue && len(s.reports) > 0
		}
		return nil
	case reportOpMsg:
		s.busy = false
		s.saveToken(m.token)
		if m.err != nil {
			s.err = m.err
			return nil
		}
		s.info = "✓ " + m.info
		return s.reload()
	case spinner.TickMsg:
		return spinning(s.busy, &s.spin, m)
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		cmd, _ := s.find.update(msg)
		return cmd
	}
	if s.confirm == "" && s.loaded {
		if cmd, used := s.find.update(msg); used {
			s.refilter()
			return cmd
		}
	}
	_, has := s.current()
	if s.confirm != "" {
		what := s.confirm
		s.confirm = ""
		if k.String() != "y" || !has {
			return nil
		}
		ts, senders, rooms := s.targets(), s.senders(), s.rooms()
		s.picked = nil
		if s.queue { // dealt with: on to the next (a dismissed one leaves the list by itself)
			s.cursor = min(s.cursor+1, len(s.reports)-1)
		}
		var names []string
		for _, r := range rooms {
			names = append(names, roomLabel(r))
		}
		switch what {
		case "redact":
			return hold(s.name(), "Deleting "+some(senders, "people")+"'s messages", func() tea.Cmd {
				return s.do("deleting "+some(senders, "people")+"'s messages there; Synapse does it in the background",
					func(ctx context.Context, c *config.Config, l *deploy.AdminLogin) error {
						for _, r := range ts {
							if s.local(r) {
								if err := deploy.RedactUserIn(ctx, c, l, r.Sender, r.Room); err != nil {
									return err
								}
							}
						}
						return nil
					})
			})
		case "deactivate":
			return s.do(some(senders, "people")+" deactivated", func(ctx context.Context, c *config.Config, l *deploy.AdminLogin) error {
				for _, id := range senders {
					if err := deploy.UpdateUser(ctx, c, l, id, map[string]any{"deactivated": true}); err != nil {
						return err
					}
				}
				return nil
			})
		case "block":
			return s.do(some(names, "rooms")+" blocked: nobody here can join", func(ctx context.Context, c *config.Config, l *deploy.AdminLogin) error {
				for _, r := range rooms {
					if err := deploy.BlockRoom(ctx, c, l, r.Room, true); err != nil {
						return err
					}
				}
				return nil
			})
		}
		return nil
	}
	if s.queue {
		switch k.String() {
		case "esc":
			s.queue = false
			return nil
		case "n", "right":
			s.cursor = min(s.cursor+1, len(s.reports)-1)
			return nil
		case "x", "m", "d", "b", "r":
		default:
			return nil
		}
	} else if k.String() == "enter" && has && len(s.picked) == 0 {
		s.queue = true
		return nil
	}
	s.cursor = cursorKey(k.String(), s.cursor, len(s.reports))
	if s.busy || s.cfg.Homeserver != "synapse" {
		return nil
	}
	switch k.String() {
	case "ctrl+t":
		note, ok := switchVia(s.cfg, s.name())
		if ok {
			return tea.Batch(note, s.reload())
		}
		return note
	case "r":
		return s.reload()
	case "space":
		if r, ok := s.current(); ok {
			if s.picked == nil {
				s.picked = map[int64]bool{}
			}
			if s.picked[r.ID] = !s.picked[r.ID]; !s.picked[r.ID] {
				delete(s.picked, r.ID)
			}
			s.cursor = min(s.cursor+1, len(s.reports)-1)
		}
	case "esc":
		s.picked = nil
	case "x":
		if ts := s.targets(); len(ts) > 0 {
			s.picked = nil
			return s.do(plural(len(ts), "report")+" dismissed", func(ctx context.Context, c *config.Config, l *deploy.AdminLogin) error {
				for _, r := range ts {
					if err := deploy.DismissReport(ctx, c, l, r.ID); err != nil {
						return err
					}
				}
				return nil
			})
		}
	case "m":
		if len(s.senders()) > 0 {
			s.confirm, s.info, s.err = "redact", "", nil
		}
	case "d":
		if len(s.senders()) > 0 {
			s.confirm, s.info, s.err = "deactivate", "", nil
		}
	case "b":
		if has {
			s.confirm, s.info, s.err = "block", "", nil
		}
	}
	return nil
}

func (s *reportsScreen) pickRow(id string) bool {
	if s.confirm != "" || s.busy {
		return false
	}
	_, _, ok := rowClick(id, "row:", &s.cursor, len(s.reports))
	return ok
}
func (s *reportsScreen) rowKeys() string { return "space x m d b" }

func (s *reportsScreen) click(id string) (tea.Cmd, bool) {
	if s.confirm != "" || s.busy {
		return nil, false
	}
	return listClick(id, &s.cursor, len(s.reports), s.update)
}

func roomLabel(r deploy.Report) string {
	if r.RoomName != "" {
		return r.RoomName
	}
	return r.Room
}

func (s *reportsScreen) view(w, h int) string {
	if s.cfg.Homeserver != "synapse" {
		return sMuted.Width(min(w, 70)).Render("Reports come from Synapse's admin API, and this server runs " + homeserverName(s.cfg.Homeserver) + ".")
	}
	if n := newestReport(s.all); s.loaded && n > s.seen { // looked at: no longer new
		s.seen = n
		saveCache("reports-seen", n)
	}
	foot := s.footer(w)
	if !s.loaded {
		return strings.TrimSuffix(foot+"\n\n"+skeleton(w, h-4), "\n\n")
	}
	if len(s.all) == 0 {
		out := emptyState(artQuiet, sGood.Render("✓ Nobody has reported anything."), h)
		if foot != "" {
			out += "\n\n" + foot
		}
		return out
	}
	top := s.find.chip(w) + "   " + sMuted.Render(plural(len(s.reports), "report")+", newest first")
	if len(s.reports) == 0 {
		return top + "\n\n" + sMuted.Render("No report matches "+strings.TrimSpace(s.find.in.Value())+".")
	}
	card := s.card(w)
	if s.queue {
		out := sTitle.Render(fmt.Sprintf("Report %d of %d", s.cursor+1, len(s.reports))) + "\n\n" + card
		if foot != "" {
			out += "\n\n" + foot
		}
		return out
	}
	listH := max(3, h-2-lipgloss.Height(card)-lipgloss.Height(foot)-3)
	cols := fitCols(w-colGap, "", col{title: "when", w: 9}, col{title: "room"}, col{title: "reason", w: 24}, col{title: "sent by", w: 26})
	row := func(i int) []string {
		r := s.reports[i]
		room := "  " + roomLabel(r)
		if s.picked[r.ID] {
			room = sAccent.Render("✓ " + roomLabel(r))
		}
		return []string{sMuted.Render(ago(r.At)), room, sFaint.Render(r.Reason), sMuted.Render(r.Sender)}
	}
	list := tableView(cols, "", len(s.reports), row, s.cursor, listH+2, w, func(i int) string { return fmt.Sprintf("row:%d", i) })
	out := top + "\n\n" + list + "\n\n" + card
	if foot != "" {
		out += "\n\n" + foot
	}
	return out
}

// card is the report under the cursor in full.
func (s *reportsScreen) card(w int) string {
	r, ok := s.current()
	if !ok {
		return ""
	}
	lines := []string{rule("Report", min(w, 72))}
	kv := func(k, v string) {
		lines = append(lines, sMuted.Render(fmt.Sprintf("%-10s", k))+truncate(v, max(8, w-10)))
	}
	kv("Room", sTitle.Render(roomLabel(r))+sFaint.Render("  "+r.Room))
	kv("Sent by", sTitle.Render(r.Sender))
	kv("Reported", sTitle.Render(r.Reporter)+sFaint.Render("  "+ago(r.At)))
	reason := r.Reason
	if reason == "" {
		reason = sFaint.Render("no reason given")
	}
	kv("Reason", reason)
	body := r.Body
	switch {
	case body == "" && r.Type != "":
		body = sFaint.Render("a " + r.Type + " event with no text (encrypted, or not a message)")
	case body == "":
		body = sFaint.Render("the message is gone from this server")
	}
	lines = append(lines, sMuted.Render("Message"))
	wrapped := strings.Split(lipgloss.NewStyle().Width(max(16, min(w, 72)-2)).Render(body), "\n")
	shown := 4
	if s.queue {
		shown = 16 // the whole of it, or near: it's what's being judged
	}
	for _, l := range wrapped[:min(shown, len(wrapped))] { // the start of a long one
		lines = append(lines, "  "+sTitle.Render(l))
	}
	if !s.local(r) {
		lines = append(lines, sFaint.Render(truncate("Sent from another server: dismiss it, or block the room.", w)))
	}
	return strings.Join(lines, "\n")
}

func (s *reportsScreen) footer(w int) string {
	r, _ := s.current()
	switch {
	case s.busy && !s.loaded:
		return s.spin.View() + sMuted.Render(" reading the reports…")
	case s.busy:
		return s.spin.View() + sMuted.Render(" talking to Synapse…")
	case s.err != nil:
		out := sBad.Render("✗ " + s.err.Error())
		if _, bad := s.err.(deploy.ErrAdminLogin); bad || s.cfg.AdminUser == "" && s.cfg.APIToken == "" {
			out += "\n" + sMuted.Render("Sign in on Users first; Reports uses the same admin account.")
		}
		return out
	case s.confirm == "redact" && len(s.picked) > 0:
		return confirmView(w, sWarn.Render("Delete everything "+some(s.senders(), "people")+" sent in the rooms reported?"), sSub.Render(fiveNames(s.senders())),
			sSub.Render("Their messages are redacted for everyone, on other servers too. This can't be undone."), confirmKeys("y", "delete them"))
	case s.confirm == "deactivate" && len(s.picked) > 0:
		return confirmView(w, sWarn.Render("Deactivate "+some(s.senders(), "people")+"?"), sSub.Render(fiveNames(s.senders())),
			sSub.Render("They're signed out and can't sign in again; Users can reactivate them."), confirmKeys("y", "deactivate"))
	case s.confirm == "block" && len(s.picked) > 0:
		var rooms []string
		for _, r := range s.rooms() {
			rooms = append(rooms, roomLabel(r))
		}
		return confirmView(w, sWarn.Render("Block "+plural(len(rooms), "room")+"?"), sSub.Render(fiveNames(rooms)),
			sSub.Render("Nobody on this server can join them; those in them stay until you delete them in Rooms."), confirmKeys("y", "block"))
	case s.confirm == "redact":
		return confirmView(w, sWarn.Render("Delete everything "+r.Sender+" sent in "+roomLabel(r)+"?"),
			sSub.Render("Their messages are redacted for everyone, on other servers too. This can't be undone."), "", confirmKeys("y", "delete them"))
	case s.confirm == "deactivate":
		return confirmView(w, sWarn.Render("Deactivate "+r.Sender+"?"),
			sSub.Render("They're signed out and can't sign in again; Users can reactivate them."), "", confirmKeys("y", "deactivate"))
	case s.confirm == "block":
		return confirmView(w, sWarn.Render("Block "+roomLabel(r)+"?"),
			sSub.Render("Nobody on this server can join it; those in it stay until you delete it in Rooms."), "", confirmKeys("y", "block"))
	case s.info != "":
		return sGood.Render(s.info)
	}
	return ""
}

func (s *reportsScreen) animating() bool { return !s.loaded && s.busy } // the placeholder rows shimmer
