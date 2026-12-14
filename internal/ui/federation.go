package ui

import (
	"cmp"
	"context"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"maps"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
	"interzone/internal/geo"
)

// ── Federations ────────────────────────────────────────────────────
//
// Every server Synapse federates with, on the Host screen's map and in a
// list beside it: whether sending to it works, what its people share with
// this server's, its software. / searches, s, c and v filter by status,
// country and software, o sorts, t has Synapse try a failing one again.
// It signs in with the admin account the Users screen uses.

var (
	fedStatuses = []string{"", "working", "backing off", "failing"}
	fedSorts    = []string{"users", "rooms", "name", "software", "where", "req/min", "15 min", "status", "address", "failing since", "next try"} // new ones last: the saved sort is an index
)

type fedMsg struct {
	server string
	gen    int
	fed    *deploy.Federation
	token  string
	err    error
}

func (fedMsg) owner() string { return "Federations" }

type fedOpMsg struct {
	info, token string
	err         error
}

func (fedOpMsg) owner() string { return "Federations" }

type fedScreen struct {
	lapse    time.Time          // when T's time-lapse began
	rowsMemo []deploy.FedServer // rows(), this frame
	rowsAt   int                // the frame it's for
	rowsFor  *deploy.Federation
	cfg      *config.Config
	server   string
	fed      *deploy.Federation
	cursor   int
	narrow   bool
	pic      int        // g cycles it: fedPics
	focus    bool       // F: the selected server in focus on the map, the rest dimmed
	cables   bool       // x: links along the undersea cables, not arcs
	place    *geo.Place // where the user says this server is (l), over its address's place
	picker   placePicker
	shown    time.Time       // when the screen was last entered: newcomers fly in from then
	fresh    map[string]bool // servers first federated with in the last day: shooting stars on the graph

	search    textinput.Model
	searching bool
	status    int           // into fedStatuses
	countries countryFilter // c: countries shown only, or hidden
	cpick     countryPick
	software  string // "" for all
	sortBy    int
	rev       bool // O: sortBy the other way round

	busy   bool
	fedAt  time.Time // when s.fed was loaded
	gen    int
	err    error
	info   string
	spin   spinner.Model
	live   live
	byAddr map[netip.Addr][]string // the servers at each address, for nginx's lines
	diag   fedDiag                 // d: the last check of one server
}

func newFedScreen() *fedScreen {
	in := textinput.New()
	in.Prompt = "/ "
	inputStyles(&in, sAccent, lipgloss.NewStyle(), sFaint)
	in.Placeholder = "server name…"
	return &fedScreen{spin: newSpinner(), search: in, live: live{to: "Federations"}, picker: newPlacePicker(), cpick: newCountryPick(), countries: countryFilter{}}
}

func (s *fedScreen) tool()         {}
func (s *fedScreen) name() string  { return "Federations" }
func (s *fedScreen) title() string { return "Servers " + s.cfg.Domain + " federates with" }
func (s *fedScreen) typing() bool  { return s.searching || s.picker.on || s.cpick.on }
func (s *fedScreen) handlesEsc() bool {
	return s.searching || s.picker.on || s.cpick.on || s.search.Value() != "" || s.live.replay != nil
}
func (s *fedScreen) leave(*config.Config) {
	s.live.close()
	saveViewPrefs(map[string]int{"fed.sort": s.sortBy, "fed.rev": map[bool]int{true: 1}[s.rev], "fed.status": s.status, "fed.graph": s.pic, "fed.cables": map[bool]int{true: 1}[s.cables]})
}
func (s *fedScreen) animating() bool    { return s.fed != nil && !s.searching }
func (s *fedScreen) setCompact(on bool) { s.narrow = on }

func (s *fedScreen) keys() [][2]string {
	if s.searching {
		return [][2]string{{"enter", "done"}, {"esc", "clear"}}
	}
	if s.picker.on {
		return placeKeys
	}
	if s.cpick.on {
		return countryPickKeys
	}
	if s.live.replay != nil {
		return s.live.replayKeys()
	}
	keys := [][2]string{{"↑↓", "select"}, {"/", "search"}, {"s", "status"}, {"c", "country"}, {"v", "software"}, {"o", "sort"},
		{"g", fedPics[(s.pic+1)%len(fedPics)]}}
	if s.retryable() {
		keys = append(keys, [2]string{"t", "try again now"})
	}
	if _, ok := s.current(); ok {
		keys = append(keys, [2]string{"d", "diagnose"})
	}
	keys = append(append(keys, [2]string{"r", "reload"}), s.live.replayKeys()...)
	keys = append(keys, [2]string{"F", map[bool]string{true: "unfocus", false: "focus"}[s.focus]})
	if fedPics[s.pic] == "map" {
		keys = append(keys, [2]string{"x", map[bool]string{true: "arcs", false: "cables"}[s.cables]}, [2]string{"l", "location"}, [2]string{"T", "the week in 20 s"})
		if s.cables {
			keys = append(keys, [2]string{"K", "cut its cable"})
		}
	}
	return append(append(keys, fxKeys("Federations")...), viaKeys(s.cfg, s.name())...)
}

func (s *fedScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.place = loadPlace(serverPlaceFile(), c.Domain)
	s.info = ""
	s.shown = time.Now()
	if srv := config.Active(); srv != s.server {
		s.server, s.fed, s.cursor, s.countries, s.software = srv, nil, 0, countryFilter{}, ""
		p := viewPrefs()
		s.sortBy, s.status, s.pic = pref(p, "fed.sort", len(fedSorts)), pref(p, "fed.status", len(fedStatuses)), pref(p, "fed.graph", len(fedPics))
		s.rev, s.cables = p["fed.rev"] == 1, p["fed.cables"] == 1
	}
	if !deploy.HasAdminAPI(c) {
		return nil
	}
	poll := s.live.open(c, s.server)
	if s.fed == nil {
		if f, at, ok := loadCache[deploy.Federation]("federation"); ok {
			s.fed, s.fedAt = &f, at // shown while the fresh list loads
			known(s.name(), at)
		}
	}
	if s.fed != nil && fresh(s.name()) {
		return poll
	}
	return tea.Batch(poll, s.reload())
}

// fedRecheck is how long servers' addresses and software are taken from
// the last list before they're all looked up again.
const fedRecheck = 24 * time.Hour

// listFederation is the server call; tests swap it out.
var listFederation = deploy.ListFederation

func (s *fedScreen) login() deploy.AdminLogin {
	return deploy.AdminLogin{User: s.cfg.AdminUser, Password: s.cfg.AdminPassword, Token: s.cfg.AdminToken, Via: s.cfg.AdminVia["Federations"]}
}

// saveToken keeps the session the admin script opened, as Users does.
func (s *fedScreen) saveToken(t string) {
	if t != "" && s.cfg.AdminToken != t {
		s.cfg.AdminToken = t
		_ = s.cfg.Save()
	}
}

func (s *fedScreen) reload() tea.Cmd {
	s.busy, s.err = true, nil
	s.gen++
	cfg, login, srv, gen := *s.cfg.Clone(), s.login(), s.server, s.gen
	var known *deploy.Federation
	if s.fed != nil && time.Since(s.fedAt) < fedRecheck {
		known = s.fed
	}
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		defer cancel()
		fed, err := listFederation(ctx, &cfg, &login, known)
		return fedMsg{srv, gen, fed, login.Token, err}
	})
}

func (s *fedScreen) retry(name string) tea.Cmd {
	s.busy, s.err, s.info = true, nil, ""
	cfg, login := *s.cfg.Clone(), s.login()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		err := deploy.RetryServer(ctx, &cfg, &login, name)
		return fedOpMsg{"Synapse tries " + name + " again with its next message", login.Token, err}
	})
}

// retryable reports whether t applies: the chosen server is failing.
func (s *fedScreen) retryable() bool {
	r, ok := s.current()
	return ok && !r.Failing.IsZero()
}

// country is where a server's name points, "?" if nowhere known.
func fedCountry(r deploy.FedServer) string {
	if p, ok := locate(r.Addr); ok {
		return p.Country
	}
	return "?"
}

// locate is geo.Locate, remembered: sorting and drawing ask for the same
// addresses many times a frame.
func locate(a netip.Addr) (geo.Place, bool) {
	if p, ok := located[a]; ok {
		return p.Place, p.ok
	}
	if len(located) > 20000 {
		clear(located)
	}
	p, ok := geo.Locate(a)
	located[a] = struct {
		geo.Place
		ok bool
	}{p, ok}
	return p, ok
}

var located = map[netip.Addr]struct {
	geo.Place
	ok bool
}{}

// rows are the servers the search and filters leave, sorted; worked out
// once a frame, as a frame asks for them several times.
func (s *fedScreen) rows() []deploy.FedServer {
	if s.fed == nil {
		return nil
	}
	if drawing != 0 && s.rowsAt == drawing && s.rowsFor == s.fed {
		return s.rowsMemo
	}
	s.rowsMemo, s.rowsAt, s.rowsFor = s.sortedRows(), drawing, s.fed
	return s.rowsMemo
}

func (s *fedScreen) sortedRows() []deploy.FedServer {
	q, now := strings.ToLower(strings.TrimSpace(s.search.Value())), time.Now()
	var out []deploy.FedServer
	for _, r := range s.fed.Servers {
		if q != "" && !strings.Contains(strings.ToLower(r.Name), q) ||
			fedStatuses[s.status] != "" && r.Status(now) != fedStatuses[s.status] ||
			!s.countries.keeps(fedCountry(r)) ||
			s.software != "" && r.Software != s.software {
			continue
		}
		out = append(out, r)
	}
	rpm := s.live.rpm(s.fedKey)
	slices.SortStableFunc(out, func(a, b deploy.FedServer) int {
		switch fedSorts[s.sortBy] {
		case "req/min":
			if c := cmp.Compare(rpm[b.Name], rpm[a.Name]); c != 0 {
				return c
			}
		case "15 min":
			if c := cmp.Compare(sum(s.live.series(b.Name, 15, now)), sum(s.live.series(a.Name, 15, now))); c != 0 {
				return c
			}
		case "status":
			if c := textOrder(a.Status(now), b.Status(now)); c != 0 {
				return c
			}
		case "address":
			if a.Addr.IsValid() != b.Addr.IsValid() {
				return map[bool]int{true: -1, false: 1}[a.Addr.IsValid()]
			}
			if c := a.Addr.Compare(b.Addr); c != 0 {
				return c
			}
		case "failing since":
			if c := timeOrder(a.Failing, b.Failing); c != 0 {
				return c
			}
		case "next try":
			if c := timeOrder(a.NextTry, b.NextTry); c != 0 {
				return c
			}
		case "rooms":
			if c := cmp.Compare(b.Rooms, a.Rooms); c != 0 {
				return c
			}
		case "users":
			if c := cmp.Compare(b.Users, a.Users); c != 0 {
				return c
			}
		case "software":
			if c := cmp.Compare(a.Software+" "+a.Version, b.Software+" "+b.Version); c != 0 {
				return c
			}
		case "where":
			if c := cmp.Compare(fedCountry(a), fedCountry(b)); c != 0 {
				return c
			}
		}
		return cmp.Compare(a.Name, b.Name)
	})
	if s.rev {
		slices.Reverse(out)
	}
	return out
}

func (s *fedScreen) current() (deploy.FedServer, bool) {
	rows := s.rows()
	if s.cursor < 0 || s.cursor >= len(rows) {
		return deploy.FedServer{}, false
	}
	return rows[s.cursor], true
}

// next is the value after cur in what the servers have of key, most
// common first, then back to "" (all).
func (s *fedScreen) next(cur string, key func(deploy.FedServer) string) string {
	count := map[string]int{}
	for _, r := range s.fed.Servers {
		if k := key(r); k != "" {
			count[k]++
		}
	}
	vals := slices.Collect(maps.Keys(count))
	slices.SortFunc(vals, func(a, b string) int {
		return cmp.Or(cmp.Compare(count[b], count[a]), cmp.Compare(a, b))
	})
	i := slices.Index(vals, cur)
	if i+1 >= len(vals) {
		return ""
	}
	return vals[i+1]
}

// fedKey says which server a hit came from: its name in Synapse's own
// log, else whichever server's name points at the address.
func (s *fedScreen) fedKey(h deploy.Hit) []string {
	if !h.Fed || s.fed == nil {
		return nil
	}
	if h.Who != "" {
		return []string{h.Who}
	}
	if s.byAddr == nil {
		s.byAddr = map[netip.Addr][]string{}
		for _, r := range s.fed.Servers {
			if r.Addr.IsValid() {
				s.byAddr[r.Addr] = append(s.byAddr[r.Addr], r.Name)
			}
		}
	}
	return s.byAddr[h.IP]
}

func (s *fedScreen) update(msg tea.Msg) tea.Cmd {
	if cmd, ok := s.live.update(s.cfg, msg, s.fedKey); ok {
		return cmd
	}
	switch m := msg.(type) {
	case fedMsg:
		if m.server != s.server || m.gen != s.gen {
			return nil
		}
		s.busy, s.err = false, m.err
		s.saveToken(m.token)
		if m.err == nil {
			noteFetched(s.name())
			saveCache("federation", *m.fed)
			s.fed, s.fedAt, s.byAddr = m.fed, time.Now(), nil
			s.fresh = newcomers("fed-seen", m.fed.Servers, time.Now())
			s.cursor = min(s.cursor, max(0, len(s.rows())-1))
		}
		return nil
	case fedDiagMsg:
		s.saveToken(m.token)
		if m.name == s.diag.name {
			s.diag.running, s.diag.steps, s.diag.err = false, m.steps, m.err
		}
		return nil
	case fedOpMsg:
		s.busy = false
		s.saveToken(m.token)
		if m.err != nil {
			s.err = m.err
			return nil
		}
		s.info = "✓ " + m.info
		return s.reload()
	case spinner.TickMsg:
		return spinning(s.busy || s.diag.running, &s.spin, m)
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
	if s.picker.on {
		return s.picker.pickServer(k, s.cfg.Domain, &s.place)
	}
	if s.cpick.on {
		return s.countryKey(k)
	}
	if s.searching {
		switch k.String() {
		case "enter", "esc", "up", "down":
			s.searching = false
			s.search.Blur()
			if k.String() == "esc" {
				s.search.SetValue("")
			}
			return nil
		}
		var cmd tea.Cmd
		s.search, cmd = s.search.Update(msg)
		s.cursor = 0
		return cmd
	}
	if !deploy.HasAdminAPI(s.cfg) || s.fed == nil {
		if k.String() == "r" && !s.busy && deploy.HasAdminAPI(s.cfg) {
			return s.reload()
		}
		return nil
	}
	if cmd, ok := s.live.replayKey(s.cfg, k.String()); ok {
		return cmd
	}
	s.cursor = cursorKey(k.String(), s.cursor, len(s.rows()))
	switch k.String() {
	case "esc":
		s.search.SetValue("")
		s.cursor = 0
	case "/":
		s.searching = true
		return s.search.Focus()
	case "s":
		s.status, s.cursor = (s.status+1)%len(fedStatuses), 0
	case "c":
		if mapFull == s.name() {
			mapFull = ""
		}
		s.cpick.on, s.cpick.sel = true, 0
		s.cpick.in.SetValue("")
		return s.cpick.in.Focus()
	case "v":
		s.software, s.cursor = s.next(s.software, func(r deploy.FedServer) string { return r.Software }), 0
	case "o", "O":
		r, _ := s.current()
		if k.String() == "o" {
			s.sortBy, s.rev = (s.sortBy+1)%len(fedSorts), false
		} else {
			s.rev = !s.rev
		}
		if i := slices.IndexFunc(s.rows(), func(x deploy.FedServer) bool { return x.Name == r.Name }); i >= 0 {
			s.cursor = i
		}
	case "1", "2", "3", "4", "5", "w", "m", "f", "+", "=", "-":
		mapKey("Federations", k.String())
	case "g":
		s.pic, s.shown = (s.pic+1)%len(fedPics), time.Now() // the graph opens with its intro
	case "F":
		s.focus = !s.focus
	case "x":
		s.cables = !s.cables
	case "T":
		s.lapse = time.Now()
	case "K":
		if r, ok := s.current(); ok && s.cables {
			s.info = s.cutNext(r)
		}
	case "l":
		return s.picker.openFor(s.name())
	case "ctrl+t":
		note, ok := switchVia(s.cfg, s.name())
		if ok {
			return tea.Batch(note, s.reload())
		}
		return note
	case "r":
		if !s.busy {
			return s.reload()
		}
	case "t":
		if r, _ := s.current(); s.retryable() && !s.busy {
			return s.retry(r.Name)
		}
	case "d":
		if r, ok := s.current(); ok && !s.diag.running {
			return s.diagnose(r.Name)
		}
	}
	return nil
}

func (s *fedScreen) pickRow(id string) bool {
	if s.searching || s.busy {
		return false
	}
	_, _, ok := rowClick(id, "row:", &s.cursor, len(s.rows()))
	return ok
}
func (s *fedScreen) rowKeys() string { return "t d" }

func (s *fedScreen) click(id string) (tea.Cmd, bool) {
	if s.searching || s.busy {
		return nil, false
	}
	if again, ok := sortClick(id, fedSorts, nil, &s.sortBy); ok {
		return s.update(sortKey(again)), true
	}
	if s.live.replayClick(id) {
		return nil, true
	}
	if cc := mapClickCountry(id); cc != "" && fedPics[s.pic] == "map" { // a country on the map: only it, or no more
		if s.countries[cc] == 1 {
			delete(s.countries, cc)
		} else {
			s.countries[cc] = 1
		}
		s.cursor = 0
		return nil, true
	}
	if was := s.cursor; strings.HasPrefix(id, "row:") {
		cmd, ok := listClick(id, &s.cursor, len(s.rows()), s.update)
		if ok && s.cursor == was { // the selected one again: in focus, or out
			s.focus = !s.focus
		}
		return cmd, ok
	}
	return nil, false
}

func (s *fedScreen) view(w, h int) string { return s.live.around(w, h, s.body) }

func (s *fedScreen) body(w, h int) string {
	if !deploy.HasAdminAPI(s.cfg) {
		return sMuted.Width(min(w, 70)).Render("The list of servers comes from Synapse's admin API, and this server runs " + homeserverName(s.cfg.Homeserver) + ".")
	}
	foot := s.footer()
	if s.fed == nil {
		return foot
	}
	rows := s.rows()
	st := &deploy.HostStats{}
	if s.fed.Self.IsValid() {
		st.Self = append(st.Self, s.fed.Self)
	}
	at, lapsing := s.lapseAt(time.Now())
	seen := map[string]time.Time{}
	if lapsing {
		seen, _, _ = loadCache[map[string]time.Time]("fed-seen")
	}
	for _, r := range rows {
		if !seen[r.Name].After(at) { // not yet met, at this point of the time-lapse
			st.PeerList = append(st.PeerList, deploy.Peer{ID: r.Name, Addr: r.Addr})
		}
	}
	rates, users := map[string]peerRate{}, map[string]float64{}
	for name, n := range s.live.rpm(s.fedKey) {
		rates[name] = peerRate{in: rpmRate(n)}
	}
	for _, r := range rows {
		users[r.Name] = float64(r.Users)
	}
	sc := mapScene{st: st, rates: rates, ripples: s.live.ripplesNow(), phase: livePhase(), big: true, fed: "servers it federates with", fx: mapEffects(), world: mapWorld("Federations"),
		weight: users, sizeBy: "users", fail: map[string]bool{}, clock: s.live.clock(), cables: s.cables, home: s.place, zoom: mapZoom("Federations")}
	if lapsing {
		sc.clock = "⏵ " + at.Format("Mon 01-02 15:00") + " · " + plural(len(st.PeerList), "server")
	}
	for _, r := range rows {
		sc.fail[r.Name] = r.Status(time.Now()) == "failing"
	}
	if r, ok := s.current(); ok && s.focus {
		sc.focus = r.Name
	}
	join := func(l []string) string { return strings.Join(l, "\n") }
	if mapFull == s.name() {
		return join(s.picture(sc, rows, w, h))
	}
	if mapBeside("Federations", w >= 100 && !s.narrow && (!sc.world || s.pic != 0)) { // the world is wide: above the list, not beside it
		sw := clampInt(w*38/100, 40, 56)
		side := s.side(rows, sw, h, foot)
		if s.picker.on {
			side = s.picker.rows("Where is "+s.cfg.Domain+"?", sw)
		}
		if s.cpick.on {
			side = s.countryRows(sw, h)
		}
		pw := w - sw - 2
		mapRows := s.picture(sc, rows, pw, h)
		for i := range mapRows {
			// padded out: a short row (the graph's legend) pulled the side's line left
			mapRows[i] += strings.Repeat(" ", max(0, pw-ansi.StringWidth(mapRows[i]))) + "  "
			if i < len(side) {
				mapRows[i] += side[i]
			}
		}
		return join(mapRows)
	}
	mh := clampInt(h/2, 9, 26)
	if sc.world {
		mh = worldHeight(w, h)
	}
	if s.picker.on {
		return join(s.picture(sc, rows, w, mh)) + "\n\n" + join(s.picker.rows("Where is "+s.cfg.Domain+"?", w))
	}
	if s.cpick.on {
		return join(s.picture(sc, rows, w, mh)) + "\n\n" + join(s.countryRows(w, h-mh-1))
	}
	return join(s.picture(sc, rows, w, mh)) + "\n\n" + join(s.side(rows, w, h-mh-1, foot))
}

// picture is the map, or with g the graph, w×h.
func (s *fedScreen) picture(sc mapScene, rows []deploy.FedServer, w, h int) []string {
	switch fedPics[s.pic] {
	case "graph":
		return fedGraph(rows, s.cursor, s.cfg.Domain, w, h, graphLife{phase: livePhase(), rpm: s.live.rpm(s.fedKey), fresh: s.fresh, since: time.Since(s.shown).Seconds(), last: s.lastHits()})
	case "charts":
		return s.charts(rows, w, h)
	case "globe":
		return s.globe(rows, w, h)
	}
	return swarmMap(sc, w, h)
}

// fedPics are what g cycles through, in place of the map.
var fedPics = []string{"map", "graph", "charts", "globe"}

// charts are how federation is doing, the last hour's requests from
// other servers, and the servers by country and by software.
func (s *fedScreen) charts(rows []deploy.FedServer, w, h int) []string {
	now := time.Now()
	n := map[string]int{}
	var countries, software []string
	for _, r := range rows {
		n[r.Status(now)]++
		countries = append(countries, cmp.Or(fedCountry(r), "?"))
		software = append(software, cmp.Or(r.Software, "didn't say"))
	}
	ringH := clampInt(h/3, 4, 8)
	out := ring([]ringPart{{"working", n["working"], cMint}, {"backing off", n["backing off"], cAmber}, {"failing", n["failing"], cRed}},
		"sending to them", w, ringH)
	out = append(out, "")
	if s.live.read {
		out = append(append(out, lineChart("requests a minute from other servers, last hour", s.live.series("", historyMins, now), w, clampInt(h/4, 3, 7), cMint)...), "")
	}
	room, half := max(3, h-len(out)), (w-2)/2
	out = append(out, beside(bars("by country", tally(countries, room-1), half, cPurple), bars("by software", tally(software, room-1), w-half-2, cPink), half)...)
	return box(out, w, h)
}

// side is the filters, the list and the chosen server's card, in h rows.
func (s *fedScreen) side(rows []deploy.FedServer, w, h int, foot string) []string {
	chip := func(key, label, val string) string {
		v := sMuted.Render("any")
		if val != "" {
			v = sAccent.Render(val)
		}
		return mark("key:"+key, keyChip(key)+sMuted.Render(" "+label+" ")+v)
	}
	search := mark("key:/", keyChip("/")+sMuted.Render(" search"))
	if s.searching || s.search.Value() != "" {
		s.search.SetWidth(max(8, min(24, w/2)))
		search = s.search.View()
	}
	head := []string{
		sTitle.Render(plural(len(rows), "server")) + sMuted.Render(fmt.Sprintf(" of %d", len(s.fed.Servers))) + "   " + search,
		chip("s", "status", fedStatuses[s.status]) + "  " + chip("c", "country", s.countries.chip()),
		chip("v", "software", s.software) + "  " + mark("key:o", keyChip("o")+sMuted.Render(" by ")+sAccent.Render(fedSorts[s.sortBy])) +
			"  " + mark("key:g", keyChip("g")+sMuted.Render(" ")+sAccent.Render(fedPics[s.pic])),
		fxChips("Federations"),
		"",
	}
	for i := range head {
		head[i] = truncate(head[i], w)
	}
	var card []string
	if r, ok := s.current(); ok {
		card = append([]string{""}, strings.Split(s.card(r, w), "\n")...)
	}
	var tail []string
	if foot != "" {
		tail = append([]string{""}, strings.Split(foot, "\n")...)
	}
	listH := max(3, h-len(head)-len(card)-len(tail))
	var list []string
	if len(rows) == 0 {
		list = []string{sMuted.Render("No server matches.")}
	} else {
		cols := s.cols(w - colGap)
		cells := func(i int) []string { return s.rowCells(rows[i], cols, i == s.cursor) }
		list = strings.Split(tableView(cols, sortedTitle(fedSorts[s.sortBy], s.rev), len(rows), cells, s.cursor, listH, w, func(i int) string { return "row:" + fmt.Sprint(i) }), "\n")
	}
	out := append(append(append(head, list...), card...), tail...)
	return out[:min(len(out), max(h, 0))]
}

func fedDot(r deploy.FedServer) string {
	switch r.Status(time.Now()) {
	case "working":
		return sGood.Render("●")
	case "backing off":
		return sWarn.Render("●")
	}
	return sBad.Render("●")
}

func (s *fedScreen) cols(w int) []col {
	return shownCols(s.name(), w, fedSorts[s.sortBy], s.allCols()...)
}

// exportRows are the servers as filtered and sorted, for E.
func (s *fedScreen) exportRows() [][]string {
	all := s.allCols()
	all[0].w = 1000
	var out [][]string
	now := time.Now()
	for _, r := range s.rows() {
		c := append([]string{r.Name}, s.rowCells(r, all, false)[1:]...)
		c[6], c[7] = fmt.Sprintf("%.0f", sum(s.live.series(r.Name, 15, now))), r.Status(now) // figures, not glyphs
		out = append(out, c)
	}
	return out
}

func (s *fedScreen) allCols() []col {
	return []col{{title: "name"}, {title: "users", w: 6, right: true}, {title: "rooms", w: 6, right: true},
		{title: "req/min", w: 7, right: true}, {title: "software", w: 18}, {title: "where", w: 5}, {title: "15 min", w: 8},
		{title: "status", w: 11, off: true}, {title: "address", w: 15, off: true},
		{title: "failing since", w: 16, off: true}, {title: "next try", w: 16, off: true}}
}

func (s *fedScreen) rowCells(r deploy.FedServer, cols []col, on bool) []string {
	name := lipgloss.NewStyle().Foreground(cText)
	if on {
		name = sTitle
	}
	soft := sFaint.Render("–")
	if r.Software != "" {
		soft = sMuted.Render(r.Software + " " + r.Version)
	}
	addr := sFaint.Render("–")
	if r.Addr.IsValid() {
		addr = sMuted.Render(r.Addr.String())
	}
	when := func(t time.Time) string {
		if t.IsZero() {
			return sFaint.Render("–")
		}
		return sMuted.Render(t.Format("2006-01-02 15:04"))
	}
	rate := sFaint.Render("–")
	if n := s.live.rpm(s.fedKey)[r.Name]; n > 0 {
		rate = sGood.Render(fmt.Sprintf("%.0f", math.Ceil(n)))
	}
	return []string{fedDot(r) + " " + name.Render(truncate(r.Name, max(1, cols[0].w-2))),
		sMuted.Render(fmt.Sprint(r.Users)), sMuted.Render(fmt.Sprint(r.Rooms)), rate, soft, sMuted.Render(fedCountry(r)), trend(s.live.series(r.Name, 15, time.Now()), 8),
		fedDot(r) + " " + sMuted.Render(r.Status(time.Now())), addr, when(r.Failing), when(r.NextTry)}
}

func (s *fedScreen) card(r deploy.FedServer, w int) string {
	inner := w - 4
	lines := []string{fedDot(r) + "  " + gradient(truncate(r.Name, inner-4))}
	kv := func(k, v string) { lines = append(lines, truncate(sMuted.Render(fmt.Sprintf("%-10s", k))+v, inner)) }
	switch st := r.Status(time.Now()); st {
	case "working":
		kv("Sending", sGood.Render("works"))
	default:
		v := sBad.Render("fails") + sMuted.Render(" since "+r.Failing.Format("2006-01-02 15:04"))
		if st == "backing off" {
			v += sMuted.Render(", next try " + r.NextTry.Format("01-02 15:04"))
		}
		kv("Sending", v)
	}
	kv("Shares", sTitle.Render(plural(r.Rooms, "room"))+sMuted.Render(", ")+sTitle.Render(plural(r.Users, "user"))+sMuted.Render(" of theirs"))
	switch {
	case r.Software != "":
		kv("Runs", sTitle.Render(r.Software)+" "+sMuted.Render(r.Version))
	case r.Failing.IsZero():
		kv("Runs", sFaint.Render("didn't say, or wasn't asked"))
	}
	if s.live.read {
		n := s.live.rpm(s.fedKey)[r.Name]
		v := sFaint.Render("nothing in the last minute")
		if n > 0 {
			v = sGood.Render(fmt.Sprintf("%.0f requests a minute", math.Ceil(n)))
		}
		kv("To us", v)
		kv("Last hour", trend(s.live.series(r.Name, historyMins, time.Now()), min(30, inner-10)))
	}
	if route, ok := s.routeOf(r); ok && s.cables {
		d, names := routeKm(route)
		over := sFaint.Render("land only")
		if len(names) > 0 {
			over = strings.Join(names, ", ")
		}
		kv("Way", sTitle.Render(fmt.Sprintf("%.0f km", d))+sMuted.Render(" · ")+over)
	}
	if r.Addr.IsValid() {
		where, isp := peerWhere(r.Addr)
		if isp == "abroad" {
			isp = ""
		}
		kv("Address", r.Addr.String()+sMuted.Render("  "+strings.TrimSpace(where+" "+isp)))
	} else {
		kv("Address", sFaint.Render("its name has none"))
	}
	if s.diag.name == r.Name {
		lines = append(lines, "")
		lines = append(lines, s.diag.view(r, inner, s.spin.View())...)
	}
	if !r.Failing.IsZero() {
		lines = append(lines, mark("key:t", keyChip("t")+" "+sMuted.Render("try again now"))+"   "+mark("key:d", keyChip("d")+" "+sMuted.Render("diagnose")))
	}
	return picked(lines, w)
}

func (s *fedScreen) footer() string {
	switch {
	case s.busy && s.fed == nil:
		return s.spin.View() + sMuted.Render(" asking Synapse, and every server it federates with for its software; a minute or two…")
	case s.busy:
		return s.spin.View() + sMuted.Render(" updating the list from "+ago(s.fedAt)+"…")
	case s.err != nil:
		out := sBad.Render("✗ " + s.err.Error())
		if _, bad := s.err.(deploy.ErrAdminLogin); bad || s.cfg.AdminUser == "" {
			out += "\n" + sMuted.Render("Sign in on Users first; Federations uses the same admin account.")
		}
		return out
	case s.info != "":
		return sGood.Render(s.info)
	case s.live.err != nil:
		return sFaint.Render("Live traffic: " + s.live.err.Error())
	}
	return ""
}

// lastHits is when each server's latest request came, for the graph's flare.
func (s *fedScreen) lastHits() map[string]time.Time {
	out := map[string]time.Time{}
	for _, h := range s.live.hits {
		for _, k := range s.fedKey(h) {
			if h.At.After(out[k]) {
				out[k] = h.At
			}
		}
	}
	return out
}
