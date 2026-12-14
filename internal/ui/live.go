package ui

import (
	"context"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Live traffic for the maps ──────────────────────────────────────
//
// Federations and Live read the homeserver's requests every few seconds
// (deploy.ReadTraffic) and keep the last minute's, for rates per user or
// server. The maps move with the App's animation frames.

const (
	liveEvery  = 5 * time.Second
	liveWindow = time.Minute
	liveIPs    = time.Minute // how often whose each address is gets read again
)

type liveMsg struct {
	to, server string
	read       *deploy.TrafficRead
	self       []netip.Addr
	err        error
}

func (m liveMsg) owner() string { return m.to }

type liveTickMsg struct {
	to string
	n  int
}

func (m liveTickMsg) owner() string { return m.to }

type live struct {
	to      string // the screen's name, for its messages
	server  string
	visible bool
	polling bool
	ticks   int

	cursor  string
	hits    []deploy.Hit
	exact   bool
	seenIPs []deploy.UserIP
	ipUsers map[netip.Addr][]string // whose each address has been
	ipsAt   time.Time
	self    []netip.Addr
	err     error
	read    bool // a reading has come

	ripples []ripple
	seen    map[string]bool // who had traffic in the window: newcomers ripple

	// Requests a minute for the last hour, by the minute (Unix minutes),
	// all together and by whose they are, for the charts.
	allMin map[int64]float64
	perMin map[int64]map[string]float64

	replay *replay // the last day instead of the last minute, when on
}

// replay steps through the last day's requests, a bucket at a time.
type replay struct {
	loading bool
	err     error
	hits    []deploy.Hit // added up per bucket, oldest first
	exact   bool
	from    time.Time // the first bucket's start
	at      int       // the bucket shown
	totals  []float64 // requests per bucket, for the timeline
	playing bool
	ticks   int
}

type replayMsg struct {
	to, server string
	read       *deploy.TrafficRead
	err        error
}

func (m replayMsg) owner() string { return m.to }

type replayTickMsg struct {
	to string
	n  int
}

func (m replayTickMsg) owner() string { return m.to }

const replayStep = 400 * time.Millisecond // a bucket a step when playing: the day in a minute

// phase is seconds into the maps' animation.
func livePhase() float64 { return float64(animFrame) * animEvery.Seconds() }

// open starts reading c's server, afresh if it's another one.
func (l *live) open(c *config.Config, server string) tea.Cmd {
	if l.server != server {
		*l = live{to: l.to, server: server}
	}
	l.visible = true
	return l.poll(c)
}

func (l *live) close() { l.visible = false }

func (l *live) poll(c *config.Config) tea.Cmd {
	if l.polling || !l.visible || c.Homeserver != "synapse" {
		return nil
	}
	l.polling = true
	t, to, server, cursor := c.Target, l.to, l.server, l.cursor
	ips := time.Since(l.ipsAt) > liveIPs
	findSelf := len(l.self) == 0
	host := c.ClientHost()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r, err := deploy.ReadTraffic(ctx, t, cursor, ips)
		var self []netip.Addr
		if findSelf && err == nil {
			self = deploy.SelfAddrs(ctx, t, host)
		}
		return liveMsg{to, server, r, self, err}
	}
}

func (l *live) tick() tea.Cmd {
	l.ticks++
	n, to := l.ticks, l.to
	return tea.Tick(liveEvery, func(time.Time) tea.Msg { return liveTickMsg{to, n} })
}

// update takes the live messages; key says whose a hit is (users or
// servers), for the newcomers' ripples.
func (l *live) update(c *config.Config, msg tea.Msg, key func(deploy.Hit) []string) (tea.Cmd, bool) {
	switch m := msg.(type) {
	case liveMsg:
		if m.server != l.server {
			return nil, true
		}
		l.polling, l.err = false, m.err
		if m.err == nil {
			l.add(m.read, time.Now(), key)
			if len(m.self) > 0 {
				l.self = m.self
			}
		}
		if !l.visible {
			return nil, true
		}
		return l.tick(), true
	case liveTickMsg:
		if m.n == l.ticks && l.visible {
			return l.poll(c), true
		}
		return nil, true
	case replayMsg:
		if p := l.replay; p != nil && m.server == l.server {
			p.loading, p.err = false, m.err
			if m.err == nil {
				p.load(m.read)
			}
		}
		return nil, true
	case replayTickMsg:
		p := l.replay
		if p == nil || !p.playing || m.n != p.ticks || !l.visible {
			return nil, true
		}
		if p.at >= len(p.totals)-1 {
			p.playing = false
			return nil, true
		}
		p.at++
		return p.tick(l.to), true
	}
	return nil, false
}

func (p *replay) load(r *deploy.TrafficRead) {
	p.hits, p.exact = r.Hits, r.Exact
	now := time.Now().Truncate(deploy.ReplayBucket)
	p.from = now.Add(-24 * time.Hour)
	p.totals = make([]float64, 24*time.Hour/deploy.ReplayBucket+1)
	for _, h := range r.Hits {
		if i := int(h.At.Sub(p.from) / deploy.ReplayBucket); i >= 0 && i < len(p.totals) {
			p.totals[i] += float64(max(1, h.N))
		}
	}
	p.at = len(p.totals) - 1
	for p.at > 0 && p.totals[p.at] == 0 { // start at the last bucket with traffic
		p.at--
	}
}

func (p *replay) tick(to string) tea.Cmd {
	p.ticks++
	n := p.ticks
	return tea.Tick(replayStep, func(time.Time) tea.Msg { return replayTickMsg{to, n} })
}

// replayKey takes p (start or leave the replay) and, while replaying,
// [ and ] to step, space to play and esc to go back to live.
func (l *live) replayKey(c *config.Config, key string) (tea.Cmd, bool) {
	p := l.replay
	if p == nil {
		if key != "p" || c.Homeserver != "synapse" {
			return nil, false
		}
		l.replay = &replay{loading: true}
		t, to, server := c.Target, l.to, l.server
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
			defer cancel()
			r, err := deploy.ReadTrafficHistory(ctx, t)
			return replayMsg{to, server, r, err}
		}, true
	}
	switch key {
	case "p", "esc":
		l.replay = nil
	case "[", "left":
		p.at, p.playing = max(0, p.at-1), false
	case "]", "right":
		p.at, p.playing = min(len(p.totals)-1, p.at+1), false
	case " ", "space":
		if p.loading || len(p.totals) == 0 {
			return nil, true
		}
		p.playing = !p.playing
		if p.playing {
			if p.at >= len(p.totals)-1 {
				p.at = 0
			}
			return p.tick(l.to), true
		}
	default:
		return nil, false
	}
	return nil, true
}

// shown is the requests the maps show, and how many minutes they span:
// the last minute's, or the replay's bucket.
func (l *live) shown() ([]deploy.Hit, float64) {
	p := l.replay
	if p == nil {
		return l.hits, liveWindow.Minutes()
	}
	if p.loading || p.err != nil {
		return nil, 1
	}
	from := p.from.Add(time.Duration(p.at) * deploy.ReplayBucket)
	i, _ := slices.BinarySearchFunc(p.hits, from, func(h deploy.Hit, t time.Time) int { return h.At.Compare(t) })
	j, _ := slices.BinarySearchFunc(p.hits, from.Add(deploy.ReplayBucket), func(h deploy.Hit, t time.Time) int { return h.At.Compare(t) })
	return p.hits[i:j], deploy.ReplayBucket.Minutes()
}

// ripplesNow are the newcomers' ripples, which a replay hasn't.
func (l *live) ripplesNow() []ripple {
	if l.replay != nil {
		return nil
	}
	return l.ripples
}

// around puts the replay's timeline above a screen's view, when on.
func (l *live) around(w, h int, view func(w, h int) string) string {
	if l.replay == nil {
		return view(w, h)
	}
	return strings.Join(l.timeline(w), "\n") + "\n\n" + view(w, h-3)
}

// replayKeys are the keys while replaying, or the one to start it.
func (l *live) replayKeys() [][2]string {
	if l.replay == nil {
		return [][2]string{{"p", "replay the day"}}
	}
	return [][2]string{{"[ ]", "step"}, {"space", "play"}, {"esc", "back to live"}}
}

// timeline is the replay's two lines: which ten minutes, and the day's
// requests with them marked.
func (l *live) timeline(w int) []string {
	p := l.replay
	keys := sMuted.Render("  ") + keyChip("[") + keyChip("]") + sMuted.Render(" step  ") + keyChip("space") + sMuted.Render(map[bool]string{true: " pause  ", false: " play  "}[p.playing]) + keyChip("esc") + sMuted.Render(" live")
	switch {
	case p.loading:
		return []string{sAccent.Render("⏮ replay ") + sMuted.Render("reading the last day's requests on the server…"), ""}
	case p.err != nil:
		return []string{sBad.Render("✗ replay: "+p.err.Error()) + keys, ""}
	}
	from := p.from.Add(time.Duration(p.at) * deploy.ReplayBucket)
	n := p.totals[p.at]
	head := sAccent.Render("⏮ replay ") + sTitle.Render(from.Local().Format("Mon 15:04")+"–"+from.Add(deploy.ReplayBucket).Local().Format("15:04")) +
		sMuted.Render(fmt.Sprintf("  %.0f a minute", n/deploy.ReplayBucket.Minutes())) + keys
	top := slices.Max(p.totals)
	vals := make([]float64, len(p.totals))
	for i, v := range p.totals {
		if top > 0 {
			vals[i] = v / top
		}
	}
	cols := min(w, len(vals))
	spark := []rune(sparkline(vals, cols))
	c := p.at * len(spark) / len(vals)
	var line strings.Builder // each column a click away: the film's scrubber
	for i, r := range spark {
		st := sFaint
		switch {
		case i == c:
			st = sAccent
		case i < c:
			st = sMuted // what's been shown
		}
		line.WriteString(mark(fmt.Sprintf("rp:%d", i*len(vals)/len(spark)), st.Render(string(r))))
	}
	return []string{truncate(head, w), line.String()}
}

// replayClick moves the replay to the bucket a click on its timeline
// points at, pausing it.
func (l *live) replayClick(id string) bool {
	n, ok := strings.CutPrefix(id, "rp:")
	if !ok || l.replay == nil || len(l.replay.totals) == 0 {
		return false
	}
	i, _ := strconv.Atoi(n)
	l.replay.at, l.replay.playing = clampInt(i, 0, len(l.replay.totals)-1), false
	return true
}

// clock is the replay's time, for the map's corner; "" when live.
func (l *live) clock() string {
	p := l.replay
	if p == nil || p.loading || p.err != nil || len(p.totals) == 0 {
		return ""
	}
	return "◷ " + p.from.Add(time.Duration(p.at)*deploy.ReplayBucket).Local().Format("Mon 15:04")
}

func (l *live) add(r *deploy.TrafficRead, now time.Time, key func(deploy.Hit) []string) {
	if r.Cursor != "" {
		l.cursor = r.Cursor
	}
	if r.Seen != nil {
		l.seenIPs, l.ipUsers, l.ipsAt = r.Seen, map[netip.Addr][]string{}, now
		for _, u := range r.Seen {
			l.ipUsers[u.IP] = append(l.ipUsers[u.IP], u.User)
		}
	}
	l.exact, l.read = r.Exact, true
	l.keep(r.Hits, now, key)
	l.hits = append(slices.DeleteFunc(l.hits, func(h deploy.Hit) bool { return now.Sub(h.At) > liveWindow }), r.Hits...)
	phase := livePhase()
	seen := map[string]bool{}
	for _, h := range l.hits {
		for _, k := range key(h) {
			if !seen[k] && l.seen != nil && !l.seen[k] && h.IP.IsValid() {
				l.ripples = append(l.ripples, ripple{addr: h.IP, start: phase, join: true})
			}
			seen[k] = true
		}
	}
	l.seen = seen
	l.ripples = slices.DeleteFunc(l.ripples, func(r ripple) bool { return phase-r.start > rippleSecs })
}

// keep adds hits to the minutes they came in, and forgets those past
// historyMins.
func (l *live) keep(hits []deploy.Hit, now time.Time, key func(deploy.Hit) []string) {
	if l.allMin == nil {
		l.allMin, l.perMin = map[int64]float64{}, map[int64]map[string]float64{}
	}
	for _, h := range hits {
		m, n := h.At.Unix()/60, float64(max(1, h.N))
		ks := key(h)
		if len(ks) > 0 { // only what the screen counts: other servers', or people's
			l.allMin[m] += n
		}
		for _, k := range ks {
			if l.perMin[m] == nil {
				l.perMin[m] = map[string]float64{}
			}
			l.perMin[m][k] += n / float64(len(ks))
		}
	}
	old := now.Unix()/60 - historyMins
	maps.DeleteFunc(l.allMin, func(m int64, _ float64) bool { return m <= old })
	maps.DeleteFunc(l.perMin, func(m int64, _ map[string]float64) bool { return m <= old })
}

const historyMins = 60

// series is the last mins minutes' requests, oldest first: everyone's
// with who "", else that one's. The minute going on is left out, being
// partial.
func (l *live) series(who string, mins int, now time.Time) []float64 {
	out := make([]float64, mins)
	last := now.Unix()/60 - 1
	for i := range out {
		m := last - int64(mins-1-i)
		if who == "" {
			out[i] = l.allMin[m]
		} else {
			out[i] = l.perMin[m][who]
		}
	}
	return out
}

// trend is a series as a sparkline w wide, scaled to its own largest.
func trend(vals []float64, w int) string {
	top := slices.Max(append([]float64{0}, vals...))
	scaled := make([]float64, len(vals))
	for i, v := range vals {
		if top > 0 {
			scaled[i] = v / top
		}
	}
	if top == 0 {
		return sFaint.Render(strings.Repeat("▁", min(w, len(vals))))
	}
	return sGood.Render(sparkline(scaled, w))
}

// rpm is requests a minute by whose they are.
func (l *live) rpm(key func(deploy.Hit) []string) map[string]float64 {
	out := map[string]float64{}
	hits, mins := l.shown()
	for _, h := range hits {
		ks := key(h)
		for _, k := range ks {
			out[k] += float64(max(1, h.N)) / mins / float64(len(ks)) // an address several people share is split between them
		}
	}
	return out
}

// rpmRate turns requests a minute into the map's rates, which are bytes a
// second: 1 a minute is the smallest comet, 1000 the biggest.
func rpmRate(rpm float64) float64 { return rpm * 1e3 }
