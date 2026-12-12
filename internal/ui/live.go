package ui

import (
	"context"
	"net/netip"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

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
}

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
	domain := c.Domain
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		r, err := deploy.ReadTraffic(ctx, t, cursor, ips)
		var self []netip.Addr
		if findSelf && err == nil {
			self = deploy.SelfAddrs(ctx, t, "matrix."+domain)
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
	}
	return nil, false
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

// rpm is requests a minute by whose they are.
func (l *live) rpm(key func(deploy.Hit) []string) map[string]float64 {
	out := map[string]float64{}
	for _, h := range l.hits {
		ks := key(h)
		for _, k := range ks {
			out[k] += 1 / float64(len(ks)) // an address several people share is split between them
		}
	}
	return out
}

// rpmRate turns requests a minute into the map's rates, which are bytes a
// second: 1 a minute is the smallest comet, 1000 the biggest.
func rpmRate(rpm float64) float64 { return rpm * 1e3 }
