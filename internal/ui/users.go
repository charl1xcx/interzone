package ui

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/catalog"
	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Users ──────────────────────────────────────────────────────────
//
// Everyone on the server: a strip of totals, the people with what they
// use, and the bridges' accounts folded into one group per bridge. The
// person under the cursor opens into a card with their details and what
// can be done to their account; beside the list on a wide terminal, in
// its place on a phone.

type usersMsg struct {
	server string
	gen    int // of the reload that asked
	list   *deploy.UserList
	token  string
	err    error
}

func (usersMsg) owner() string { return "Users" }

type userOpMsg struct {
	op       *userOp
	info     string
	password string // shown once after a reset or a new account
	token    string
	err      error
}

func (userOpMsg) owner() string { return "Users" }

type userMode int

const (
	usersList userMode = iota
	usersLogin
	usersConfirm
	usersNew
	usersAPI
	usersNotice
	usersBulk   // deactivating everyone shown, the word typed
	usersRename // e: the display name
)

type userOp struct {
	desc     string
	user     string
	body     map[string]any
	password string
	signOut  bool   // end every session instead of changing the account
	notice   string // sent to to as a server notice, instead
	to       []string
	bulk     []string  // deactivated, instead
	rename   [2]string // the display name from, to, instead
}

// userFilters and userSorts are what f and o step through.
var (
	userFilters = []string{"everyone", "admins", "active", "inactive", "gone 6 months", "gone a year", "deactivated", "new in a day", "new in a month"} // new ones last: the saved filter is an index
	userSorts   = []string{"last seen", "name", "joined", "media", "rooms", "devices", "id", "email", "files", "kind", "state"}                         // new ones last: the saved sort is an index
)

// activeFor is how recently someone must have been seen to count as active.
const activeFor = 30 * 24 * time.Hour

type usersScreen struct {
	memo   rowsMemo // rows() as last worked out
	cfg    *config.Config
	server string // whose users are listed
	login  deploy.AdminLogin
	list   *deploy.UserList
	lit    map[string]bool // people new or changed at the last reading (flash.go)
	cursor int
	mode   userMode
	form   *form
	op     *userOp

	search    textinput.Model
	searching bool
	filter    int
	sortBy    int
	rev       bool            // O: sortBy the other way round
	open      map[string]bool // bridges whose accounts are shown
	picked    map[string]bool // space: people marked for X
	narrow    bool

	busy     bool // a change is running, or the first list is loading
	syncing  bool // the shown list is being refreshed; it stays usable
	gen      int  // of the latest reload, so an older answer is dropped
	err      error
	info     string
	password string
	spin     spinner.Model

	details map[string]*info[deploy.UserDetails] // the card's, by ID (details.go)
	cardID  string                               // the card shown, scrolled cardTop lines
	cardTop int
	cardH   int
}

func newUsersScreen() *usersScreen {
	in := textinput.New()
	in.Prompt = "/ "
	inputStyles(&in, sAccent, lipgloss.NewStyle(), sFaint)
	in.Placeholder = "name or @id…"
	return &usersScreen{spin: newSpinner(), search: in, open: map[string]bool{}}
}

func (s *usersScreen) tool()         {}
func (s *usersScreen) name() string  { return "Users" }
func (s *usersScreen) title() string { return "Users on " + s.cfg.Domain }
func (s *usersScreen) typing() bool {
	return s.searching || s.form != nil && s.mode != usersList && s.mode != usersConfirm && s.form.typing() // every form, the token one too
}
func (s *usersScreen) handlesEsc() bool {
	return s.mode != usersList || s.searching || s.search.Value() != "" || len(s.picked) > 0
}
func (s *usersScreen) leave(*config.Config) {
	saveViewPrefs(map[string]int{"users.sort": s.sortBy, "users.filter": s.filter, "users.rev": map[bool]int{true: 1}[s.rev]})
}
func (s *usersScreen) setCompact(on bool) { s.narrow = on }
func (s *usersScreen) keys() [][2]string {
	switch {
	case s.mode == usersLogin:
		return [][2]string{{"tab/↑↓", "move"}, {"ctrl+r", "reveal"}, {"enter", "sign in"}, {"esc", "cancel"}}
	case s.mode == usersNew:
		return [][2]string{{"tab/↑↓", "move"}, {"space", "toggle"}, {"ctrl+r", "reveal"}, {"enter", "create"}, {"esc", "cancel"}}
	case s.mode == usersAPI:
		return [][2]string{{"tab/↑↓", "move"}, {"space", "toggle"}, {"ctrl+r", "reveal"}, {"enter", "save"}, {"esc", "cancel"}}
	case s.mode == usersNotice && !deploy.NoticesOn(s.cfg):
		return [][2]string{{"space", "toggle"}, {"enter", "save"}, {"esc", "cancel"}}
	case s.mode == usersNotice:
		return [][2]string{{"←→", "choose"}, {"tab", "next, then send"}, {"esc", "cancel"}}
	case s.mode == usersBulk:
		return [][2]string{{"enter", "deactivate them"}, {"esc", "cancel"}}
	case s.mode == usersRename:
		return [][2]string{{"enter", "save"}, {"esc", "cancel"}}
	case s.mode == usersConfirm:
		return [][2]string{{"enter", "do it"}, {"esc", "cancel"}}
	case s.searching:
		return [][2]string{{"enter", "done"}, {"esc", "clear"}}
	}
	keys := [][2]string{{"↑↓", "select"}}
	if r, ok := s.current(); ok && r.u == nil {
		keys = append(keys, [2]string{"enter", map[bool]string{true: "hide", false: "show"}[s.open[r.bridge]]})
	}
	keys = append(keys, [2]string{"/", "search"}, [2]string{"f", "filter"}, [2]string{"o", "sort"}, [2]string{"n", "new"})
	if r, ok := s.current(); ok && r.u != nil && r.u.Person() {
		keys = append(keys, [2]string{"space", map[bool]string{true: "unmark", false: "mark"}[s.picked[r.u.ID]]})
	}
	if r, ok := s.current(); ok && r.u != nil && r.u.Person() {
		keys = append(keys, [2]string{"p", "password"}, [2]string{"a", "admin"},
			[2]string{"d", map[bool]string{true: "reactivate", false: "deactivate"}[r.u.Deactivated]}, [2]string{"s", "sign out"})
		if s.cfg.Homeserver == "synapse" {
			keys = append(keys, [2]string{"e", "rename"})
		}
		if deploy.HasAdminAPI(s.cfg) {
			keys = append(keys, [2]string{"i", "read again"})
		}
		if s.cardH > 0 {
			keys = append(keys, [2]string{"pgup pgdn", "scroll the card"})
		}
	}
	if s.cfg.Homeserver == "synapse" {
		keys = append(keys, [2]string{"m", "server notice"})
	}
	if n := len(s.pickedIDs()); n > 0 {
		keys = append(keys, [2]string{"X", "deactivate the " + plural(n, "marked")})
	} else if len(s.stale()) > 0 {
		keys = append(keys, [2]string{"X", "deactivate them all"})
	}
	if s.search.Value() != "" {
		keys = append(keys, [2]string{"esc", "clear search"})
	} else if len(s.picked) > 0 {
		keys = append(keys, [2]string{"esc", "unmark all"})
	}
	if deploy.HasAdminAPI(s.cfg) || deploy.RoomAdmin(s.cfg) {
		keys = append(keys, [2]string{"k", "admin API"})
	}
	return append(append(keys, [2]string{"r", "reload"}), viaKeys(s.cfg, s.name())...)
}

// apiForm sets up reaching Synapse's admin API over HTTPS, so Users,
// Rooms, Federations and Media's changes don't need SSH.
func (s *usersScreen) apiForm() {
	help := "Serves /_synapse/admin on " + s.cfg.ClientHost() + " from the next Update. Anyone can reach it then, but nothing works there without an admin's token."
	if s.cfg.Components["ketesa"] || s.cfg.Components["element-admin"] {
		help = "Already served on " + s.cfg.ClientHost() + " for the admin web app you run."
	}
	on := toggleField("open", "Reach the admin API over HTTPS", deploy.AdminAPIOpen(s.cfg), help)
	tok := secretField("token", "Admin access token", s.cfg.APIToken,
		"An admin account's token: sign in with it in Element and copy it from Settings › Help & About › Access token, and don't sign that session out. Kept in this computer's config.")
	s.form, s.mode = newForm(on, tok), usersAPI
	tok.hidden = func() bool { return !on.on }
	if s.cfg.APIOnly {
		on.on, on.hidden = true, func() bool { return true } // it's the only way in
	}
	if deploy.RoomAdmin(s.cfg) {
		// No admin API: commands go to its admin room, as this account.
		on.on, on.hidden = true, func() bool { return true }
		tok.label = "Token of an account in the admin room"
		tok.help = homeserverName(s.cfg.Homeserver) + " is run with commands in its admin room (#admins:" + s.cfg.Domain + "), which interzone sends as this account and reads the bot's answers to. Sign in with an admin in Element, copy the token from Settings › Help & About › Access token, and don't sign that session out."
	}
}

// saveAPI keeps the admin API settings; exposing it waits for an Update.
func (s *usersScreen) saveAPI() {
	on, was := s.form.get("open").on, deploy.AdminAPIOpen(s.cfg)
	if deploy.RoomAdmin(s.cfg) || s.cfg.APIOnly {
		was = true // nothing to serve
	}
	if on && !was {
		if s.cfg.Overrides == nil {
			s.cfg.Overrides = map[string]string{}
		}
		s.cfg.Overrides[deploy.AdminAPIVar(s.cfg)] = "true"
	} else if !on {
		delete(s.cfg.Overrides, deploy.AdminAPIVar(s.cfg))
	}
	s.cfg.APIToken = ""
	if on {
		s.cfg.APIToken = strings.TrimSpace(s.form.value("token"))
	}
	s.mode, s.err = usersList, nil
	s.info = "✓ Saved."
	switch {
	case on && !was && s.cfg.Homeserver != "synapse":
		s.info = "✓ Saved: the admin API is served from the next Update (Manage › Update)."
	case on && !was:
		s.info = "✓ Saved: the admin API is served from the next Update (Manage › Update); SSH does the work until then."
	case on && s.cfg.APIToken == "" && s.cfg.APIOnly:
		s.info = "✓ Saved, but nothing works there without a token."
	case on && s.cfg.APIToken == "":
		s.info = "✓ Saved, but without a token SSH still does the work."
	case on && deploy.RoomAdmin(s.cfg):
		s.info = "✓ Saved: Users and Rooms go through the admin room."
	case on && (s.cfg.Homeserver != "synapse" || s.cfg.APIOnly):
		s.info = "✓ Saved: Users, Rooms and Federations go through the admin API."
	case on:
		s.info = "✓ Saved: changes go through the admin API, and the database's figures still come over SSH."
	case !on && was && deploy.AdminAPIOpen(s.cfg):
		s.info = "✓ Saved: interzone uses SSH; the admin web app still serves the API."
	}
	if err := s.cfg.Save(); err != nil {
		s.info, s.err = "", err
	}
}

func (s *usersScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.login = deploy.AdminLogin{User: c.AdminUser, Password: c.AdminPassword, Token: c.AdminToken, Via: c.AdminVia["Users"]}
	s.mode, s.info, s.password, s.err = usersList, "", "", nil
	if srv := config.Active(); srv != s.server {
		s.server, s.list, s.cursor, s.busy, s.syncing = srv, nil, 0, false, false
		s.open, s.picked, s.details = map[string]bool{}, nil, nil
		p := viewPrefs()
		s.sortBy, s.filter, s.rev = pref(p, "users.sort", len(userSorts)), pref(p, "users.filter", len(userFilters)), p["users.rev"] == 1
		if list, at, ok := loadCache[deploy.UserList]("userlist"); ok {
			s.list = &list // shown while the fresh list loads
			known(s.name(), at)
		}
	}
	if s.list != nil && fresh(s.name()) {
		return nil // loaded a moment ago (prefetch.go)
	}
	return s.reload()
}

func (s *usersScreen) reload() tea.Cmd {
	s.err = nil
	if s.list == nil {
		s.busy = true
	} else {
		s.syncing = true
	}
	s.gen++
	cfg, login, srv, gen := *s.cfg.Clone(), s.login, s.server, s.gen
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		list, err := deploy.ListUsers(ctx, &cfg, &login)
		return usersMsg{srv, gen, list, login.Token, err}
	})
}

// patch shows a change on the list as soon as the server has made it; the
// refresh that follows fills in the rest.
func (s *usersScreen) patch(op *userOp) {
	if s.list == nil || op == nil {
		return
	}
	s.memo = rowsMemo{} // a person changed in place
	var u *deploy.MatrixUser
	for i := range s.list.Users {
		if s.list.Users[i].ID == op.user {
			u = &s.list.Users[i]
		}
	}
	admin, setAdmin := op.body["admin"].(bool)
	switch {
	case u == nil:
		if op.body["password"] != nil { // a new account
			s.list.Users = append(s.list.Users, deploy.MatrixUser{ID: op.user, Admin: admin, Created: time.Now()})
		}
	case op.signOut, op.body["logout_devices"] != nil:
		u.Devices = min(u.Devices, 0)
	case op.body["deactivated"] == true: // Synapse also takes them out of every room
		u.Deactivated, u.Devices, u.Rooms = true, min(u.Devices, 0), min(u.Rooms, 0)
	case op.body["deactivated"] == false:
		u.Deactivated = false
	case setAdmin:
		u.Admin = admin
	}
}

func (s *usersScreen) saveToken(t string) {
	s.login.Token = t
	if s.cfg.AdminToken != t {
		s.cfg.AdminToken = t
		_ = s.cfg.Save()
	}
}

func (s *usersScreen) loginForm() {
	if deploy.UsesMAS(s.cfg) {
		u := textField("user", "Admin username", s.login.User, "admin",
			"Your account on "+s.cfg.Domain+". Accounts live in MAS here, so no password is needed: interzone gets an admin session from MAS on the server.")
		s.form, s.mode = newForm(u), usersLogin
		return
	}
	u := textField("user", "Admin username", s.login.User, "admin", "An account with server-admin rights on "+s.cfg.Domain+".")
	pw := secretField("pass", "Password", "", "Only kept until interzone exits; the session it opens is saved.")
	s.form, s.mode = newForm(u, pw), usersLogin
}

func (s *usersScreen) run(op *userOp) tea.Cmd {
	s.busy, s.info, s.password, s.err = true, "", "", nil
	changeStarted(s.name())
	cfg, login := *s.cfg.Clone(), s.login
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		var err error
		switch {
		case op.notice != "":
			err = deploy.SendNotice(ctx, &cfg, &login, op.to, op.notice)
		case op.bulk != nil:
			ctx, cancel := context.WithTimeout(ctx, 20*time.Minute) // one at a time on some servers
			defer cancel()
			err = deploy.DeactivateUsers(ctx, &cfg, &login, op.bulk)
		case op.signOut:
			err = deploy.SignOutEverywhere(ctx, &cfg, &login, op.user)
		case op.rename != [2]string{}:
			err = deploy.Rename(ctx, &cfg, &login, op.user, "display name", op.rename[0], op.rename[1])
		default:
			err = deploy.UpdateUser(ctx, &cfg, &login, op.user, op.body)
		}
		return userOpMsg{op: op, info: op.desc, password: op.password, token: login.Token, err: err}
	})
}

// userRow is a line of the list: a person or a bridge's account, or the
// heading of a bridge's group (u is nil, n is how many it has).
type userRow struct {
	u      *deploy.MatrixUser
	bridge string
	n      int
}

// rows is the list as shown: the people matching the search and filter,
// sorted, then a group per bridge, open when asked or while searching.
// rowsMemo is rows() kept with what it was worked out from: a frame asks
// for the rows several times, and sorting 800 people each time made a
// held arrow lag.
type rowsMemo struct {
	key  rowsKey
	rows []userRow
}

type rowsKey struct {
	list           *deploy.UserList
	n              int
	q, open        string
	filter, sortBy int
	rev            bool
	minute         int64 // the filters by time move on
}

func (s *usersScreen) rows() []userRow {
	if s.list == nil {
		return nil
	}
	open := make([]string, 0, len(s.open))
	for b, on := range s.open {
		if on {
			open = append(open, b)
		}
	}
	sort.Strings(open)
	key := rowsKey{list: s.list, n: len(s.list.Users), q: s.search.Value(), open: strings.Join(open, "\n"),
		filter: s.filter, sortBy: s.sortBy, rev: s.rev, minute: time.Now().Unix() / 60}
	if s.memo.rows == nil || s.memo.key != key {
		s.memo = rowsMemo{key, s.rowsNow()}
	}
	return s.memo.rows
}

func (s *usersScreen) rowsNow() []userRow {
	q := strings.ToLower(strings.TrimSpace(s.search.Value()))
	var people []*deploy.MatrixUser
	bridges := map[string][]*deploy.MatrixUser{}
	for i := range s.list.Users {
		u := &s.list.Users[i]
		if q != "" && !strings.Contains(strings.ToLower(u.ID+" "+u.DisplayName), q) || !s.keep(u) {
			continue
		}
		if u.Person() {
			people = append(people, u)
		} else {
			bridges[u.Bridge] = append(bridges[u.Bridge], u)
		}
	}
	s.sortUsers(people)
	rows := []userRow{} // not nil: rows() keeps it
	for _, u := range people {
		rows = append(rows, userRow{u: u})
	}
	names := make([]string, 0, len(bridges))
	for b := range bridges {
		names = append(names, b)
	}
	sort.Strings(names)
	for _, b := range names {
		rows = append(rows, userRow{bridge: b, n: len(bridges[b])})
		if s.open[b] || q != "" {
			s.sortUsers(bridges[b])
			for _, u := range bridges[b] {
				rows = append(rows, userRow{u: u, bridge: b})
			}
		}
	}
	return rows
}

// exportRows are the accounts as filtered and sorted, the bridges' folded
// ones too, for E.
func (s *usersScreen) exportRows() [][]string {
	open := s.open
	s.open = map[string]bool{}
	for _, u := range s.list.Users {
		s.open[u.Bridge] = true
	}
	defer func() { s.open = open }()
	all := s.allCols()
	all[0].w = 1000 // the name whole
	var out [][]string
	for _, r := range s.rows() {
		if r.u != nil {
			out = append(out, append([]string{userName(r.u)}, s.rowCells(r, all, false)[1:]...))
		}
	}
	return out
}

// keep reports whether u passes the filter.
func (s *usersScreen) keep(u *deploy.MatrixUser) bool {
	recent := seenLately(u)
	switch userFilters[s.filter] {
	case "admins":
		return u.Admin
	case "active":
		return !u.Deactivated && recent
	case "inactive":
		return !u.Deactivated && !recent
	case "gone 6 months":
		return gone(u, 6)
	case "gone a year":
		return gone(u, 12)
	case "deactivated":
		return u.Deactivated
	case "new in a day": // a raid's accounts, for X
		return !u.Deactivated && time.Since(u.Created) < 24*time.Hour
	case "new in a month": // the "new" figure, clicked
		return !u.Deactivated && time.Since(u.Created) < activeFor
	}
	return true
}

func (s *usersScreen) sortUsers(us []*deploy.MatrixUser) {
	sort.SliceStable(us, func(i, j int) bool {
		a, b := us[i], us[j]
		switch userSorts[s.sortBy] {
		case "name":
			return strings.ToLower(userName(a)) < strings.ToLower(userName(b))
		case "joined":
			return a.Created.After(b.Created)
		case "media":
			return a.MediaBytes > b.MediaBytes
		case "rooms":
			return a.Rooms > b.Rooms
		case "devices":
			return a.Devices > b.Devices
		case "id":
			return textOrder(a.ID, b.ID) < 0
		case "email":
			return textOrder(firstOf(a.Emails), firstOf(b.Emails)) < 0
		case "files":
			return a.MediaCount > b.MediaCount
		case "kind":
			return textOrder(userKind(a), userKind(b)) < 0
		case "state":
			return textOrder(userState(a), userState(b)) < 0
		}
		if a.Deactivated != b.Deactivated { // last seen: the deactivated go last
			return b.Deactivated
		}
		return a.LastSeen.After(b.LastSeen)
	})
	if s.rev {
		slices.Reverse(us)
	}
}

func (s *usersScreen) current() (userRow, bool) {
	rows := s.rows()
	if s.cursor < 0 || s.cursor >= len(rows) {
		return userRow{}, false
	}
	return rows[s.cursor], true
}

func (s *usersScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case usersMsg:
		if m.server != s.server || m.gen != s.gen {
			return nil // from before switching servers, or a newer reload is on its way
		}
		s.syncing = false
		if s.list == nil {
			s.busy = false
		}
		s.saveToken(m.token)
		if _, bad := m.err.(deploy.ErrAdminLogin); bad {
			s.err = m.err
			s.loginForm()
			return nil
		}
		s.err = m.err
		if m.err == nil {
			noteFetched(s.name())
			saveCache("userlist", *m.list)
			if s.list != nil {
				s.lit = changed(s.list.Users, m.list.Users, func(u deploy.MatrixUser) string { return u.ID })
			}
			s.list = m.list
			s.cursor = min(s.cursor, max(0, len(s.rows())-1))
			return flashOff(s.name(), s.lit)
		}
		return nil
	case flashOffMsg:
		s.lit = nil
		return nil
	case userOpMsg:
		s.busy = false
		s.saveToken(m.token)
		if _, bad := m.err.(deploy.ErrAdminLogin); bad {
			s.err = m.err
			s.loginForm()
			return nil
		}
		if m.err != nil {
			s.err = m.err
			return nil
		}
		s.info, s.password = "✓ "+m.info, m.password
		s.patch(m.op)
		return s.reload()
	case userDetailsMsg:
		if in := s.details[m.id]; in != nil && m.server == s.server {
			s.saveToken(m.token)
			took(in, m.d, m.err, m.id)
			keepCard(m.id, m.d, m.err)
		}
		return nil
	case spinner.TickMsg:
		return spinning(s.busy || s.syncing, &s.spin, m)
	case formDoneMsg:
		switch s.mode {
		case usersLogin:
			s.login.User, s.login.Password, s.login.Token = s.form.value("user"), s.form.value("pass"), ""
			if s.cfg.AdminUser == "" && s.login.User != "" {
				s.cfg.AdminUser = s.login.User // offered next time
				_ = s.cfg.Save()
			}
			s.mode = usersList
			return s.reload()
		case usersNew:
			return s.create()
		case usersAPI:
			s.saveAPI()
		case usersNotice:
			return s.sendNotice()
		case usersRename:
			s.mode = usersList
			now := strings.TrimSpace(s.form.value("name"))
			if r, _ := s.current(); r.u != nil && now != r.u.DisplayName {
				return s.run(&userOp{desc: r.u.ID + " renamed; u on the Audit log puts it back", user: r.u.ID, rename: [2]string{r.u.DisplayName, now}})
			}
			return nil
		case usersBulk:
			if strings.TrimSpace(strings.ToLower(s.form.value("sure"))) != "deactivate" {
				s.err = fmt.Errorf("type the word deactivate, or press esc")
				return nil
			}
			ids := s.bulkIDs()
			s.mode = usersList
			return hold(s.name(), "Deactivating "+plural(len(ids), "account"), func() tea.Cmd {
				s.picked = nil
				return s.run(&userOp{desc: plural(len(ids), "account") + " deactivated", bulk: ids})
			})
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
	if k.String() == "esc" && s.mode != usersList {
		s.mode, s.op = usersList, nil
		return nil
	}
	rows := s.rows()
	switch s.mode {
	case usersLogin, usersNew, usersAPI, usersNotice, usersBulk, usersRename:
		return s.form.Update(msg)
	case usersConfirm:
		switch {
		case (k.String() == "y" || k.String() == "enter") && s.op != nil:
			op := s.op
			s.mode, s.op = usersList, nil
			return s.run(op)
		case k.String() == "n":
			s.mode, s.op = usersList, nil
		case cursorKey(k.String(), s.cursor, len(rows)) != s.cursor: // moving away cancels
			s.mode, s.op = usersList, nil
			s.cursor = cursorKey(k.String(), s.cursor, len(rows))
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
			return nil
		}
		var cmd tea.Cmd
		s.search, cmd = s.search.Update(msg)
		s.cursor = 0
		return cmd
	}
	if s.cardH > 0 && scrollKey(k.String(), &s.cardTop, s.cardH) {
		return nil
	}
	s.cursor = cursorKey(k.String(), s.cursor, len(rows))
	var r userRow
	if s.cursor < len(rows) {
		r = rows[s.cursor]
	}
	switch k.String() {
	case "esc":
		if s.search.Value() == "" {
			s.picked = nil
			return nil
		}
		s.search.SetValue("")
		s.cursor = 0
		return nil
	case "/":
		s.searching = true
		return s.search.Focus()
	case "ctrl+t":
		note, ok := switchVia(s.cfg, s.name())
		if ok {
			s.login.Via = s.cfg.AdminVia["Users"]
			return tea.Batch(note, s.reload())
		}
		return note
	case "k":
		if deploy.HasAdminAPI(s.cfg) || deploy.RoomAdmin(s.cfg) {
			s.apiForm()
		}
		return nil
	case "f":
		s.filter = (s.filter + 1) % len(userFilters)
		s.cursor = 0
		return nil
	case "o", "O":
		if k.String() == "o" {
			s.sortBy, s.rev = (s.sortBy+1)%len(userSorts), false
		} else {
			s.rev = !s.rev
		}
		s.cursor = 0
		return nil
	case "enter", "space":
		if r.u == nil && r.bridge != "" {
			s.open[r.bridge] = !s.open[r.bridge]
		}
		if k.String() == "space" && r.u != nil && r.u.Person() {
			if s.picked == nil {
				s.picked = map[string]bool{}
			}
			if s.picked[r.u.ID] = !s.picked[r.u.ID]; !s.picked[r.u.ID] {
				delete(s.picked, r.u.ID)
			}
			s.cursor = min(s.cursor+1, len(rows)-1) // on to the next, as file managers do
		}
		return nil
	}
	if s.busy {
		return nil
	}
	var u deploy.MatrixUser
	if r.u != nil && r.u.Person() {
		u = *r.u // a bridge's accounts are the bridge's to change
	}
	ask := func(op *userOp) tea.Cmd {
		s.op, s.mode = op, usersConfirm
		return nil
	}
	switch k.String() {
	case "r":
		return s.reload()
	case "e":
		if u.ID != "" && s.cfg.Homeserver == "synapse" {
			s.err = nil
			s.form, s.mode = newForm(textField("name", "Display name", u.DisplayName, "", "What "+u.ID+" is shown as.")), usersRename
		}
	case "m":
		if s.cfg.Homeserver == "synapse" {
			s.err = nil
			s.noticeForm(u)
		}
	case "i":
		if u.ID != "" {
			return s.loadDetails(u.ID)
		}
	case "X":
		if n := len(s.bulkIDs()); n > 0 {
			sure := textField("sure", "Type deactivate to confirm", "", "", "")
			sure.required = true
			s.err, s.form, s.mode = nil, newForm(sure), usersBulk
		}
	case "n":
		name := textField("name", "Username", "", "alice", "Just the name, not @alice:"+s.cfg.Domain+".")
		name.required = true
		pw := secretField("pass", "Password", config.RandomPassword(16), "Generated for you; shown once the account exists.")
		pw.required = true
		s.form, s.mode = newForm(name, pw, toggleField("admin", "Make this user a server administrator", false, "")), usersNew
	case "p":
		if u.ID != "" {
			pw := config.RandomPassword(16)
			return ask(&userOp{desc: "new password set for " + u.ID + "; their devices were signed out", user: u.ID,
				body: map[string]any{"password": pw, "logout_devices": true}, password: pw})
		}
	case "s":
		if u.ID != "" && !u.Deactivated {
			return ask(&userOp{desc: u.ID + " signed out everywhere", user: u.ID, signOut: true})
		}
	case "a":
		if u.ID != "" && !u.Deactivated {
			verb := "Make " + u.ID + " a server administrator"
			if u.Admin {
				verb = "Remove " + u.ID + "'s administrator rights"
			}
			return ask(&userOp{desc: strings.ToLower(verb[:1]) + verb[1:] + ": done", user: u.ID, body: map[string]any{"admin": !u.Admin}})
		}
	case "d":
		if u.ID == "" {
			break
		}
		if u.Deactivated && deploy.UsesMAS(s.cfg) {
			return ask(&userOp{desc: u.ID + " reactivated with their old password", user: u.ID, body: map[string]any{"deactivated": false}})
		}
		if u.Deactivated {
			pw := config.RandomPassword(16)
			return ask(&userOp{desc: u.ID + " reactivated", user: u.ID, body: map[string]any{"deactivated": false, "password": pw}, password: pw})
		}
		return ask(&userOp{desc: u.ID + " deactivated", user: u.ID, body: map[string]any{"deactivated": true}})
	}
	return nil
}

func (s *usersScreen) create() tea.Cmd {
	name := strings.ToLower(strings.TrimPrefix(strings.SplitN(s.form.value("name"), ":", 2)[0], "@"))
	pw := s.form.value("pass")
	if name == "" || pw == "" {
		return nil
	}
	id := "@" + name + ":" + s.cfg.Domain
	if s.list != nil {
		for _, u := range s.list.Users {
			if u.ID == id {
				s.err, s.mode = fmt.Errorf("%s already exists", id), usersList
				return nil
			}
		}
	}
	s.mode = usersList
	return s.run(&userOp{desc: id + " created", user: id,
		body: map[string]any{"password": pw, "admin": s.form.get("admin").on}, password: pw})
}

func (s *usersScreen) view(w, h int) string {
	switch s.mode {
	case usersLogin:
		head := sWarn.Render("Signing in as "+s.login.User+" didn't work") + "\n" + sMuted.Render(errString(s.err)) + "\n\n"
		if s.login.User == "" {
			head = sSub.Render("Which account should interzone act as?") + "\n\n"
		}
		return head + s.form.View(w, h-4)
	case usersNew:
		return s.form.View(w, h)
	case usersRename:
		r, _ := s.current()
		head := sSub.Render("Rename " + map[bool]string{true: r.u.ID}[r.u != nil])
		if s.err != nil {
			head += "\n" + sBad.Render("✗ "+s.err.Error())
		}
		return head + "\n\n" + s.form.View(w, h-3)
	case usersNotice:
		head := sSub.Render("A server notice comes from the server itself, in a room of its own people can't leave or answer in.")
		if s.err != nil {
			head += "\n" + sBad.Render("✗ "+s.err.Error())
		}
		return head + "\n\n" + s.form.View(w, h-4)
	case usersBulk:
		ids := s.bulkIDs()
		names := fiveNames(ids)
		which := map[string]string{"gone a year": "not seen for a year", "gone 6 months": "not seen for 6 months", "new in a day": "who signed up in the last day"}[userFilters[s.filter]]
		head := confirmView(w, sWarn.Render(fmt.Sprintf("Deactivate the %s %s?", fmt.Sprintf("%d %s", len(ids), noun(len(ids), "person", "people")), which)),
			sSub.Render(names), sSub.Render("Admins are left out. They're signed out and can't sign in until reactivated, one by one."))
		if len(s.pickedIDs()) > 0 {
			head = confirmView(w, sWarn.Render(fmt.Sprintf("Deactivate the %s you marked?", fmt.Sprintf("%d %s", len(ids), noun(len(ids), "person", "people")))),
				sSub.Render(names), sSub.Render("They're signed out and can't sign in until reactivated, one by one."))
		}
		if s.err != nil {
			head += "\n" + sBad.Render("✗ "+s.err.Error())
		}
		return head + "\n\n" + s.form.View(w, h-lipgloss.Height(head)-2)
	case usersAPI:
		head := sSub.Render("With the admin API reachable and a token here, Users, Rooms, Federations and Media talk to Synapse over HTTPS, and SSH only reads its database's figures. If the API doesn't answer, SSH does it all, as before.")
		switch {
		case s.cfg.APIOnly && !deploy.RoomAdmin(s.cfg):
			head = sSub.Render("interzone didn't set this server up, so it reaches it only through its admin API at " + s.cfg.APIBase + ", with this token.")
		case deploy.RoomAdmin(s.cfg):
			head = sSub.Render(homeserverName(s.cfg.Homeserver) + " has no admin API. Users and Rooms send commands to its admin room over HTTPS and read its bot's answers; you'll see them in the room.")
		case s.cfg.Homeserver != "synapse":
			head = sSub.Render(homeserverName(s.cfg.Homeserver) + " serves Synapse's admin API: with it reachable and a token here, Users, Rooms and Federations talk to it over HTTPS.")
		}
		return sMuted.Width(min(w, maxFormWidth)).Render(head) + "\n\n" + s.form.View(w, h-5)
	}
	foot := s.footer(w)
	if s.list == nil {
		return strings.TrimSuffix(foot+"\n\n"+skeleton(w, h-4), "\n\n")
	}
	top := s.stats(w) + "\n" + s.toolbar(w)
	gap := "\n\n"
	if tight {
		gap = "\n"
	}
	listH := max(3, h-lipgloss.Height(top)-lipgloss.Height(foot)-2*len(gap)+2)
	if foot == "" {
		listH += len(gap) - 1
	}
	rows := s.rows()
	s.cursor = min(s.cursor, max(0, len(rows)-1))
	var body string
	switch {
	case len(rows) == 0:
		body = sMuted.Render("Nobody matches.")
	case w >= 84 && !s.narrow: // the list, and the card beside it
		lw := w - 2 - max(44, min(56, w*2/5)) // the list gets the room: a card reads in 44
		card := ""
		if r, ok := s.current(); ok {
			card = s.card(r, w-lw-2, listH)
		}
		body = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(lw+2).Render(s.listView(rows, lw, listH, false)), card)
	default:
		s.cardH = 0 // the card is under its row: the keys move the list
		body = s.listView(rows, w, listH, true)
	}
	out := top + gap + body
	if foot != "" {
		out += gap + foot
	}
	return out
}

// footer is the result of the last change, a password to pass on, or the
// question before a change.
func (s *usersScreen) footer(w int) string {
	var status []string
	switch {
	case s.busy:
		status = append(status, s.spin.View()+sMuted.Render(" talking to Synapse on the server…"))
	case s.err != nil:
		status = append(status, sBad.Render("✗ "+s.err.Error()))
	case s.info != "":
		line := sGood.Render(s.info)
		if s.syncing {
			line += sFaint.Render("  ·  ") + s.spin.View() + sFaint.Render(" updating the list")
		}
		status = append(status, line)
	case s.syncing:
		status = append(status, s.spin.View()+sFaint.Render(" updating the list"))
	}
	if s.password != "" {
		status = append(status, sMuted.Render("Password  ")+sTitle.Render(s.password)+sMuted.Render("   (shown once; it isn't saved)"))
	}
	if s.mode != usersConfirm || s.op == nil {
		return strings.Join(status, "\n")
	}
	switch {
	case s.op.body["deactivated"] == true:
		return confirmView(w, sWarn.Render("Deactivate "+s.op.user+"?"),
			sSub.Render("They are signed out everywhere and can't sign in again until reactivated."), "", confirmKeys("enter", "deactivate"))
	case s.op.signOut:
		return confirmView(w, sWarn.Render("Sign "+s.op.user+" out everywhere?"),
			sSub.Render("Every phone, browser and app they use is signed out; their password stays the same."), "", confirmKeys("enter", "sign out"))
	}
	return confirmView(w, sWarn.Render(strings.ToUpper(s.op.desc[:1])+s.op.desc[1:]+"?"), "", confirmKeys("enter", "yes"))
}

// stats is the strip of totals: tiles on a wide terminal, a line on a
// phone.
func (s *usersScreen) stats(w int) string {
	var people, active, admins, fresh, bridged int
	var media int64
	for _, u := range s.list.Users {
		media += u.MediaBytes
		if !u.Person() {
			bridged++
			continue
		}
		if u.Deactivated {
			continue
		}
		people++
		if u.Admin {
			admins++
		}
		if seenLately(&u) {
			active++
		}
		if time.Since(u.Created) < activeFor {
			fresh++
		}
	}
	type stat struct {
		value, label, short string
		c                   ac        // what it means: the colour of its value and rule
		spark               []float64 // sign-ups a week, the last twelve
		act                 string    // a click: "f:" filters the list so, "o:" sorts it so
	}
	stats := []stat{{fmt.Sprint(people), noun(people, "person", "people"), noun(people, "person", "people"), cText, s.joinsByWeek(12), "f:everyone"},
		{fmt.Sprint(active), "active (30 days)", "active", cMint, nil, "f:active"},
		{fmt.Sprint(admins), noun(admins, "admin", "admins"), noun(admins, "admin", "admins"), cPink, nil, "f:admins"},
		{fmt.Sprint(fresh), "new (30 days)", "new", cPurple, nil, "f:new in a month"}}
	if s.list.Rooms >= 0 {
		stats = append(stats, stat{fmt.Sprint(s.list.Rooms), noun(s.list.Rooms, "room", "rooms"), noun(s.list.Rooms, "room", "rooms"), cText, nil, "o:rooms"})
	}
	stats = append(stats, stat{humanBytes(media), "media", "media", cAmber, nil, "o:media"})
	if bridged > 0 {
		stats = append(stats, stat{fmt.Sprint(bridged), "bridged", "bridged", cMuted, nil, ""})
	}
	on := func(st stat) bool { // the list is filtered or sorted as this figure says
		return st.act == "f:"+userFilters[s.filter] && s.filter != 0 || st.act == "o:"+userSorts[s.sortBy]
	}
	link := func(st stat, s string) string {
		if st.act == "" {
			return s
		}
		return mark("ustat:"+st.act, s)
	}
	if w >= 84 && !s.narrow && !tight {
		var tiles []func(w, h int) string
		for _, st := range stats {
			tiles = append(tiles, func(w, h int) string {
				label := st.label
				if lipgloss.Width(label) > w-4 {
					label = st.short
				}
				value := lipgloss.NewStyle().Foreground(st.c).Bold(true).Render(st.value)
				if room := w - 5 - lipgloss.Width(st.value); st.spark != nil && room >= 4 {
					value += " " + sAccent.Render(sparkline(st.spark, min(12, room)))
				}
				b := lipgloss.HiddenBorder() // a rule on the left in its colour, not a box
				b.Left = "▎"
				ls := sMuted
				if on(st) {
					ls = lipgloss.NewStyle().Foreground(st.c).Underline(true)
				}
				return link(st, lipgloss.NewStyle().Border(b).BorderForeground(st.c).Padding(0, 1).Width(w).
					Render(value+"\n"+ls.Render(label)))
			})
		}
		return columns(w, tiles...)
	}
	var parts []string
	for _, st := range stats {
		parts = append(parts, link(st, sTitle.Render(st.value)+" "+sMuted.Render(st.short)))
	}
	lines := flow(parts, w)
	if tight {
		return lines[0]
	}
	return strings.Join(lines, "\n")
}

// joinsByWeek is how many people signed up each of the last n weeks,
// oldest first, scaled 0 to 1 for a sparkline; nil with none.
func (s *usersScreen) joinsByWeek(n int) []float64 {
	out := make([]float64, n)
	top := 0.0
	for _, u := range s.list.Users {
		if !u.Person() || u.Bot || u.Created.IsZero() {
			continue
		}
		if wk := int(time.Since(u.Created) / week); wk < n {
			out[n-1-wk]++
			top = max(top, out[n-1-wk])
		}
	}
	if top == 0 {
		return nil
	}
	for i := range out {
		out[i] /= top
	}
	return out
}

// toolbar is the search box and what f and o switch.
func (s *usersScreen) toolbar(w int) string {
	search := mark("key:/", keyChip("/")+sMuted.Render(" search"))
	if s.searching || s.search.Value() != "" {
		s.search.SetWidth(max(8, min(30, w/3)))
		search = s.search.View()
	}
	filter := mark("key:f", keyChip("f")+sMuted.Render(" ")+sAccent.Render(userFilters[s.filter]))
	order := mark("key:o", keyChip("o")+sMuted.Render(" by ")+sAccent.Render(userSorts[s.sortBy]))
	line := search + "   " + filter + "   " + order
	if n := len(s.pickedIDs()); n > 0 {
		line += "   " + mark("key:X", sAccent.Render(fmt.Sprintf("✓ %d marked", n))+sMuted.Render(" · ")+keyChip("X")+sMuted.Render(" deactivate"))
	}
	return truncateANSI(line, w)
}

// listView draws rows w wide in h lines. inline puts the card of the row
// under the cursor in the list itself, as on a phone.
func (s *usersScreen) listView(rows []userRow, w, h int, inline bool) string {
	if !inline || tight {
		cols := s.cols(w - colGap)
		cells := func(i int) []string { return s.rowCells(rows[i], cols, i == s.cursor) }
		return tableView(cols, userSorts[s.sortBy], len(rows), cells, s.cursor, h, w, func(i int) string { return "row:" + fmt.Sprint(i) })
	}
	var lines []string
	cur := 0
	for i, r := range rows {
		id := "row:" + fmt.Sprint(i)
		if i == s.cursor {
			cur = len(lines)
			if inline && r.u != nil && !tight {
				lines = append(lines, markLines(id, s.card(r, min(w, maxFormWidth), 0)))
				continue
			}
			lines = append(lines, markRow(id, sAccent.Render("▌")+" "+s.rowLine(r, w-2, true), w))
			continue
		}
		lines = append(lines, markRow(id, "  "+s.rowLine(r, w-2, false), w))
	}
	return colHeader(s.cols(w-2), sortedTitle(userSorts[s.sortBy], s.rev)) + "\n" + windowAround(strings.Join(lines, "\n"), cur, h-1)
}

// rowLine is one row of the list, w wide.
func (s *usersScreen) cols(w int) []col {
	return shownCols(s.name(), w, userSorts[s.sortBy], s.allCols()...)
}

func (s *usersScreen) allCols() []col {
	return []col{{title: "name"}, {title: "last seen", w: 9}, {title: "joined", w: 10},
		{title: "media", w: 8, right: true}, {title: "rooms", w: 5, right: true}, {title: "devices", w: 7, right: true},
		{title: "id", w: 24, off: true}, {title: "email", w: 22, off: true}, {title: "files", w: 6, right: true, off: true},
		{title: "kind", w: 10, off: true}, {title: "state", w: 12, off: true}}
}

func (s *usersScreen) rowLine(r userRow, w int, on bool) string {
	if r.u == nil {
		return truncateANSI(s.groupLabel(r), w) // a group row has no figures, so it spans the columns
	}
	cols := s.cols(w)
	return cells(cols, s.rowCells(r, cols, on)...)
}

// userKind is whose an account is: a person's, a bridge's, its bot.
func userKind(u *deploy.MatrixUser) string {
	switch {
	case u.Bot:
		return "bridge bot"
	case !u.Person():
		return bridgeName(u.Bridge)
	case u.Type != "":
		return u.Type
	}
	return "person"
}

// userState is whether an account can be used.
func userState(u *deploy.MatrixUser) string {
	switch {
	case u.Deactivated:
		return "deactivated"
	case u.Locked:
		return "locked"
	case u.ShadowBanned:
		return "shadow-banned"
	}
	return "active"
}

// firstOf is the first of vs, "" if none.
func firstOf(vs []string) string {
	if len(vs) == 0 {
		return ""
	}
	return vs[0]
}

func (s *usersScreen) groupLabel(r userRow) string {
	arrow := "▸"
	if s.open[r.bridge] || s.search.Value() != "" {
		arrow = "▾"
	}
	return sFaint.Render(arrow) + " " + sPink.Render("⇄") + "  " + sTitle.Render(bridgeName(r.bridge)) + sMuted.Render(fmt.Sprintf("  %d %s", r.n, noun(r.n, "account", "accounts")))
}

func (s *usersScreen) rowCells(r userRow, cols []col, on bool) []string {
	if r.u == nil {
		return []string{s.groupLabel(r)}
	}
	u := r.u
	indent := ""
	if !u.Person() {
		indent = "   "
	}
	nameStyle := lipgloss.NewStyle().Foreground(cText)
	if on {
		nameStyle = sTitle
	}
	if u.Deactivated {
		nameStyle = sFaint
	}
	seen := sMuted.Render(ago(u.LastSeen))
	if u.Deactivated {
		seen = sFaint.Render("gone")
	}
	var tags string
	if u.Admin {
		tags += " " + tagChip("admin", cPink)
	}
	if u.Bot {
		tags += " " + tagChip("bot", cMuted)
	}
	if !u.Bot && !u.Deactivated && !u.Created.IsZero() && time.Since(u.Created) < week {
		tags += " " + tagChip("new", cMint) // their first week
	}
	badge := ""
	if cols[0].w >= 24 { // else the name needs the room more
		badge = initials(userName(u), u.ID)
	}
	room := cols[0].w - lipgloss.Width(indent) - 3 - lipgloss.Width(tags) - lipgloss.Width(badge)
	joined, media := sFaint.Render("–"), sFaint.Render("–")
	if !u.Created.IsZero() {
		joined = sMuted.Render(u.Created.Format("2006-01-02"))
	}
	if u.MediaCount > 0 {
		media = sMuted.Render(humanBytes(u.MediaBytes))
	}
	tick := "  "
	if marksHere()[u.ID].Pin {
		tick = sWarn.Render("★") + " "
	}
	if s.lit[u.ID] && !on {
		tick, nameStyle = sPink.Render("•")+" ", sPink
	}
	if s.picked[u.ID] {
		tick, nameStyle = sAccent.Render("✓")+" ", sAccent
	}
	email, files := sFaint.Render("–"), sFaint.Render("–")
	if e := firstOf(u.Emails); e != "" {
		email = sMuted.Render(e)
	}
	if u.MediaCount > 0 {
		files = sMuted.Render(fmt.Sprint(u.MediaCount))
	}
	kind, state := userKind(u), userState(u)
	switch state {
	case "active":
		state = sGood.Render(state)
	case "deactivated":
		state = sFaint.Render(state)
	default:
		state = sWarn.Render(state)
	}
	return []string{indent + activity(*u) + tick + badge + nameStyle.Render(truncate(userName(u), max(4, room))) + tags,
		seen, joined, media, sMuted.Render(fmt.Sprint(u.Rooms)), sMuted.Render(fmt.Sprint(u.Devices)),
		sMuted.Render(u.ID), email, files, sMuted.Render(kind), state}
}

// card is everything about the row under the cursor, w wide.
// card is the selected person's: h > 0, beside the list, h tall with all
// the details, scrolled; 0, under their row, the list's alone.
func (s *usersScreen) card(r userRow, w, h int) string {
	inner := w - 4
	if r.u == nil {
		return s.bridgeCard(r, w)
	}
	u := r.u
	name := gradient(truncate(userName(u), inner-4))
	if u.Deactivated {
		name = sFaint.Render(truncate(userName(u), inner-4))
	}
	var tags []string
	if u.Admin {
		tags = append(tags, tagChip("admin", cPink))
	}
	if u.Deactivated {
		tags = append(tags, tagChip("deactivated", cRed))
	}
	if u.Locked {
		tags = append(tags, tagChip("locked", cAmber))
	}
	if u.ShadowBanned {
		tags = append(tags, tagChip("shadow-banned", cAmber))
	}
	if u.Bot {
		tags = append(tags, tagChip("bot", cMuted))
	}
	lines := []string{activity(*u) + "  " + name}
	if t := strings.Join(tags, " "); t != "" {
		if lipgloss.Width(lines[0])+2+lipgloss.Width(t) <= inner {
			lines[0] += "  " + t
		} else {
			lines = append(lines, "   "+t)
		}
	}
	lines = append(lines, "   "+sMuted.Render(truncate(u.ID, inner-3)))
	lines = append(append(lines, noteLines(u.ID, inner)...), "")
	kv := func(k, v string) {
		lines = append(lines, sMuted.Render(fmt.Sprintf("%-11s", k))+v)
	}
	seen := sFaint.Render("never")
	if !u.LastSeen.IsZero() {
		seen = sTitle.Render(ago(u.LastSeen)) + sFaint.Render("  "+u.LastSeen.Local().Format("2006-01-02 15:04"))
	}
	kv("Last seen", seen)
	if !u.Created.IsZero() {
		kv("Joined", sTitle.Render(u.Created.Local().Format("2006-01-02"))+sFaint.Render("  "+ago(u.Created)))
	}
	if u.Devices >= 0 {
		kv("Sessions", sTitle.Render(fmt.Sprint(u.Devices))+sMuted.Render(" "+noun(u.Devices, "device", "devices")))
	}
	if u.Rooms >= 0 {
		kv("Rooms", sTitle.Render(fmt.Sprint(u.Rooms)))
	}
	media := sFaint.Render("none")
	if u.MediaCount > 0 {
		media = sTitle.Render(humanBytes(u.MediaBytes)) + sMuted.Render(fmt.Sprintf("  %d %s", u.MediaCount, noun(u.MediaCount, "file", "files")))
	}
	kv("Media", media)
	if len(u.Emails) > 0 {
		kv("Email", sTitle.Render(truncate(strings.Join(u.Emails, ", "), inner-11)))
	}
	if u.Type != "" {
		kv("Type", sTitle.Render(u.Type))
	}
	if !u.Person() {
		kv("Bridge", sTitle.Render(bridgeName(u.Bridge)))
	}
	kv("Picture", map[bool]string{true: sTitle.Render("set"), false: sFaint.Render("none")}[u.Avatar])
	if u.Person() {
		lines = append(lines, "")
		var acts []string
		act := func(k, label string) { acts = append(acts, mark("key:"+k, keyChip(k)+" "+sMuted.Render(label))) }
		if u.Deactivated {
			act("d", "reactivate")
		} else {
			act("p", "new password")
			act("a", map[bool]string{true: "remove admin", false: "make admin"}[u.Admin])
			act("s", "sign out everywhere")
			act("d", "deactivate")
		}
		lines = append(lines, flow(acts, inner)...)
	} else {
		lines = append(lines, "", sFaint.Render("Managed by the "+bridgeName(u.Bridge)+" bridge."))
	}
	if h == 0 {
		return picked(withPicture(lines, u.ID, inner), w)
	}
	if s.cardID != u.ID {
		s.cardID, s.cardTop = u.ID, 0
	}
	s.cardH = h
	return scrollCard(withPicture(append(lines, s.userDetails(u, inner)...), u.ID, inner), w, h, &s.cardTop)
}

// bridgeCard sums up a bridge's accounts.
func (s *usersScreen) bridgeCard(r userRow, w int) string {
	var bot string
	var active, total int
	var media int64
	for _, u := range s.list.Users {
		if u.Bridge != r.bridge {
			continue
		}
		total++
		media += u.MediaBytes
		if u.Bot {
			bot = u.ID
		}
		if seenLately(&u) {
			active++
		}
	}
	kv := func(k, v string) string { return sMuted.Render(fmt.Sprintf("%-11s", k)) + v }
	lines := []string{sPink.Render("⇄") + "  " + gradient(bridgeName(r.bridge)) + sMuted.Render("  bridge"), "",
		kv("Accounts", sTitle.Render(fmt.Sprint(total))+sMuted.Render(fmt.Sprintf("  %d active this month", active)))}
	if bot != "" {
		lines = append(lines, kv("Bot", sTitle.Render(truncate(bot, w-15))))
	}
	lines = append(lines, kv("Media", sTitle.Render(humanBytes(media))), "",
		sFaint.Render("Puppets stand in for people on the other network;"), sFaint.Render("the bridge creates and manages them."))
	return picked(lines, w)
}

// flow lays chips out in lines of w columns.
func flow(chips []string, w int) []string {
	var lines []string
	line := ""
	for _, c := range chips {
		switch {
		case line == "":
			line = c
		case lipgloss.Width(line)+3+lipgloss.Width(c) <= w:
			line += "   " + c
		default:
			lines = append(lines, line)
			line = c
		}
	}
	if line != "" {
		lines = append(lines, line)
	}
	return lines
}

// gone is whether someone active hasn't been around for months: not seen
// since, or never and made before then.
func gone(u *deploy.MatrixUser, months int) bool {
	last := u.LastSeen
	if last.IsZero() {
		last = u.Created
	}
	return !u.Deactivated && !last.IsZero() && last.Before(time.Now().AddDate(0, -months, 0))
}

// pickedIDs are the marked people still active, in the list's order.
func (s *usersScreen) pickedIDs() []string {
	if len(s.picked) == 0 || s.list == nil {
		return nil
	}
	var out []string
	for _, u := range s.list.Users {
		if s.picked[u.ID] && !u.Deactivated {
			out = append(out, u.ID)
		}
	}
	return out
}

// bulkIDs are who X deactivates: those marked, or with none, the stale.
func (s *usersScreen) bulkIDs() []string {
	if ids := s.pickedIDs(); len(ids) > 0 {
		return ids
	}
	return s.stale()
}

// stale are the people X deactivates: those a "gone" filter shows, admins
// left out.
func (s *usersScreen) stale() []string {
	if f := userFilters[s.filter]; f != "gone 6 months" && f != "gone a year" && f != "new in a day" {
		return nil
	}
	var out []string
	for _, r := range s.rows() {
		if r.u != nil && r.u.Person() && !r.u.Admin && !r.u.Deactivated {
			out = append(out, r.u.ID)
		}
	}
	return out
}

// noticeForm asks what to send and to whom, or to turn notices on.
func (s *usersScreen) noticeForm(u deploy.MatrixUser) {
	if !deploy.NoticesOn(s.cfg) {
		on := toggleField("on", "Turn on server notices", true, "Synapse sends them from @notices:"+s.cfg.Domain+" into a room of their own, which people can't leave or answer in. They come on with the next Update.")
		s.form, s.mode = newForm(on), usersNotice
		return
	}
	choices, labels := []string{"everyone", "active", "admins"}, []string{"everyone", "seen in 30 days", "the admins"}
	if n := len(s.shownPeople()); n > 0 && (userFilters[s.filter] != "everyone" || s.search.Value() != "") {
		choices, labels = append(choices, "shown"), append(labels, fmt.Sprintf("the %d shown", n))
	}
	if u.ID != "" {
		choices, labels = append(choices, "one"), append(labels, u.ID)
	}
	to := choiceField("to", "Send to", choices, labels, "everyone", "Deactivated accounts and bridges' are left out.")
	help := "From the server, e.g. \"Maintenance tonight at 22:00 UTC: about 10 minutes down.\""
	if hours, _, ok := loadCache[map[time.Time]int]("punch"); ok && quietest(hours) != "" {
		help += " " + quietest(hours) + " (Trends)"
	}
	text := areaField("text", "Message", "", help)
	text.required = true
	s.form, s.mode = newForm(to, text), usersNotice
}

// shownPeople are the people the list shows now, deactivated left out.
func (s *usersScreen) shownPeople() []string {
	var out []string
	for _, r := range s.rows() {
		if r.u != nil && r.u.Person() && !r.u.Deactivated {
			out = append(out, r.u.ID)
		}
	}
	return out
}

// sendNotice sends the form's notice, or turns notices on.
func (s *usersScreen) sendNotice() tea.Cmd {
	s.mode = usersList
	if !deploy.NoticesOn(s.cfg) {
		if !s.form.get("on").on {
			return nil
		}
		if s.cfg.Overrides == nil {
			s.cfg.Overrides = map[string]string{}
		}
		s.cfg.Overrides[deploy.NoticesVar] = "true"
		s.info, s.err = "✓ Server notices come on with the next Update (Manage › Update); m sends one then.", s.cfg.Save()
		return nil
	}
	text := strings.TrimSpace(s.form.value("text"))
	if text == "" || s.list == nil {
		return nil
	}
	to := s.noticeTo(s.form.value("to"))
	if len(to) == 0 {
		s.err = fmt.Errorf("nobody to send it to")
		return nil
	}
	return s.run(&userOp{desc: "notice sent to " + plural(len(to), "person"), notice: text, to: to})
}

// noticeTo is who the notice form's choice sends to.
func (s *usersScreen) noticeTo(choice string) []string {
	switch choice {
	case "shown":
		return s.shownPeople()
	case "one":
		if r, ok := s.current(); ok && r.u != nil {
			return []string{r.u.ID}
		}
		return nil
	}
	var to []string
	for _, u := range s.list.Users {
		active := time.Since(u.LastSeen) < 30*24*time.Hour
		if u.Person() && !u.Deactivated && (choice == "everyone" || u.Admin && choice == "admins" || active && choice == "active") {
			to = append(to, u.ID)
		}
	}
	return to
}

func seenLately(u *deploy.MatrixUser) bool {
	return !u.LastSeen.IsZero() && time.Since(u.LastSeen) < activeFor
}

// activity is a dot for how recently someone was around.
func activity(u deploy.MatrixUser) string {
	switch {
	case u.Deactivated:
		return sFaint.Render("⊘")
	case u.LastSeen.IsZero():
		return sFaint.Render("○")
	case time.Since(u.LastSeen) < 7*24*time.Hour:
		return sGood.Render("●")
	case time.Since(u.LastSeen) < activeFor:
		return sWarn.Render("●")
	}
	return sFaint.Render("●")
}

// userName is the display name, or the name in the ID without one.
func userName(u *deploy.MatrixUser) string {
	if strings.TrimSpace(u.DisplayName) != "" {
		return u.DisplayName
	}
	return strings.SplitN(strings.TrimPrefix(u.ID, "@"), ":", 2)[0]
}

// bridgeName turns an appservice ID such as "mautrix-telegram" into
// "Telegram".
func bridgeName(id string) string {
	n := id
	for _, p := range []string{"mautrix-", "matrix-", "mx-puppet-", "appservice-"} {
		n = strings.TrimPrefix(n, p)
	}
	n = strings.TrimSuffix(strings.TrimSuffix(n, "-bridge"), "bridge")
	n = strings.Trim(strings.ReplaceAll(n, "_", " "), " -")
	if n == "" {
		return id
	}
	if c, ok := catalog.ByID(n); ok { // "WhatsApp (mautrix)" → WhatsApp
		return strings.TrimSpace(strings.Split(c.Name, " (")[0])
	}
	return strings.ToUpper(n[:1]) + n[1:]
}

// humanBytes is a size in the largest unit that keeps it above 1.
func humanBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	v, units := float64(n)/unit, "KMGTP"
	i := 0
	for v >= unit && i < len(units)-1 {
		v /= unit
		i++
	}
	if v >= 100 {
		return fmt.Sprintf("%.0f %cB", v, units[i])
	}
	return fmt.Sprintf("%.1f %cB", v, units[i])
}

// noun is one or many, for n.
func noun(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func (s *usersScreen) scrollCard(n int) { s.cardTop = max(0, s.cardTop+n) } // the card keeps it in range when drawn

func (s *usersScreen) animating() bool { return s.list == nil && s.busy } // the placeholder rows shimmer
