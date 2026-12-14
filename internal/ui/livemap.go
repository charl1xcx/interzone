package ui

import (
	"cmp"
	"fmt"
	"github.com/charmbracelet/x/ansi"
	"math"
	"net/netip"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
	"interzone/internal/geo"
)

// ── Manage › Live ──────────────────────────────────────────────────
//
// The homeserver's people on the map, each at the address they last used,
// with a line to the server that shines and runs faster the more requests
// they make a minute. Who made a request is Synapse's own access log when
// it's on (e switches it, from the next Update), else guessed from nginx's
// log and the addresses Synapse saw each user at. n hides the names.

type liveScreen struct {
	place   *geo.Place // where the user says this server is (l), over its address's place
	picker  placePicker
	cfg     *config.Config
	server  string
	live    live
	hide    bool // names hidden
	confirm bool // e pressed: y switches the access log
	info    string
	pic     int             // g: the map, the graph or charts (livePics)
	shownAt time.Time       // when the picture last changed: the graph's intro
	fresh   map[string]bool // people first seen today
	freshOf int             // how many people fresh was worked out for
	sortBy  int             // o: liveSorts
	rev     bool            // O: sortBy the other way round
}

func newLiveScreen() *liveScreen {
	return &liveScreen{live: live{to: "Live"}, picker: newPlacePicker()}
}

func (s *liveScreen) tool()            {}
func (s *liveScreen) name() string     { return "Live" }
func (s *liveScreen) title() string    { return "Who's using " + s.cfg.Domain + ", live" }
func (s *liveScreen) typing() bool     { return s.picker.on }
func (s *liveScreen) handlesEsc() bool { return s.confirm || s.picker.on || s.live.replay != nil }
func (s *liveScreen) leave(*config.Config) {
	s.live.close()
	saveViewPrefs(map[string]int{"live.pic": s.pic, "live.sort": s.sortBy, "live.rev": map[bool]int{true: 1}[s.rev]})
}
func (s *liveScreen) animating() bool { return s.cfg.Homeserver == "synapse" }

func (s *liveScreen) keys() [][2]string {
	if s.confirm {
		return [][2]string{{"y", "save it"}, {"esc", "cancel"}}
	}
	if s.picker.on {
		return placeKeys
	}
	if s.live.replay != nil {
		return s.live.replayKeys()
	}
	names := "hide names"
	if s.hide {
		names = "show names"
	}
	return append(append([][2]string{{"n", names}, {"g", livePics[(s.pic+1)%len(livePics)]},
		{"o", "sort: " + liveSorts[(s.sortBy+1)%len(liveSorts)]}, {"e", "Synapse's access log"}},
		s.live.replayKeys()...), append(fxKeys("Live"), [2]string{"l", "location"})...)
}

func (s *liveScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	s.place = loadPlace(serverPlaceFile(), c.Domain)
	if srv := config.Active(); srv != s.server {
		p := viewPrefs()
		s.server, s.pic, s.sortBy = srv, pref(p, "live.pic", len(livePics)), pref(p, "live.sort", len(liveSorts))
		s.rev = p["live.rev"] == 1
	}
	return s.live.open(c, s.server)
}

// exactLog is whether Synapse's access log is set to be on.
func (s *liveScreen) exactLog() bool { return s.cfg.Overrides[deploy.AccessLogVar] != "" }

// userKey says whose a request was: the user Synapse logged, else everyone
// lately at its address.
func (s *liveScreen) userKey(h deploy.Hit) []string {
	switch {
	case h.Fed:
		return nil
	case h.Who != "":
		return []string{h.Who}
	}
	return s.live.ipUsers[h.IP]
}

type liveUser struct {
	id  string
	ip  netip.Addr
	rpm float64
}

// users is everyone seen in the last week, at their latest address, the
// busiest first.
func (s *liveScreen) users() []liveUser {
	at := map[string]netip.Addr{}
	for _, u := range s.live.seenIPs {
		if _, ok := at[u.User]; !ok {
			at[u.User] = u.IP
		}
	}
	hits, _ := s.live.shown()
	for _, h := range hits { // the newest last
		if !h.Fed && h.Who != "" && h.IP.IsValid() {
			at[h.Who] = h.IP
		}
	}
	rpm := s.live.rpm(s.userKey)
	out := make([]liveUser, 0, len(at))
	for id, ip := range at {
		out = append(out, liveUser{id, ip, rpm[id]})
	}
	now := time.Now()
	key := func(u liveUser) (float64, string) { // the figure or text it's sorted by
		where, isp := peerWhere(u.ip)
		switch liveSorts[s.sortBy] {
		case "name":
			return 0, s.shown(u.id)
		case "where":
			return 0, where
		case "network":
			return 0, isp
		case "address":
			return 0, u.ip.String()
		case "15 min":
			return sum(s.live.series(u.id, 15, now)), ""
		case "last hour":
			return sum(s.live.series(u.id, historyMins, now)), ""
		}
		return u.rpm, ""
	}
	slices.SortStableFunc(out, func(a, b liveUser) int {
		na, ta := key(a)
		nb, tb := key(b)
		return cmp.Or(cmp.Compare(nb, na), textOrder(ta, tb), cmp.Compare(b.rpm, a.rpm), cmp.Compare(a.id, b.id))
	})
	if s.rev {
		slices.Reverse(out)
	}
	return out
}

// click sorts by a column whose title was clicked.
func (s *liveScreen) click(id string) (tea.Cmd, bool) {
	if s.live.replayClick(id) {
		return nil, true
	}
	if s.confirm || s.live.replay != nil {
		return nil, false
	}
	again, ok := sortClick(id, liveSorts, nil, &s.sortBy)
	if !ok {
		return nil, false
	}
	return s.update(sortKey(again)), true
}

// shown is how a user is named: the local part alone for this server's.
func (s *liveScreen) shown(id string) string {
	return strings.TrimSuffix(id, ":"+s.cfg.Domain)
}

func (s *liveScreen) update(msg tea.Msg) tea.Cmd {
	if cmd, ok := s.live.update(s.cfg, msg, s.userKey); ok {
		return cmd
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || s.cfg.Homeserver != "synapse" {
		return nil
	}
	if s.picker.on {
		return s.picker.pickServer(k, s.cfg.Domain, &s.place)
	}
	if s.confirm {
		switch k.String() {
		case "y":
			s.confirm = false
			if s.exactLog() {
				delete(s.cfg.Overrides, deploy.AccessLogVar)
				s.info = "✓ Saved: Synapse stops logging each request at the next Update."
			} else {
				if s.cfg.Overrides == nil {
					s.cfg.Overrides = map[string]string{}
				}
				s.cfg.Overrides[deploy.AccessLogVar] = deploy.AccessLogValue
				s.info = "✓ Saved: Synapse logs each request, with who made it, from the next Update (Manage › Update; it restarts Synapse)."
			}
			if err := s.cfg.Save(); err != nil {
				s.info = "✗ " + err.Error()
			}
		case "esc", "n":
			s.confirm = false
		}
		return nil
	}
	if cmd, ok := s.live.replayKey(s.cfg, k.String()); ok {
		return cmd
	}
	switch k.String() {
	case "n":
		s.hide = !s.hide
	case "e":
		s.confirm, s.info = true, ""
	case "l":
		return s.picker.openFor(s.name())
	case "g":
		s.pic, s.shownAt = (s.pic+1)%len(livePics), time.Now()
	case "o":
		s.sortBy, s.rev = (s.sortBy+1)%len(liveSorts), false
	case "O":
		s.rev = !s.rev
	default:
		mapKey("Live", k.String())
	}
	return nil
}

func (s *liveScreen) view(w, h int) string { return s.live.around(w, h, s.body) }

func (s *liveScreen) body(w, h int) string {
	if s.cfg.Homeserver != "synapse" {
		return sMuted.Width(min(w, 70)).Render("Who made each request comes from Synapse's logs and database, and this server runs " + homeserverName(s.cfg.Homeserver) + ".")
	}
	users := s.users()
	st := &deploy.HostStats{Self: s.live.self}
	rates, reqs := map[string]peerRate{}, map[string]float64{}
	for _, u := range users {
		if u.ip.IsValid() && u.ip.IsGlobalUnicast() && !u.ip.IsPrivate() {
			st.PeerList = append(st.PeerList, deploy.Peer{ID: s.shown(u.id), Addr: u.ip})
			rates[s.shown(u.id)] = peerRate{in: rpmRate(u.rpm)}
			reqs[s.shown(u.id)] = u.rpm
		}
	}
	sc := mapScene{st: st, rates: rates, ripples: s.live.ripplesNow(), phase: livePhase(), big: true, fed: "people, where they last connected from", fx: mapEffects(), names: !s.hide, world: mapWorld("Live"),
		weight: reqs, sizeBy: "requests", clock: s.live.clock(), home: s.place, zoom: mapZoom("Live")}
	join := func(l []string) string { return strings.Join(l, "\n") }
	if mapFull == s.name() {
		return join(s.picture(sc, users, w, h))
	}
	if mapBeside("Live", w >= 100 && (!sc.world || s.pic != 0)) { // the world is wide: above the list, not beside it
		sw := clampInt(w*32/100, 38, 50)
		side := s.side(users, sw, h)
		if s.picker.on {
			side = s.picker.rows("Where is "+s.cfg.Domain+"?", sw)
		}
		pw := w - sw - 2
		rows := s.picture(sc, users, pw, h)
		for i := range rows {
			rows[i] += strings.Repeat(" ", max(0, pw-ansi.StringWidth(rows[i]))) + "  " // a short row (the graph's legend) pulled the side's line left
			if i < len(side) {
				rows[i] += side[i]
			}
		}
		return join(rows)
	}
	mh := clampInt(h*3/5, 9, 26)
	if sc.world {
		mh = worldHeight(w, h)
	}
	if s.picker.on {
		return join(s.picture(sc, users, w, mh)) + "\n\n" + join(s.picker.rows("Where is "+s.cfg.Domain+"?", w))
	}
	return join(s.picture(sc, users, w, mh)) + "\n\n" + join(s.side(users, w, h-mh-1))
}

// rowCells are a person's cells after their name.
func (s *liveScreen) rowCells(u liveUser) []string {
	where, isp := peerWhere(u.ip)
	rate := sFaint.Render("idle")
	if u.rpm > 0 {
		rate = sTitle.Render(fmt.Sprintf("%.0f", math.Ceil(u.rpm)))
	}
	addr := sFaint.Render("–")
	if u.ip.IsValid() && !s.hide {
		addr = sMuted.Render(u.ip.String())
	}
	now := time.Now()
	return []string{"", rate, sMuted.Render(where), trend(s.live.series(u.id, 15, now), 8),
		addr, sMuted.Render(isp), sMuted.Render(fmt.Sprintf("%.0f", sum(s.live.series(u.id, historyMins, now))))}
}

// exportRows are the people as sorted, for E; the sparkline is the last
// 15 minutes' requests.
func (s *liveScreen) exportRows() [][]string {
	var out [][]string
	for _, u := range s.users() {
		name := s.shown(u.id)
		if s.hide {
			name = "someone"
		}
		c := s.rowCells(u)
		c[0], c[3] = name, fmt.Sprintf("%.0f", sum(s.live.series(u.id, 15, time.Now())))
		out = append(out, c)
	}
	return out
}

// liveSorts are what o orders the list by, the busiest first at first.
var liveSorts = []string{"req/min", "name", "where", "15 min", "address", "network", "last hour"}

// allCols are the list's columns, its first the name; the sparkline is
// left out first when it's too narrow for all of them.
func (s *liveScreen) allCols() []col {
	return []col{{title: "name"}, {title: "req/min", w: 7, right: true}, {title: "where", w: 12}, {title: "15 min", w: 8},
		{title: "address", w: 15, off: true}, {title: "network", w: 14, off: true}, {title: "last hour", w: 9, right: true, off: true}}
}

// picture is the map, or with g the charts: who's active, the last hour's
// requests, and people by country and by requests.
func (s *liveScreen) picture(sc mapScene, users []liveUser, w, h int) []string {
	switch livePics[s.pic] {
	case "graph":
		return s.graph(users, w, h)
	case "map":
		return swarmMap(sc, w, h)
	}
	now := time.Now()
	active, idle := 0, 0
	var countries []string
	var top []barRow
	for _, u := range users {
		if u.rpm > 0 {
			active++
		} else {
			idle++
		}
		where, _ := peerWhere(u.ip)
		countries = append(countries, cmp.Or(where, "?"))
		name := s.shown(u.id)
		if s.hide {
			name = "someone"
		}
		if n := slices.Max(append(s.live.series(u.id, historyMins, now), 0)); n > 0 {
			top = append(top, barRow{name, n})
		}
	}
	slices.SortFunc(top, func(a, b barRow) int { return cmp.Compare(b.n, a.n) })
	out := ring([]ringPart{{"active this minute", active, cMint}, {"idle this week", idle, cFaint}}, "people", w, clampInt(h/3, 4, 8))
	out = append(append(out, ""), lineChart("requests a minute, last hour", s.live.series("", historyMins, now), w, clampInt(h/4, 3, 7), cMint)...)
	out = append(out, "")
	room, half := max(3, h-len(out)), (w-2)/2
	out = append(out, beside(bars("where they are", tally(countries, room-1), half, cPurple),
		bars("busiest minute, last hour", top[:min(len(top), room-1)], w-half-2, cMint), half)...)
	return box(out, w, h)
}

func (s *liveScreen) side(users []liveUser, w, h int) []string {
	active, total := 0, 0.0
	for _, u := range users {
		if u.rpm > 0 {
			active++
			total += u.rpm
		}
	}
	src := sMuted.Render("who's who guessed from nginx's log and the addresses Synapse saw them at")
	switch {
	case s.live.exact:
		src = sGood.Render("exact") + sMuted.Render(": from Synapse's access log")
	case s.exactLog():
		src = sMuted.Render("Synapse's access log is set to come on at the next Update; until then guessed from addresses")
	}
	names := "hide names"
	if s.hide {
		names = "show names"
	}
	out := []string{
		sTitle.Render(fmt.Sprintf("%d active", active)) + sMuted.Render(fmt.Sprintf(" of %d this week · %.0f requests a minute", len(users), math.Ceil(total))),
	}
	out = append(out, strings.Split(sMuted.Width(w).Render(src), "\n")...)
	out = append(out,
		mark("key:n", keyChip("n")+" "+sMuted.Render(names))+"  "+mark("key:e", keyChip("e")+" "+sMuted.Render("access log")),
		fxChips("Live"), "")
	for i := range out {
		out[i] = truncate(out[i], w)
	}
	out = append(out, networkRows(networks(users, &s.live, time.Now()), w, 4)...)
	var tail []string
	switch {
	case s.confirm && s.exactLog():
		tail = []string{sWarn.Render("Stop Synapse's access log at the next Update? y saves it")}
	case s.confirm:
		tail = strings.Split(sWarn.Width(w).Render("Have Synapse log every request with who made it, from the next Update (which restarts Synapse)? Its log grows with your traffic. y saves it"), "\n")
	case s.info != "":
		tail = strings.Split(sMuted.Width(w).Render(s.info), "\n")
	case s.live.err != nil:
		tail = strings.Split(sBad.Width(w).Render("✗ "+s.live.err.Error()), "\n")
	case !s.live.read:
		tail = []string{sMuted.Render("reading the server's logs…")}
	}
	if len(tail) > 0 {
		tail = append([]string{""}, tail...)
	}
	sorted := liveSorts[s.sortBy]
	cols := shownCols(s.name(), w-2, sorted, s.allCols()...)
	if len(users) > 0 {
		out = append(out, colHeader(cols, sortedTitle(sorted, s.rev))) // its two-column margin is the rows' dot
	}
	room := max(0, h-len(out)-len(tail))
	for i, u := range users {
		if i == room {
			break
		}
		if i == room-1 && len(users) > room {
			out = append(out, sFaint.Render(fmt.Sprintf("  … %d more", len(users)-i)))
			break
		}
		name := s.shown(u.id)
		if s.hide {
			name = "someone"
		}
		dot := sFaint.Render("○")
		if u.rpm > 0 {
			dot = sGood.Render("●")
		}
		out = append(out, dot+" "+cells(cols, append([]string{name}, s.rowCells(u)[1:]...)...))
	}
	return append(out, tail...)
}

// graph is Federations' sky for the people using the server: nearer the
// more requests they sent in the last hour, bigger the more a minute now,
// each town its slice, and the people on the same network joined.
func (s *liveScreen) graph(users []liveUser, w, h int) []string {
	now := time.Now()
	rows := make([]deploy.FedServer, len(users))
	where := map[string][2]string{}
	for i, u := range users {
		town, isp := peerWhere(u.ip)
		where[u.id] = [2]string{town, isp}
		rows[i] = deploy.FedServer{Name: u.id, Addr: u.ip, Rooms: int(sum(s.live.series(u.id, historyMins, now))), Users: int(math.Round(u.rpm * 10)), Software: isp}
	}
	if len(users) != s.freshOf { // someone came: who's new today
		s.fresh, s.freshOf = newcomers("live-seen", rows, now), len(users)
	}
	last := map[string]time.Time{}
	hits, _ := s.live.shown()
	for _, h := range hits {
		for _, k := range s.userKey(h) {
			if h.At.After(last[k]) {
				last[k] = h.At
			}
		}
	}
	rpm := map[string]float64{}
	for _, u := range users {
		rpm[u.id] = u.rpm
	}
	return fedGraph(rows, -1, s.cfg.Domain, w, h, graphLife{phase: livePhase(), rpm: rpm, fresh: s.fresh, since: time.Since(s.shownAt).Seconds(), last: last,
		noun:   "people",
		region: func(r deploy.FedServer) string { return cmp.Or(where[r.Name][0], "?") },
		label: func(r deploy.FedServer) string {
			if s.hide {
				return "someone"
			}
			return s.shown(r.Name)
		},
		stats: func(r deploy.FedServer) string {
			out := fmt.Sprintf("%.0f/min · %d this hour", float64(r.Users)/10, r.Rooms)
			if t := where[r.Name][0]; t != "" && t != "unknown" {
				out += " · " + t
			}
			return out
		},
		legend: sMuted.Render("big: busy now · near: busy this hour  ") + sWarn.Render("✦") + sMuted.Render(" new today") + sFaint.Render("  ⠂⠂ same network"),
	})
}

// livePics are Live's g pictures: Federations', but for the globe.
var livePics = fedPics[:3]
