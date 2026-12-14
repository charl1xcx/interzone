package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Rooms and Spaces ───────────────────────────────────────────────
//
// Spaces is this screen again, showing only spaces; enter on one shows
// its rooms in Rooms.
//
// Every room Synapse knows of, biggest first, with who's in it. A room can
// be blocked, deleted from the server, or have its old history deleted.
// It signs in with the admin account the Users screen uses. o sorts by
// size on disk, members, newest or media.

// roomSorts are what o steps through. Size is all a room takes on disk;
// without it, rooms stay in Synapse's order (by state events).
var roomSorts = []string{"size", "members", "newest", "media", "quietest", "name", // new ones last: the saved sort is an index
	"local", "servers", "events", "files", "kind", "creator", "alias", "id", "rooms", "week"}

type roomsMsg struct {
	to     string // the screen: Rooms or Spaces
	server string
	gen    int
	list   []deploy.Room
	db     *deploy.DBSize // nil when unknown
	token  string
	err    error
}

func (m roomsMsg) owner() string { return cmp.Or(m.to, "Rooms") }

type roomOpMsg struct {
	to, info, token string
	err             error
}

func (m roomOpMsg) owner() string { return cmp.Or(m.to, "Rooms") }

// spaceRoomsMsg asks Rooms to show only a space's rooms.
type spaceRoomsMsg struct{ space deploy.Room }

type roomsScreen struct {
	spaces   bool     // the Spaces screen: only spaces
	within   []string // Rooms: only these, a space's rooms
	inSpace  string   // that space's name
	syncing  bool
	wasTopic string          // the topic e's form started with
	lit      map[string]bool // rooms new or changed at the last reading (flash.go)     // the list shown is the last run's, the fresh one coming
	cfg      *config.Config
	server   string
	all      []deploy.Room
	list     []deploy.Room // all, or only those needing care
	care     bool          // f: only rooms with problems
	loaded   bool
	cursor   int
	form     *form  // how much history to delete
	confirm  string // "delete" or "block", for the room under the cursor; "abandoned" for X
	narrow   bool
	sortBy   int
	rev      bool            // O: sortBy the other way round
	shape    int             // g/G: which of roomViews shows the rooms
	picked   map[string]bool // space: rooms marked for b and x
	db       *deploy.DBSize
	details  map[string]*info[deploy.RoomDetails] // the card's, by ID (details.go)
	cardID   string                               // the card shown, scrolled cardTop lines
	cardTop  int
	cardH    int
	tg       *tgRun // T: a Telegram import running

	search    textinput.Model // /: rooms whose name, alias or ID has this
	searching bool

	busy bool
	gen  int
	err  error
	info string
	spin spinner.Model
}

func newRoomsScreen() *roomsScreen {
	in := textinput.New()
	in.Prompt = "/ "
	inputStyles(&in, sAccent, lipgloss.NewStyle(), sFaint)
	in.Placeholder = "name, #alias or !id…"
	return &roomsScreen{spin: newSpinner(), search: in}
}

func newSpacesScreen() *roomsScreen {
	s := newRoomsScreen()
	s.spaces = true
	return s
}

// kind is what the screen lists: "room" or "space".
func (s *roomsScreen) kind() string { return map[bool]string{true: "space", false: "room"}[s.spaces] }

func (s *roomsScreen) tool()         {}
func (s *roomsScreen) name() string  { return map[bool]string{true: "Spaces", false: "Rooms"}[s.spaces] }
func (s *roomsScreen) title() string { return s.name() + " on " + s.cfg.Domain }
func (s *roomsScreen) typing() bool  { return s.searching || s.form != nil && s.form.typing() }
func (s *roomsScreen) handlesEsc() bool {
	return s.form != nil || s.confirm != "" || s.searching || s.search.Value() != "" || len(s.picked) > 0 || s.within != nil
}

// pickedRooms are the marked rooms, in the list's order.
func (s *roomsScreen) pickedRooms() []deploy.Room {
	var out []deploy.Room
	for _, r := range s.all {
		if s.picked[r.ID] {
			out = append(out, r)
		}
	}
	return out
}

// roomNames is a few rooms' names, and how many more.
func roomNames(rs []deploy.Room) string {
	var names []string
	for _, r := range rs {
		names = append(names, r.Title())
	}
	return fiveNames(names)
}
func (s *roomsScreen) leave(*config.Config) {
	p := strings.ToLower(s.name())
	saveViewPrefs(map[string]int{p + ".sort": s.sortBy, p + ".rev": map[bool]int{true: 1}[s.rev], p + ".view": s.shape, p + ".care": map[bool]int{true: 1}[s.care]})
}
func (s *roomsScreen) setCompact(on bool) { s.narrow = on }
func (s *roomsScreen) activeForm() *form  { return s.form }

func (s *roomsScreen) keys() [][2]string {
	switch {
	case s.form != nil && s.confirm == "delete":
		return [][2]string{{"enter", "delete the room"}, {"esc", "cancel"}}
	case s.form != nil && s.confirm == "pickdelete":
		return [][2]string{{"enter", "delete them"}, {"esc", "cancel"}}
	case s.form != nil && s.confirm == "abandoned":
		return [][2]string{{"enter", "delete them"}, {"esc", "cancel"}}
	case s.form != nil && s.confirm == "telegram":
		return [][2]string{{"tab", "next"}, {"enter", "import"}, {"esc", "cancel"}}
	case s.form != nil && s.confirm == "rename":
		return [][2]string{{"tab", "next"}, {"enter", "save"}, {"esc", "cancel"}}
	case s.form != nil:
		return [][2]string{{"enter", "delete history"}, {"esc", "cancel"}}
	case s.confirm != "":
		return [][2]string{{"enter", "do it"}, {"esc", "cancel"}}
	case s.searching:
		return [][2]string{{"enter", "done"}, {"esc", "clear"}}
	}
	keys := [][2]string{{"↑↓", "select"}, {"/", "search"}}
	if s.spaces {
		keys = append(keys, [2]string{"enter", "its rooms"})
	}
	if n := len(s.pickedRooms()); n > 0 {
		keys = append(keys, [2]string{"b", "block the " + plural(n, "marked")}, [2]string{"x", "delete the " + plural(n, "marked")})
	} else if r, ok := s.current(); ok {
		keys = append(keys, [2]string{"b", map[bool]string{true: "unblock", false: "block"}[r.Blocked]},
			[2]string{"e", "rename"}, [2]string{"h", "delete old history"}, [2]string{"x", "delete room"}, [2]string{"i", "read again"})
		if s.cardH > 0 {
			keys = append(keys, [2]string{"pgup pgdn", "scroll the card"})
		}
	}
	if r, ok := s.current(); ok {
		keys = append(keys, [2]string{"space", map[bool]string{true: "unmark", false: "mark"}[s.picked[r.ID]]})
	}
	keys = append(keys, [2]string{"f", map[bool]string{true: "all " + s.kind() + "s", false: "needing care"}[s.care]})
	if !s.spaces {
		keys = append(keys, [2]string{"T", "import from Telegram"})
	}
	if len(s.abandoned()) > 0 {
		keys = append(keys, [2]string{"X", "delete rooms none of yours are in"})
	}
	keys = append(append(keys, [2]string{"o", "sort"}, [2]string{"g", roomViews[(s.shape+1)%len(roomViews)]}, [2]string{"r", "reload"}), viaKeys(s.cfg, s.name())...)
	if s.search.Value() != "" {
		keys = append(keys, [2]string{"esc", "clear search"})
	} else if s.within != nil {
		keys = append(keys, [2]string{"esc", "all rooms"})
	} else if len(s.picked) > 0 {
		keys = append(keys, [2]string{"esc", "unmark all"})
	}
	return keys
}

// shows is whether the room is the screen's kind: a space on Spaces, and
// on Rooms one of the space it's narrowed to.
func (s *roomsScreen) shows(r deploy.Room) bool {
	return (!s.spaces || r.Space()) && (s.within == nil || slices.Contains(s.within, r.ID))
}

// abandoned are the rooms none of this server's people are in, which
// only take space.
func (s *roomsScreen) abandoned() []deploy.Room {
	var out []deploy.Room
	for _, r := range s.all {
		if r.Local == 0 && !r.Blocked && s.shows(r) {
			out = append(out, r)
		}
	}
	return out
}

func (s *roomsScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.form, s.confirm, s.info = nil, "", ""
	if s.within != nil { // opened afresh: every room, not a space's
		s.within, s.inSpace = nil, ""
		s.sortRooms("")
	}
	if srv := config.Active(); srv != s.server {
		s.server, s.all, s.list, s.loaded, s.cursor, s.picked, s.details, s.within = srv, nil, nil, false, 0, nil, nil, nil
		p, n := viewPrefs(), strings.ToLower(s.name())
		s.sortBy, s.shape, s.care = pref(p, n+".sort", len(roomSorts)), pref(p, n+".view", len(roomViews)), p[n+".care"] == 1
		s.rev = p[n+".rev"] == 1
		if rooms, at, ok := loadCache[[]deploy.Room]("rooms"); ok {
			s.all, s.loaded = rooms, true // shown while the fresh list loads
			s.sortRooms("")
			known(s.name(), at)
		}
	}
	if !deploy.HasAdminAPI(c) && !deploy.RoomAdmin(c) || s.loaded && fresh(s.name()) {
		return nil
	}
	return s.reload()
}

func (s *roomsScreen) login() deploy.AdminLogin {
	return deploy.AdminLogin{User: s.cfg.AdminUser, Password: s.cfg.AdminPassword, Token: s.cfg.AdminToken, Via: s.cfg.AdminVia["Rooms"]}
}

// saveToken keeps the session the admin script opened, as Users does.
func (s *roomsScreen) saveToken(t string) {
	if t != "" && s.cfg.AdminToken != t {
		s.cfg.AdminToken = t
		_ = s.cfg.Save()
	}
}

func (s *roomsScreen) reload() tea.Cmd {
	s.err = nil
	if s.loaded {
		s.syncing = true
	} else {
		s.busy = true
	}
	s.gen++
	cfg, login, srv, gen, to := *s.cfg.Clone(), s.login(), s.server, s.gen, s.name()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		var db *deploy.DBSize
		done := make(chan struct{})
		go func() { // the database's own size, alongside: Synapse's Postgres only
			defer close(done)
			if cfg.Homeserver == "synapse" && !cfg.APIOnly {
				dbLogin := login
				db, _ = deploy.ReadDBSize(ctx, &cfg, &dbLogin)
			}
		}()
		list, err := deploy.ListRooms(ctx, &cfg, &login)
		<-done
		return roomsMsg{to, srv, gen, list, db, login.Token, err}
	})
}

// do runs a change, then reloads the list.
func (s *roomsScreen) do(info string, fn func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error) tea.Cmd {
	s.busy, s.err, s.info = true, nil, ""
	changeStarted(s.name())
	cfg, login, to := *s.cfg.Clone(), s.login(), s.name()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		err := fn(ctx, &cfg, &login)
		return roomOpMsg{to, info, login.Token, err}
	})
}

func (s *roomsScreen) current() (deploy.Room, bool) {
	if s.cursor < 0 || s.cursor >= len(s.list) {
		return deploy.Room{}, false
	}
	return s.list[s.cursor], true
}

// rename sets the name and topic the form changed.
func (s *roomsScreen) rename() tea.Cmd {
	r, ok := s.current()
	name, topic, was := s.form.value("name"), s.form.value("topic"), s.wasTopic
	s.form, s.confirm = nil, ""
	if !ok {
		return nil
	}
	keep := topic == "" && was == "" // blank, unread: kept
	if name == r.Name && (topic == was || keep) {
		return nil
	}
	return s.do(r.Title()+" renamed", func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
		if name != r.Name {
			if err := deploy.Rename(ctx, c, login, r.ID, "room name", r.Name, name); err != nil {
				return err
			}
		}
		if topic != was && !keep {
			return deploy.Rename(ctx, c, login, r.ID, "topic", was, topic)
		}
		return nil
	})
}

// purge deletes the history the form asks for.
func (s *roomsScreen) purge() tea.Cmd {
	r, ok := s.current()
	days, err := strconv.Atoi(strings.TrimSpace(s.form.value("days")))
	if err != nil || days < 1 {
		s.err = fmt.Errorf("days should be a whole number above 0")
		return nil
	}
	s.form = nil
	if !ok {
		return nil
	}
	before := time.Now().AddDate(0, 0, -days)
	return hold(s.name(), "Deleting "+r.Title()+"'s old messages", func() tea.Cmd {
		return s.do(fmt.Sprintf("messages older than %d days are being deleted from %s", days, r.Title()),
			func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
				return deploy.PurgeHistory(ctx, c, login, r.ID, before)
			})
	})
}

func (s *roomsScreen) deleteRoom() tea.Cmd {
	r, ok := s.current()
	if strings.TrimSpace(strings.ToLower(s.form.value("sure"))) != "delete" {
		s.err = fmt.Errorf("type the word delete, or press esc to keep the room")
		return nil
	}
	if s.confirm == "abandoned" || s.confirm == "pickdelete" {
		rooms, info := s.abandoned(), " none of your people are in are being deleted"
		if s.confirm == "pickdelete" {
			rooms, info = s.pickedRooms(), " are being deleted"
		}
		s.form, s.confirm = nil, ""
		var ids []string
		for _, r := range rooms {
			ids = append(ids, r.ID)
		}
		return hold(s.name(), "Deleting "+plural(len(ids), "room"), func() tea.Cmd {
			s.picked = nil
			return s.do(plural(len(ids), "room")+info, func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
				return deploy.DeleteRooms(ctx, c, login, ids)
			})
		})
	}
	s.form, s.confirm = nil, ""
	if !ok {
		return nil
	}
	return hold(s.name(), "Deleting "+r.Title(), func() tea.Cmd {
		return s.do(r.Title()+" is being deleted", func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
			return deploy.DeleteRoom(ctx, c, login, r.ID)
		})
	})
}

func (s *roomsScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case roomsMsg:
		if m.server != s.server || m.gen != s.gen {
			return nil
		}
		s.busy, s.syncing, s.err = false, false, m.err
		s.saveToken(m.token)
		if m.err == nil {
			noteFetched(s.name())
			s.lit = changed(s.all, m.list, func(r deploy.Room) string { return r.ID })
			s.all, s.loaded, s.db = m.list, true, m.db
			saveCache("rooms", s.all) // for ctrl+k
			s.cursor = min(s.cursor, max(0, len(s.list)-1))
			s.sortRooms("")
			return flashOff(s.name(), s.lit)
		}
		return nil
	case flashOffMsg:
		s.lit = nil
		return nil
	case roomDetailsMsg:
		if in := s.details[m.id]; in != nil && m.server == s.server {
			s.saveToken(m.token)
			took(in, m.d, m.err, m.id)
			keepCard(m.id, m.d, m.err)
		}
		return nil
	case roomOpMsg:
		s.busy = false
		s.saveToken(m.token)
		if m.err != nil {
			s.err = m.err
			return nil
		}
		s.info = "✓ " + m.info
		return s.reload()
	case spinner.TickMsg:
		return spinning(s.busy || s.syncing || s.tg != nil, &s.spin, m)
	case tgProgressMsg, tgDoneMsg:
		return s.tgUpdate(msg)
	case formDoneMsg:
		if s.form != nil && s.confirm == "telegram" {
			return s.importTG()
		}
		if s.form != nil && s.confirm == "rename" {
			return s.rename()
		}
		if s.form != nil && (s.confirm == "delete" || s.confirm == "abandoned" || s.confirm == "pickdelete") {
			return s.deleteRoom()
		}
		if s.form != nil {
			return s.purge()
		}
		return nil
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		if s.searching {
			var cmd tea.Cmd
			s.search, cmd = s.search.Update(msg)
			return cmd
		}
		return nil
	}
	if s.searching {
		switch k.String() {
		case "enter", "esc", "up", "down":
			s.searching = false
			s.search.Blur()
			if k.String() == "esc" {
				s.search.SetValue("")
			}
			s.cursor = 0
			s.sortRooms("")
			return nil
		}
		var cmd tea.Cmd
		s.search, cmd = s.search.Update(msg)
		s.cursor = 0
		s.sortRooms("")
		return cmd
	}
	if s.form != nil {
		if k.String() == "esc" {
			s.form, s.err, s.confirm = nil, nil, ""
			return nil
		}
		return s.form.Update(msg)
	}
	if s.confirm != "" {
		r, ok := s.current()
		switch k.String() {
		case "enter", "y":
			if s.confirm == "pickblock" {
				s.confirm = ""
				var ids []string
				for _, r := range s.pickedRooms() {
					ids = append(ids, r.ID)
				}
				s.picked = nil
				return s.do(plural(len(ids), "room")+" blocked", func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
					return deploy.BlockRooms(ctx, c, login, ids)
				})
			}
			s.confirm = ""
			if !ok {
				return nil
			}
			info := map[bool]string{true: r.Title() + " is blocked", false: r.Title() + " can be joined again"}[!r.Blocked]
			return s.do(info, func(ctx context.Context, c *config.Config, login *deploy.AdminLogin) error {
				return deploy.BlockRoom(ctx, c, login, r.ID, !r.Blocked)
			})
		case "esc", "n":
			s.confirm = ""
		default:
			if next := cursorKey(k.String(), s.cursor, len(s.list)); next != s.cursor { // moving away cancels
				s.confirm, s.cursor = "", next
			}
		}
		return nil
	}
	if s.cardH > 0 && scrollKey(k.String(), &s.cardTop, s.cardH) {
		return nil
	}
	s.cursor = cursorKey(k.String(), s.cursor, len(s.list))
	switch k.String() {
	case "space":
		if r, ok := s.current(); ok {
			if s.picked == nil {
				s.picked = map[string]bool{}
			}
			if s.picked[r.ID] = !s.picked[r.ID]; !s.picked[r.ID] {
				delete(s.picked, r.ID)
			}
			s.cursor = min(s.cursor+1, len(s.list)-1)
		}
		return nil
	case "esc":
		if s.search.Value() == "" && s.within != nil && len(s.picked) == 0 {
			r, _ := s.current()
			s.within, s.inSpace = nil, ""
			s.sortRooms(r.ID)
			return nil
		}
		if s.search.Value() == "" {
			s.picked = nil
			return nil
		}
		r, _ := s.current()
		s.search.SetValue("")
		s.sortRooms(r.ID)
		return nil
	case "/":
		if s.loaded {
			s.searching = true
			return s.search.Focus()
		}
	}
	if s.busy || !deploy.HasAdminAPI(s.cfg) && !deploy.RoomAdmin(s.cfg) {
		return nil
	}
	_, ok = s.current()
	if k.String() == "o" || k.String() == "O" { // sorting needs no server
		r, _ := s.current()
		if k.String() == "o" {
			s.sortBy, s.rev = (s.sortBy+1)%len(roomSorts), false
		} else {
			s.rev = !s.rev
		}
		s.sortRooms(r.ID)
		return nil
	}
	if k.String() == "g" || k.String() == "G" {
		step := map[bool]int{true: 1, false: len(roomViews) - 1}[k.String() == "g"]
		s.shape = (s.shape + step) % len(roomViews)
		return nil
	}
	if k.String() == "f" {
		r, _ := s.current()
		s.care, s.cursor = !s.care, 0
		s.sortRooms(r.ID)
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
	case "b":
		if len(s.pickedRooms()) > 0 {
			s.confirm = "pickblock"
		} else if ok {
			s.confirm = "block"
		}
	case "e":
		if r, ok := s.current(); ok {
			s.err, s.info = nil, ""
			topic, help := "", "Blank keeps it: it isn't read yet."
			if in := s.details[r.ID]; in != nil && in.d != nil {
				topic, help = in.d.Topic, ""
			}
			s.form, s.confirm = newForm(textField("name", "Name", r.Name, "", "Set as your admin account, which must be in the room with the power to."),
				textField("topic", "Topic", topic, "", help)), "rename"
			s.wasTopic = topic
		}
	case "x": // can't be undone: the word is typed, not a key pressed twice
		if len(s.pickedRooms()) > 0 {
			s.err, s.info = nil, ""
			sure := textField("sure", "Type delete to confirm", "", "", "")
			sure.required = true
			s.form, s.confirm = newForm(sure), "pickdelete"
		} else if ok {
			s.err, s.info = nil, ""
			sure := textField("sure", "Type delete to confirm", "", "", "")
			sure.required = true
			s.form, s.confirm = newForm(sure), "delete"
		}
	case "X":
		if n := len(s.abandoned()); n > 0 {
			s.err, s.info = nil, ""
			sure := textField("sure", "Type delete to confirm", "", "", "")
			sure.required = true
			s.form, s.confirm = newForm(sure), "abandoned"
		}
	case "enter":
		if r, ok := s.current(); ok && s.spaces {
			return func() tea.Msg { return spaceRoomsMsg{r} }
		}
	case "T":
		if s.tg == nil && !s.spaces {
			s.tgForm()
		}
		return nil
	case "i":
		if r, ok := s.current(); ok {
			return s.loadDetails(r.ID)
		}
	case "h":
		if ok {
			s.err, s.info = nil, ""
			days := textField("days", "Older than", "180", "180", "Days. Messages sent from this server stay, as other servers may not have them; the rest are deleted from this server's database.")
			days.required = true
			s.form = newForm(days)
		}
	}
	return nil
}

// sortRooms orders the list by roomSorts[sortBy], keeping the cursor on
// the room with the given ID.
func (s *roomsScreen) sortRooms(keep string) {
	sort.SliceStable(s.all, func(i, j int) bool {
		a, b := s.all[i], s.all[j]
		switch roomSorts[s.sortBy] {
		case "quietest": // unknown last
			if a.Active.IsZero() != b.Active.IsZero() {
				return b.Active.IsZero()
			}
			return a.Active.Before(b.Active)
		case "members":
			return a.Members > b.Members
		case "newest":
			return a.Created.After(b.Created)
		case "media":
			return a.MediaBytes > b.MediaBytes
		case "name":
			return strings.ToLower(a.Title()) < strings.ToLower(b.Title())
		case "local":
			return a.Local > b.Local
		case "servers":
			return len(a.Servers) > len(b.Servers)
		case "events":
			return a.Events > b.Events
		case "files":
			return a.MediaCount > b.MediaCount
		case "kind":
			return textOrder(roomKind(a), roomKind(b)) < 0
		case "creator":
			return textOrder(a.Creator, b.Creator) < 0
		case "alias":
			return textOrder(a.Alias, b.Alias) < 0
		case "id":
			return textOrder(a.ID, b.ID) < 0
		case "rooms":
			return len(a.Children) > len(b.Children)
		case "week": // growing most first, unknown last
			if (a.Week < 0) != (b.Week < 0) {
				return b.Week < 0
			}
			return a.Week-a.LastWeek > b.Week-b.LastWeek
		}
		return a.Bytes() > b.Bytes()
	})
	if s.rev {
		slices.Reverse(s.all)
	}
	now, q := time.Now(), strings.ToLower(strings.TrimSpace(s.search.Value()))
	s.list = slices.DeleteFunc(slices.Clone(s.all), func(r deploy.Room) bool {
		return !s.shows(r) || s.care && len(r.Problems(now)) == 0 ||
			q != "" && !strings.Contains(strings.ToLower(r.Name+" "+r.Alias+" "+r.ID), q) && fuzzy(q, r.Title()) == nil
	})
	s.cursor = min(s.cursor, max(0, len(s.list)-1))
	for i, r := range s.list {
		if r.ID == keep {
			s.cursor = i
		}
	}
}

func (s *roomsScreen) pickRow(id string) bool {
	if s.form != nil || s.confirm != "" || s.busy || s.shape > 0 {
		return false
	}
	_, _, ok := rowClick(id, "row:", &s.cursor, len(s.list))
	return ok
}
func (s *roomsScreen) rowKeys() string { return "enter space e b h x i" }

func (s *roomsScreen) click(id string) (tea.Cmd, bool) {
	if s.form != nil || s.confirm != "" || s.busy {
		return nil, false
	}
	if again, ok := sortClick(id, roomSorts, roomSortCol, &s.sortBy); ok {
		return s.update(sortKey(again)), true
	}
	if s.shape > 0 && strings.HasPrefix(id, "row:") { // a room in a picture: back to the list, on it
		s.shape = 0
	}
	return listClick(id, &s.cursor, len(s.list), s.update)
}

func (s *roomsScreen) view(w, h int) string {
	if !deploy.HasAdminAPI(s.cfg) && !deploy.RoomAdmin(s.cfg) {
		return sMuted.Width(min(w, 70)).Render("Room admin uses Synapse's admin API, and this server runs " + homeserverName(s.cfg.Homeserver) + ".")
	}
	if s.form != nil {
		r, _ := s.current()
		head := sSub.Render("Delete old messages in "+r.Title()) + "\n"
		if s.confirm == "abandoned" {
			n := len(s.abandoned())
			head = confirmView(w, sWarn.Render(fmt.Sprintf("Delete the %s none of your people are in?", plural(n, "room"))),
				sSub.Render("Their messages are removed from this server, and they're blocked so they can't be joined again. Other servers keep their copies. This can't be undone.")) + "\n"
		}
		if s.confirm == "pickdelete" {
			ps := s.pickedRooms()
			head = confirmView(w, sWarn.Render(fmt.Sprintf("Delete the %s you marked?", plural(len(ps), "room"))), sSub.Render(roomNames(ps)),
				sSub.Render("Your people in them are made to leave, their messages are removed from this server, and they're blocked so they can't be joined again. This can't be undone.")) + "\n"
		}
		if s.confirm == "rename" {
			head = sSub.Render("Rename "+r.Title()) + "\n" + sMuted.Render("The audit log keeps what it was: u there puts it back.") + "\n"
		}
		if s.confirm == "telegram" {
			head = sSub.Render("Import a Telegram group") + "\n" + sMuted.Width(min(w, 90)).Render("Its messages are sent into a new room by you, each led by who wrote it and when, with replies quoted and photos and files uploaded. Telegram's people aren't on Matrix: invite those who are, or give the room an address to share.") + "\n"
		}
		if s.confirm == "delete" {
			head = confirmView(w, sWarn.Render("Delete "+r.Title()+"?"),
				sSub.Render(fmt.Sprintf("Its %d people on this server are made to leave, its messages are removed from this server, and it's blocked so it can't be joined again. This can't be undone.", r.Local))) + "\n"
		}
		if s.err != nil {
			head += sBad.Render("✗ "+s.err.Error()) + "\n"
		}
		return head + "\n" + s.form.View(w, h-3)
	}
	foot := s.footer(w)
	if !s.loaded {
		return strings.TrimSuffix(foot+"\n\n"+skeleton(w, h-4), "\n\n")
	}
	search := mark("key:/", keyChip("/")+sMuted.Render(" search"))
	if s.searching || s.search.Value() != "" {
		s.search.SetWidth(max(8, min(30, w/3)))
		search = s.search.View()
	}
	top := search + "   " + sMuted.Render(plural(len(s.list), s.kind()))
	if s.within != nil {
		top += sMuted.Render(" in ") + sTitle.Render(s.inSpace)
	}
	var total int64
	for _, r := range s.list {
		total += r.Bytes()
	}
	if total > 0 {
		top += sMuted.Render(" · " + humanBytes(total) + " on disk")
	}
	top += "   " + mark("key:o", keyChip("o")+sMuted.Render(" by ")+sAccent.Render(roomSorts[s.sortBy])) +
		"   " + mark("key:g", keyChip("g")+sMuted.Render(" ")+sMuted.Render("view ")+sAccent.Render(roomViews[s.shape]))
	now, care := time.Now(), 0
	for _, r := range s.all {
		if len(r.Problems(now)) > 0 && s.shows(r) {
			care++
		}
	}
	if care > 0 || s.care {
		shown := sMuted.Render(fmt.Sprintf(" %d need care", care))
		if s.care {
			shown = sAccent.Render(fmt.Sprintf(" only the %d needing care", care))
		}
		top += "   " + mark("key:f", keyChip("f")+shown)
	}
	if n := len(s.abandoned()); n > 0 {
		top += "   " + mark("key:X", keyChip("X")+sMuted.Render(fmt.Sprintf(" delete %d abandoned", n)))
	}
	if d := s.dbLine(w); d != "" {
		top += "\n" + d
	}
	listH := max(3, h-lipgloss.Height(top)-lipgloss.Height(foot)-4)
	var body string
	switch {
	case len(s.list) == 0 && s.search.Value() != "":
		body = sMuted.Render("No room matches " + strings.TrimSpace(s.search.Value()) + ".")
	case len(s.list) == 0 && s.care:
		body = emptyState(artSparkle, sGood.Render("✓ No room needs care."), listH)
	case len(s.list) == 0 && s.spaces:
		body = emptyState(artOrbit, sMuted.Width(min(w, 70)).Render("There are no spaces on the server yet. A space gathers rooms under one name; create one in Element with + › New space."), listH)
	case len(s.list) == 0 && s.within != nil:
		body = sMuted.Render(s.inSpace + " holds no rooms this server knows of.")
	case len(s.list) == 0:
		body = emptyState(artDoor, sMuted.Render("The server isn't in any rooms yet."), listH)
	case s.shape > 0:
		s.cardH = 0
		body = strings.Join(roomPicture(roomViews[s.shape], s.pictured(), s.cursor, s.cfg.Domain, w, listH), "\n")
	case w >= 84 && !s.narrow:
		lw := w - 2 - max(44, min(56, w*2/5)) // the list gets the room: a card reads in 44
		card := ""
		if r, ok := s.current(); ok {
			card = s.card(r, w-lw-2, listH)
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(lw+2).Render(s.listView(lw, listH, false)), card)
	default:
		s.cardH = 0 // the card is under its row: the keys move the list
		body = s.listView(w, listH, true)
	}
	out := top + "\n\n" + body
	if foot != "" {
		out += "\n\n" + foot
	}
	return out
}

// dbLine is the database's size and where it goes, with what shrinks it.
func (s *roomsScreen) dbLine(w int) string {
	if s.db == nil || s.db.Total <= 0 {
		return ""
	}
	out := sMuted.Render("Database ") + sTitle.Render(humanBytes(s.db.Total))
	for _, t := range s.db.Tables[:min(3, len(s.db.Tables))] {
		out += sMuted.Render(" · "+t.Name+" ") + sTitle.Render(humanBytes(t.Bytes))
	}
	out = truncateANSI(out, w)
	for _, t := range s.db.Tables {
		if t.Name == "state_groups_state" && t.Bytes*10 > s.db.Total*4 && !s.cfg.Components["auto-compressor"] {
			out += "\n" + sFaint.Render(truncate("Mostly room state: Manage › C compresses it, then V gives the space back.", w))
		}
	}
	return out
}

func (s *roomsScreen) footer(w int) string {
	var status string
	switch {
	case s.tg != nil:
		status = s.tgStatus(w)
	case s.busy:
		status = s.spin.View() + sMuted.Render(" talking to Synapse on the server…")
	case s.syncing:
		status = s.spin.View() + sFaint.Render(" updating the list")
	case s.err != nil:
		status = sBad.Render("✗ " + s.err.Error())
		if _, bad := s.err.(deploy.ErrAdminLogin); bad || s.cfg.AdminUser == "" {
			status += "\n" + sMuted.Render("Sign in on Users first; Rooms uses the same admin account.")
		}
	case s.info != "":
		status = sGood.Render(s.info)
	}
	if s.confirm == "pickblock" {
		ps := s.pickedRooms()
		return confirmView(w, sWarn.Render(fmt.Sprintf("Block the %s you marked?", plural(len(ps), "room"))), sSub.Render(roomNames(ps)),
			sSub.Render("Nobody on this server can join them any more; who's in them stays."), "", confirmKeys("enter", "block them"))
	}
	r, ok := s.current()
	if s.confirm == "" || !ok {
		return status
	}
	if r.Blocked {
		return confirmView(w, sWarn.Render("Unblock "+r.Title()+"?"), "", confirmKeys("enter", "unblock"))
	}
	return confirmView(w, sWarn.Render("Block "+r.Title()+"?"),
		sSub.Render("Nobody on this server can join it any more; who's in it stays."), "", confirmKeys("enter", "block"))
}

func (s *roomsScreen) listView(w, h int, inline bool) string {
	if !inline || tight {
		cols := s.cols(w - colGap)
		row := func(i int) []string { return s.rowCells(s.list[i], cols, i == s.cursor) }
		return tableView(cols, sortedTitle(roomSortCol(roomSorts[s.sortBy]), s.rev), len(s.list), row, s.cursor, h, w, func(i int) string { return "row:" + fmt.Sprint(i) })
	}
	var lines []string
	cur := 0
	for i, r := range s.list {
		id := "row:" + fmt.Sprint(i)
		if i == s.cursor {
			cur = len(lines)
			if inline && !tight {
				lines = append(lines, markLines(id, s.card(r, min(w, maxFormWidth), 0)))
				continue
			}
			lines = append(lines, markRow(id, sAccent.Render("▌")+" "+s.rowLine(r, w-2, true), w))
			continue
		}
		lines = append(lines, markRow(id, "  "+s.rowLine(r, w-2, false), w))
	}
	return colHeader(s.cols(w-2), sortedTitle(roomSortCol(roomSorts[s.sortBy]), s.rev)) + "\n" + windowAround(strings.Join(lines, "\n"), cur, h-1)
}

func roomDot(r deploy.Room) string {
	if r.Blocked {
		return sFaint.Render("⊘")
	}
	if len(r.Problems(time.Now())) > 0 {
		return sWarn.Render("!")
	}
	return sGood.Render("#")
}

// exportRows are the rooms as filtered and sorted, for E.
func (s *roomsScreen) exportRows() [][]string {
	all := s.allCols()
	all[0].w = 1000
	var out [][]string
	for _, r := range s.list {
		out = append(out, append([]string{r.Title()}, s.rowCells(r, all, false)[1:]...))
	}
	return out
}

// roomKind is who can find and read a room, and whether it's blocked.
func roomKind(r deploy.Room) string {
	kind := []string{map[bool]string{true: "public", false: "private"}[r.Public]}
	if r.Encrypted {
		kind = append(kind, "encrypted")
	}
	if !r.Federated {
		kind = append(kind, "local only")
	}
	if r.Blocked {
		kind = append(kind, "blocked")
	}
	return strings.Join(kind, ", ")
}

// roomSortCol is the column each sort lights.
func roomSortCol(sort string) string {
	return map[string]string{"newest": "created", "quietest": "active"}[sort] + map[bool]string{true: sort}[sort != "newest" && sort != "quietest"]
}

func (s *roomsScreen) cols(w int) []col {
	return shownCols(s.name(), w, roomSortCol(roomSorts[s.sortBy]), s.allCols()...)
}

func (s *roomsScreen) allCols() []col {
	return []col{{title: "name"}, {title: "rooms", w: 5, right: true, off: !s.spaces}, {title: "members", w: 7, right: true}, {title: "size", w: 8, right: true},
		{title: "media", w: 9, right: true}, {title: "created", w: 10}, {title: "active", w: 10},
		{title: "local", w: 5, right: true, off: true}, {title: "servers", w: 7, right: true, off: true},
		{title: "events", w: 7, right: true, off: true}, {title: "files", w: 6, right: true, off: true},
		{title: "kind", w: 18, off: true}, {title: "creator", w: 22, off: true}, {title: "alias", w: 22, off: true},
		{title: "id", w: 24, off: true}, {title: "week", w: 8, right: true}}
}

func (s *roomsScreen) rowLine(r deploy.Room, w int, on bool) string {
	cols := s.cols(w)
	return cells(cols, s.rowCells(r, cols, on)...)
}

func (s *roomsScreen) rowCells(r deploy.Room, cols []col, on bool) []string {
	name := lipgloss.NewStyle().Foreground(cText)
	if on {
		name = sTitle
	}
	if r.Blocked {
		name = sFaint
	}
	date := func(t time.Time) string {
		if t.IsZero() {
			return sFaint.Render("unknown")
		}
		return sMuted.Render(t.Format("2006-01-02"))
	}
	size := sFaint.Render("?")
	if r.DataBytes >= 0 {
		size = sMuted.Render(humanBytes(r.Bytes()))
	}
	tick := "  "
	if marksHere()[r.ID].Pin {
		tick = sWarn.Render("★") + " "
	}
	if s.lit[r.ID] && !on {
		tick, name = sPink.Render("•")+" ", sPink
	}
	if s.picked[r.ID] {
		tick, name = sAccent.Render("✓")+" ", sAccent
	}
	servers, files := sFaint.Render("?"), sFaint.Render("?")
	if r.Servers != nil {
		servers = sMuted.Render(fmt.Sprint(len(r.Servers)))
	}
	if r.MediaCount >= 0 {
		files = sMuted.Render(fmt.Sprint(r.MediaCount))
	}
	orDash := func(v string) string {
		if v == "" {
			return sFaint.Render("–")
		}
		return sMuted.Render(v)
	}
	badge := ""
	if cols[0].w >= 24 { // else the name needs the room more
		badge = initials(r.Title(), r.ID)
	}
	title := truncate(r.Title(), max(1, cols[0].w-3-lipgloss.Width(badge)))
	cell := name.Render(title)
	if at := fuzzy(strings.TrimSpace(s.search.Value()), title); at != nil { // the letters the search found
		cell = highlight(title, at, name, sPink.Bold(true).Underline(true))
	}
	return []string{roomDot(r) + tick + badge + cell, sMuted.Render(fmt.Sprint(len(r.Children))),
		sMuted.Render(fmt.Sprint(r.Members)), size, sMuted.Render(roomMedia(r, true)), date(r.Created), date(r.Active),
		sMuted.Render(fmt.Sprint(r.Local)), servers, sMuted.Render(fmt.Sprint(r.Events)), files,
		sMuted.Render(roomKind(r)), orDash(r.Creator), orDash(r.Alias), sMuted.Render(r.ID), roomPulse(r)}
}

// roomPulse is the room's messages this week, and which way from the last.
func roomPulse(r deploy.Room) string {
	switch {
	case r.Week < 0:
		return sFaint.Render("?")
	case r.Week > r.LastWeek*6/5 && r.Week > 2:
		return sGood.Render(fmt.Sprintf("%d ↑", r.Week))
	case r.Week < r.LastWeek*4/5:
		return sFaint.Render(fmt.Sprintf("%d ↓", r.Week))
	}
	return sMuted.Render(fmt.Sprintf("%d  ", r.Week))
}

// roomFix is what helps with a room's problem.
func roomFix(p string) string {
	switch {
	case strings.HasPrefix(p, "none"):
		return "x deletes it, X all such rooms"
	case strings.HasPrefix(p, "heavy state"):
		return "Maintenance's state compressor shrinks it"
	case strings.HasPrefix(p, "a lot of media"):
		return "Media shows what, and clears old files"
	}
	return "h deletes old history"
}

// roomMedia is the size of the files a room's messages link to. An
// encrypted room's are hidden from the server, so there it's at least.
func roomMedia(r deploy.Room, short bool) string {
	switch {
	case r.MediaCount < 0:
		return "media unknown"
	case r.MediaCount == 0 && r.Encrypted:
		if short {
			return "encrypted"
		}
		return sMuted.Render("hidden: encrypted")
	case r.MediaCount == 0:
		return "no media"
	case short:
		return humanBytes(r.MediaBytes)
	}
	out := sTitle.Render(humanBytes(r.MediaBytes)) + sMuted.Render(" in "+plural(r.MediaCount, "file"))
	if r.Encrypted {
		out = sMuted.Render("at least ") + out // its encrypted messages' files are hidden
	}
	return out
}

// card is the selected room's: h > 0, beside the list, h tall with all
// the details, scrolled; 0, under its row, the list's alone.
func (s *roomsScreen) card(r deploy.Room, w, h int) string {
	inner := w - 4
	head := roomDot(r) + "  " + gradient(truncate(r.Title(), inner-4))
	if r.Blocked {
		head = roomDot(r) + "  " + sFaint.Render(truncate(r.Title(), inner-14)) + "  " + tagChip("blocked", cAmber)
	}
	lines := []string{head}
	if r.Alias != "" && r.Name != "" {
		lines = append(lines, "   "+sMuted.Render(truncate(r.Alias, inner-3)))
	}
	lines = append(append(lines, noteLines(r.ID, inner)...), "")
	kv := func(k, v string) { lines = append(lines, sMuted.Render(fmt.Sprintf("%-11s", k))+v) }
	here := sMuted.Render(fmt.Sprintf("  %d from here", r.Local))
	if r.Local < 0 {
		here = ""
	}
	if r.Space() {
		kv("Holds", sTitle.Render(plural(len(r.Children), "room"))+sMuted.Render(", enter shows them"))
	}
	kv("Members", sTitle.Render(fmt.Sprint(r.Members))+here)
	if r.DataBytes >= 0 {
		size := sTitle.Render(humanBytes(r.Bytes())) + sMuted.Render(" on disk")
		if r.Encrypted {
			size = sMuted.Render("at least ") + size // its encrypted messages' files are hidden
		}
		kv("Size", size)
		kv("History", sTitle.Render(humanBytes(r.DataBytes))+sMuted.Render(" in the database"))
	} else {
		kv("Size", sTitle.Render(fmt.Sprint(r.Events))+sMuted.Render(" state events"))
	}
	if !r.Created.IsZero() {
		kv("Created", sTitle.Render(r.Created.Format("2006-01-02")))
	}
	if !r.Active.IsZero() {
		kv("Active", sTitle.Render(r.Active.Format("2006-01-02")))
	}
	if r.MediaCount >= 0 {
		kv("Media", roomMedia(r, false))
	}
	var tags []string
	for _, t := range []struct {
		on   bool
		name string
	}{{r.Public, "public"}, {r.Encrypted, "encrypted"}, {!r.Federated, "this server only"}} {
		if t.on {
			tags = append(tags, t.name)
		}
	}
	if len(tags) > 0 {
		kv("", sMuted.Render(strings.Join(tags, " · ")))
	}
	if r.Creator != "" {
		kv("Made by", sTitle.Render(truncate(r.Creator, inner-11)))
	}
	kv("ID", sFaint.Render(truncate(r.ID, inner-11)))
	for i, p := range r.Problems(time.Now()) {
		if i == 0 {
			lines = append(lines, "")
		}
		lines = append(lines, sWarn.Render(truncate("! "+p, inner)), sFaint.Render(truncate("  "+roomFix(p), inner)))
	}
	lines = append(lines, "")
	block := map[bool]string{true: "unblock", false: "block"}[r.Blocked]
	lines = append(lines, mark("key:b", keyChip("b")+" "+sMuted.Render(block))+"   "+
		mark("key:h", keyChip("h")+" "+sMuted.Render("old history"))+"   "+mark("key:x", keyChip("x")+" "+sMuted.Render("delete")))
	if h == 0 {
		return picked(withPicture(lines, r.ID, inner), w)
	}
	if s.cardID != r.ID {
		s.cardID, s.cardTop = r.ID, 0
	}
	s.cardH = h
	return scrollCard(withPicture(append(lines, s.roomDetails(r, inner)...), r.ID, inner), w, h, &s.cardTop)
}

func (s *roomsScreen) scrollCard(n int) { s.cardTop = max(0, s.cardTop+n) } // the card keeps it in range when drawn

func (s *roomsScreen) animating() bool {
	return !s.loaded && s.busy || // the placeholder rows shimmer
		s.loaded && roomViews[s.shape] == "constellation" && s.form == nil // the stars twinkle
}

// pictured is the rooms g's pictures draw: the list, and on Spaces the
// spaces' rooms after it, for the constellation to gather round them.
func (s *roomsScreen) pictured() []deploy.Room {
	if !s.spaces || roomViews[s.shape] != "constellation" {
		return s.list
	}
	in := map[string]bool{}
	for _, r := range s.list {
		for _, id := range r.Children {
			in[id] = true
		}
	}
	out := slices.Clip(s.list)
	for _, r := range s.all {
		if in[r.ID] && !r.Space() {
			out = append(out, r)
		}
	}
	return out
}
