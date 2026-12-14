package ui

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── The cards' details ─────────────────────────────────────────────
//
// Users' and Rooms' cards, beside the list, run from the top of the
// screen to the bottom with all there is to know: fetched once the cursor
// rests on a row (i fetches again), kept for the run, and scrolled with
// pgup and pgdn (shift+↑↓ a line at a time).

// info is what's known beyond the list of one person or room.
type info[T any] struct {
	running bool
	err     error
	d       *T
	names   map[string]string // room IDs → names, from Rooms' last list
	audit   []deploy.AuditEntry
}

type userDetailsMsg struct {
	server, id, token string
	d                 *deploy.UserDetails
	err               error
}

func (userDetailsMsg) owner() string { return "Users" }

type roomDetailsMsg struct {
	to, server, id, token string
	d                     *deploy.RoomDetails
	err                   error
}

func (m roomDetailsMsg) owner() string { return cmp.Or(m.to, "Rooms") }

func (s *usersScreen) asked(id string) bool { return s.details[id] != nil }
func (s *roomsScreen) asked(id string) bool { return s.details[id] != nil }

// detailsOK is whether the server gives the details: Synapse's admin API.
func detailsOK(c *config.Config) bool { return c.Homeserver == "synapse" && !deploy.RoomAdmin(c) }

func (s *usersScreen) loadDetails(id string) tea.Cmd {
	if !detailsOK(s.cfg) {
		return nil
	}
	if s.details == nil {
		s.details = map[string]*info[deploy.UserDetails]{}
	}
	old := s.details[id]
	if old == nil {
		var fresh bool
		if old, fresh = savedCard[deploy.UserDetails](id); fresh {
			s.details[id] = old
			return nil
		}
	}
	if old != nil && old.running {
		return nil
	}
	s.details[id] = &info[deploy.UserDetails]{running: true}
	if old != nil {
		s.details[id].d = old.d // shown while it's read again
	}
	cfg, login, srv := *s.cfg.Clone(), s.login, s.server
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		d, err := deploy.ReadUserDetails(ctx, &cfg, &login, id)
		return userDetailsMsg{srv, id, login.Token, d, err}
	}
}

func (s *roomsScreen) loadDetails(id string) tea.Cmd {
	if !detailsOK(s.cfg) {
		return nil
	}
	if s.details == nil {
		s.details = map[string]*info[deploy.RoomDetails]{}
	}
	old := s.details[id]
	if old == nil {
		var fresh bool
		if old, fresh = savedCard[deploy.RoomDetails](id); fresh {
			s.details[id] = old
			return nil
		}
	}
	if old != nil && old.running {
		return nil
	}
	s.details[id] = &info[deploy.RoomDetails]{running: true}
	if old != nil {
		s.details[id].d = old.d
	}
	cfg, login, srv, to := *s.cfg.Clone(), s.login(), s.server, s.name()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		d, err := deploy.ReadRoomDetails(ctx, &cfg, &login, id)
		return roomDetailsMsg{to, srv, id, login.Token, d, err}
	}
}

// savedDetails is a card's details as saved for the next run.
type savedDetails[T any] struct {
	At time.Time
	D  T
}

func cardsName[T any]() string { var z T; return fmt.Sprintf("cards-%T", z) }

// savedCard is a card read before, this run or an earlier one, and
// whether it's under freshFor old, so not read again.
func savedCard[T any](id string) (*info[T], bool) {
	m, _, _ := loadCache[map[string]savedDetails[T]](cardsName[T]())
	c, ok := m[id]
	if !ok {
		return nil, false
	}
	in := &info[T]{}
	took(in, &c.D, nil, id)
	return in, time.Since(c.At) < freshFor
}

// keepCard saves a card that came back, for it to show at once next time.
// shortcut: every card read is kept, none dropped; cap it if the file grows past a few MB.
func keepCard[T any](id string, d *T, err error) {
	if err != nil || d == nil {
		return
	}
	m, _, _ := loadCache[map[string]savedDetails[T]](cardsName[T]())
	if m == nil {
		m = map[string]savedDetails[T]{}
	}
	m[id] = savedDetails[T]{time.Now(), *d}
	saveCache(cardsName[T](), m)
}

// took files what came back, with the room names and audit entries the
// card shows beside it.
func took[T any](in *info[T], d *T, err error, id string) {
	in.running, in.err = false, err
	if err == nil {
		in.d = d
	}
	in.names = map[string]string{}
	if rs, _, ok := loadCache[[]deploy.Room]("rooms"); ok {
		for _, r := range rs {
			in.names[r.ID] = r.Title()
		}
	}
	all, _ := deploy.ReadAudit(config.Active())
	in.audit = nil
	for _, e := range all {
		if strings.Contains(e.What, id) {
			in.audit = append(in.audit, e)
		}
	}
}

// roomName is a room's name when Rooms knows it, else its ID.
func roomName(names map[string]string, id string) string {
	return cmp.Or(names[id], id)
}

// scrollCard boxes lines h tall from line *top, saying how much is above
// and below.
func scrollCard(lines []string, w, h int, top *int) string {
	inner := max(3, h-2)
	*top = max(0, min(*top, len(lines)-inner))
	if len(lines) <= inner {
		return mark("card:", card("", lines, w, 0, cPurple)) // as tall as what it says: no empty box below
	}
	view := slices.Clone(lines[*top : *top+inner])
	if *top > 0 {
		view[0] = sFaint.Render(fmt.Sprintf("↑ %d more · pgup", *top))
	}
	if rest := len(lines) - *top - inner; rest > 0 {
		view[inner-1] = sFaint.Render(fmt.Sprintf("↓ %d more · pgdn", rest+1))
	}
	return mark("card:", card("", view, w, inner, cPurple)) // the wheel over it scrolls it (mouse.go)
}

// cardScroller is a screen whose card the wheel scrolls, n lines down
// (up when negative).
type cardScroller interface{ scrollCard(n int) }

// scrollKey moves a card for pgup, pgdn and shift+↑↓; used says so.
func scrollKey(k string, top *int, h int) bool {
	page := max(1, h-4)
	switch k {
	case "pgdown":
		*top += page
	case "pgup":
		*top = max(0, *top-page)
	case "shift+down":
		*top++
	case "shift+up":
		*top = max(0, *top-1)
	default:
		return false
	}
	return true
}

// lines is a card's section being built.
type lines []string

func (l *lines) head(title string) { *l = append(*l, "", sSection.Render(title)) }
func (l *lines) kv(k, v string)    { *l = append(*l, sMuted.Render(fmt.Sprintf("%-11s", k))+v) }
func (l *lines) add(s ...string)   { *l = append(*l, s...) }
func (l *lines) none(what string)  { *l = append(*l, sFaint.Render(what)) }
func (l *lines) more(n, shown int) {
	if n > shown {
		*l = append(*l, sFaint.Render(fmt.Sprintf("  and %d more", n-shown)))
	}
}

// status says the details are coming, or why they aren't there.
func status[T any](in *info[T], inner int) lines {
	switch {
	case in == nil:
		return lines{"", sFaint.Render("More comes once the cursor rests here.")}
	case in.d == nil && in.running:
		return lines{"", sMuted.Render("reading all there is…")}
	case in.d == nil && in.err != nil:
		return lines{"", sBad.Render(truncate("✗ "+in.err.Error(), inner)), sFaint.Render("i tries again")}
	case in.running:
		return lines{"", sFaint.Render("reading it again…")}
	case in.err != nil:
		return lines{"", sBad.Render(truncate("✗ "+in.err.Error(), inner))}
	}
	return nil
}

// messages draws the activity a day, as far as the card is wide.
func (l *lines) messages(m deploy.Messages, inner int) {
	if m.Days == nil {
		l.none("Messages are read from the database: over SSH, not with the admin API alone.")
		return
	}
	l.kv("Messages", sTitle.Render(fmt.Sprint(m.Since(30)))+sMuted.Render(" in 30 days · ")+
		sTitle.Render(fmt.Sprint(m.Since(366)))+sMuted.Render(" in a year"))
	last := sFaint.Render("not in a year")
	if !m.Last.IsZero() {
		last = sTitle.Render(ago(m.Last)) + sFaint.Render("  "+m.Last.Local().Format("2006-01-02 15:04"))
	}
	l.kv("Last one", last)
	n := max(10, min(120, inner-11))
	today, peak := int(time.Now().Unix()/86400), 1
	vals := make([]float64, n)
	for i := range vals {
		c := m.Days[today-n+1+i]
		vals[i], peak = float64(c), max(peak, c)
	}
	for i := range vals {
		vals[i] /= float64(peak)
	}
	l.kv(fmt.Sprintf("%d days", n), sAccent.Render(sparkline(vals, n)))
}

// personTimeline is someone's time here as a line from when they joined
// to now: their sessions last used, uploads, reports against them and
// their last message, each where it fell; a line of dates and a key under.
func personTimeline(from, to time.Time, d *deploy.UserDetails, n int) []string {
	cells := []rune(strings.Repeat("─", n))
	styles := make([]lipgloss.Style, n)
	for i := range styles {
		styles[i] = sFaint
	}
	put := func(at time.Time, r rune, st lipgloss.Style) {
		if at.IsZero() || at.Before(from) || to.Sub(from) <= 0 {
			return
		}
		i := min(n-1, int(float64(n-1)*float64(at.Sub(from))/float64(to.Sub(from))))
		cells[i], styles[i] = r, st
	}
	for _, x := range d.Uploads {
		put(x.At, '▲', sAccent)
	}
	for _, x := range d.Sessions {
		put(x.LastSeen, '●', sGood)
	}
	for _, x := range d.Reported {
		put(x.At, '⚑', sBad)
	}
	put(d.Messages.Last, '✉', sWarn)
	cells[0], styles[0] = '◆', sTitle
	var b strings.Builder
	for i, r := range cells {
		b.WriteString(styles[i].Render(string(r)))
	}
	start, end := from.Local().Format("2006-01-02"), "now"
	dates := start + strings.Repeat(" ", max(1, n-len(start)-len(end))) + end
	return []string{b.String(), sFaint.Render(dates), sFaint.Render("◆ joined  ● a session last used  ▲ an upload  ⚑ reported  ✉ last message")}
}

// auditLines are interzone's changes to it.
func (l *lines) auditLines(es []deploy.AuditEntry) {
	l.head("Changed from interzone")
	if len(es) == 0 {
		l.none("Nothing yet.")
	}
	for _, e := range es[:min(len(es), 10)] {
		what := sTitle.Render(e.What)
		if e.Err != "" {
			what = sBad.Render("✗ " + e.What)
		}
		l.add(sFaint.Render(e.At.Local().Format("2006-01-02 15:04 "))+what, sFaint.Render("  "+cmp.Or(e.Account, "?")+" · "+e.Via))
	}
	l.more(len(es), 10)
}

func (l *lines) reports(title string, rs []deploy.Report, names map[string]string, who func(deploy.Report) string) {
	l.head(fmt.Sprintf("%s · %d", title, len(rs)))
	for _, r := range rs[:min(len(rs), 5)] {
		l.add(sFaint.Render(r.At.Local().Format("2006-01-02 "))+sTitle.Render(roomName(names, r.Room))+sMuted.Render(" · "+who(r)),
			"  "+sMuted.Render(cmp.Or(r.Reason, "no reason given")))
	}
	l.more(len(rs), 5)
}

// userDetails are the card's sections beyond the list.
func (s *usersScreen) userDetails(u *deploy.MatrixUser, inner int) lines {
	if !detailsOK(s.cfg) {
		return nil
	}
	in := s.details[u.ID]
	l := status(in, inner)
	if in == nil || in.d == nil {
		return l
	}
	d := in.d
	l.head("Activity")
	l.messages(d.Messages, inner)
	if !u.Created.IsZero() {
		l.add(personTimeline(u.Created, time.Now(), d, max(10, min(120, inner)))...)
	}

	l.head(fmt.Sprintf("Sessions · %d", len(d.Sessions)))
	if len(d.Sessions) == 0 {
		l.none("None: signed out everywhere.")
	}
	for _, x := range d.Sessions {
		seen := sFaint.Render("never used")
		if !x.LastSeen.IsZero() {
			seen = sMuted.Render(ago(x.LastSeen))
		}
		l.add(sTitle.Render(truncate(cmp.Or(x.Name, x.ID), 28))+"  "+sMuted.Render(x.IP)+"  "+seen,
			"  "+sFaint.Render(x.ID+"  "+x.Agent))
	}
	l.head(fmt.Sprintf("Connected from · %d", len(d.IPs)))
	if len(d.IPs) == 0 {
		l.none("No address on record.")
	}
	for _, x := range d.IPs[:min(len(d.IPs), 15)] {
		l.add(sTitle.Render(fmt.Sprintf("%-16s", x.IP)) + sMuted.Render(ago(x.At)) + "  " + sFaint.Render(x.Agent))
	}
	l.more(len(d.IPs), 15)

	dm := map[string]bool{}
	for _, r := range d.DMs {
		dm[r] = true
	}
	rooms := slices.Clone(d.Rooms)
	slices.SortFunc(rooms, func(a, b string) int {
		return cmp.Or(d.Power[b]-d.Power[a], strings.Compare(strings.ToLower(roomName(in.names, a)), strings.ToLower(roomName(in.names, b))))
	})
	direct := 0
	for _, r := range rooms {
		if dm[r] {
			direct++
		}
	}
	l.head(fmt.Sprintf("Rooms · %d, %d direct", len(rooms), direct))
	for _, r := range rooms[:min(len(rooms), 40)] {
		line := sTitle.Render(truncate(roomName(in.names, r), inner-14))
		switch p := d.Power[r]; {
		case p >= 100:
			line += "  " + tagChip("admin", cPink)
		case p >= 50:
			line += "  " + tagChip("mod", cAmber)
		case p > 0:
			line += sMuted.Render(fmt.Sprintf("  power %d", p))
		}
		if dm[r] {
			line += sFaint.Render("  direct")
		}
		l.add(line)
	}
	l.more(len(rooms), 40)

	l.head("Uploads, newest first")
	if len(d.Uploads) == 0 {
		l.none("None.")
	}
	for _, x := range d.Uploads {
		l.add(sTitle.Render(truncate(cmp.Or(x.Name, "unnamed"), 26)) + "  " + sMuted.Render(humanBytes(x.Bytes)) + "  " +
			sFaint.Render(ago(x.At)+"  "+x.Type))
	}

	l.head("Account")
	if d.FirstRoom != "" {
		first := sTitle.Render(truncate(roomName(in.names, d.FirstRoom), 30))
		if d.InvitedBy != "" {
			first += sMuted.Render(", invited by ") + sTitle.Render(d.InvitedBy)
		}
		l.kv("Came in by", first)
	}
	if len(d.External) > 0 {
		l.kv("Signs in", sTitle.Render(strings.Join(d.External, ", ")))
	}
	var flags []string
	for _, f := range []struct {
		on   bool
		name string
	}{{d.Guest, "guest"}, {d.Erased, "erased"}, {d.Suspended, "suspended"}} {
		if f.on {
			flags = append(flags, tagChip(f.name, cAmber))
		}
	}
	if len(flags) > 0 {
		l.kv("", strings.Join(flags, " "))
	}
	l.kv("Consent", map[bool]string{true: sFaint.Render("none given"), false: sTitle.Render(d.Consent)}[d.Consent == ""])
	l.kv("Rate limit", map[bool]string{true: sFaint.Render("the server's"), false: sWarn.Render(d.RateLimit)}[d.RateLimit == ""])
	if len(d.Pushers) == 0 {
		l.kv("Push", sFaint.Render("none"))
	}
	for i, p := range d.Pushers {
		l.kv(map[bool]string{true: "Push"}[i == 0], sTitle.Render(p))
	}

	l.reports("Their messages reported", d.Reported, in.names, func(r deploy.Report) string { return "by " + r.Reporter })
	l.reports("Reports they made", d.ReportedBy, in.names, func(r deploy.Report) string { return "of " + r.Sender })
	l.auditLines(in.audit)
	return l
}

// roomDetails are the card's sections beyond the list.
func (s *roomsScreen) roomDetails(r deploy.Room, inner int) lines {
	if !detailsOK(s.cfg) {
		return nil
	}
	in := s.details[r.ID]
	l := status(in, inner)
	if in == nil || in.d == nil {
		return l
	}
	d := in.d
	l.head("Settings")
	if d.Topic != "" {
		topic := strings.Split(ansi.Wordwrap(d.Topic, inner, " "), "\n")
		for _, t := range topic[:min(6, len(topic))] {
			l.add(sTitle.Render(t))
		}
	}
	l.kv("Kind", sTitle.Render(map[bool]string{true: "space", false: cmp.Or(d.Type, "room")}[d.Type == "m.space"]))
	said := func(m map[string]string, v string) string { return sTitle.Render(cmp.Or(m[v], v, "?")) }
	l.kv("Who joins", said(map[string]string{"public": "anyone", "invite": "the invited", "knock": "those who ask and are let in",
		"restricted": "members of its spaces", "knock_restricted": "members of its spaces, or who ask", "private": "the invited"}, d.JoinRule))
	l.kv("History", said(map[string]string{"world_readable": "anyone can read it", "shared": "members read all of it",
		"invited": "members read it from their invite", "joined": "members read it from joining"}, d.History))
	l.kv("Guests", said(map[string]string{"can_join": "can join", "forbidden": "can't join", "": "can't join"}, d.Guests))
	l.kv("Version", sTitle.Render(cmp.Or(d.Version, "?")))
	l.kv("Encryption", map[bool]string{true: sFaint.Render("none"), false: sTitle.Render(d.Encryption)}[d.Encryption == ""])
	l.kv("Directory", map[bool]string{true: sTitle.Render("listed"), false: sFaint.Render("not listed")}[d.Directory])

	l.head("Activity")
	l.messages(d.Messages, inner)
	if d.Extremities >= 0 {
		ex := sTitle.Render(fmt.Sprint(d.Extremities)) + sFaint.Render(" forward extremities")
		if d.Extremities > 10 {
			ex = sWarn.Render(fmt.Sprint(d.Extremities)) + sMuted.Render(" forward extremities: many, the room may be slow")
		}
		l.kv("Open ends", ex)
	}

	l.head(fmt.Sprintf("Power · %d above the rest", len(d.Inside.Power)))
	if len(d.Inside.Power) == 0 {
		l.none("Nobody.")
	}
	for _, p := range d.Inside.Power[:min(len(d.Inside.Power), 20)] {
		l.add(sTitle.Render(truncate(p.User, inner-8)) + sMuted.Render(fmt.Sprintf("  %d", p.Level)))
	}
	l.more(len(d.Inside.Power), 20)

	l.head(fmt.Sprintf("Servers · %d", len(d.Inside.Servers)))
	for _, sc := range d.Inside.Servers[:min(len(d.Inside.Servers), 15)] {
		l.add(sTitle.Render(fmt.Sprintf("%-30s", truncate(sc.Name, 30))) + sMuted.Render(fmt.Sprint(sc.Members)))
	}
	l.more(len(d.Inside.Servers), 15)

	l.head(fmt.Sprintf("From here · %d", len(d.Local)))
	if len(d.Local) == 0 {
		l.none("Nobody from this server.")
	}
	for _, m := range d.Local[:min(len(d.Local), 30)] {
		l.add(sTitle.Render(m))
	}
	l.more(len(d.Local), 30)

	l.head("Lately")
	for _, c := range d.Inside.Changes {
		l.add(sFaint.Render(c.At.Local().Format("2006-01-02 15:04 ")) + sTitle.Render(truncate(c.User, inner-28)) + " " + sMuted.Render(cmp.Or(memberVerbs[c.Membership], c.Membership)))
	}

	if len(d.Parents) > 0 || len(d.Children) > 0 {
		l.head("Spaces")
		for i, p := range d.Parents {
			l.kv(map[bool]string{true: "In"}[i == 0], sTitle.Render(roomName(in.names, p)))
		}
		for i, c := range d.Children[:min(len(d.Children), 30)] {
			l.kv(map[bool]string{true: "Holds"}[i == 0], sTitle.Render(roomName(in.names, c)))
		}
		l.more(len(d.Children), 30)
	}
	l.reports("Reports", d.Reports, in.names, func(r deploy.Report) string { return r.Reporter + " of " + r.Sender })
	l.auditLines(in.audit)
	return l
}

var memberVerbs = map[string]string{"join": "joined", "leave": "left", "ban": "banned", "invite": "invited", "knock": "knocked"}
