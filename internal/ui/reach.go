package ui

import (
	"cmp"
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

// ── Manage › Reachability ──────────────────────────────────────────
//
// What the server itself reaches: sites inside Iran and out, what
// installs come from, and Matrix servers, every 5 minutes while the
// screen is open, with the last day of runs kept per server. When the
// world is cut off but Iran isn't, it says so and points at the mirror.

type reachSample struct {
	At time.Time
	OK bool
	Ms int
}

type reachMsg struct {
	server  string
	targets []deploy.ReachTarget
	res     []deploy.ReachResult
	err     error
}

func (reachMsg) owner() string { return "Reach" }

type reachTick struct{ server string }

func (reachTick) owner() string { return "Reach" }

const reachEvery = 5 * time.Minute

type reachScreen struct {
	cfg     *config.Config
	server  string
	targets []deploy.ReachTarget
	last    map[string]deploy.ReachResult
	hist    map[string][]reachSample
	at      time.Time
	busy    bool
	err     error
	open    bool
	top     int
	spin    spinner.Model
}

func newReachScreen() *reachScreen { return &reachScreen{spin: newSpinner()} }

func (s *reachScreen) tool()            {}
func (s *reachScreen) name() string     { return "Reach" }
func (s *reachScreen) title() string    { return "What " + s.cfg.Domain + " reaches" }
func (s *reachScreen) typing() bool     { return false }
func (s *reachScreen) handlesEsc() bool { return false }
func (s *reachScreen) keys() [][2]string {
	return [][2]string{{"↑↓", "scroll"}, {"r", "check again"}}
}

func (s *reachScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.open = c, true
	if srv := config.Active(); srv != s.server {
		s.server, s.last, s.at, s.top = srv, nil, time.Time{}, 0
		s.hist, _, _ = loadCache[map[string][]reachSample]("reach")
	}
	if time.Since(s.at) < reachEvery {
		return s.tick()
	}
	return s.run()
}

func (s *reachScreen) leave(*config.Config) { s.open = false }

func (s *reachScreen) tick() tea.Cmd {
	srv := s.server
	return tea.Tick(reachEvery-time.Since(s.at), func(time.Time) tea.Msg { return reachTick{srv} })
}

// peers are the federated servers worth checking: the three with the
// most users that worked when last listed.
func reachPeers() []string {
	fed, _, _ := loadCache[deploy.Federation]("federation")
	ss := slices.DeleteFunc(slices.Clone(fed.Servers), func(f deploy.FedServer) bool { return !f.Failing.IsZero() })
	slices.SortFunc(ss, func(a, b deploy.FedServer) int { return cmp.Compare(b.Users, a.Users) })
	var out []string
	for _, f := range ss[:min(3, len(ss))] {
		out = append(out, f.Name)
	}
	return out
}

func (s *reachScreen) run() tea.Cmd {
	if s.busy || s.cfg.Target.Mode == "" {
		return nil
	}
	s.busy, s.err = true, nil
	t, srv, targets := s.cfg.Target, s.server, deploy.ReachTargets(reachPeers())
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		res, err := deploy.CheckReach(ctx, t, targets)
		return reachMsg{srv, targets, res, err}
	})
}

func (s *reachScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case reachMsg:
		if m.server != s.server {
			return nil
		}
		s.busy, s.err, s.at = false, m.err, time.Now()
		if m.err == nil {
			s.targets, s.last = m.targets, map[string]deploy.ReachResult{}
			if s.hist == nil {
				s.hist = map[string][]reachSample{}
			}
			for _, r := range m.res {
				s.last[r.Name] = r
				s.hist[r.Name] = append(s.hist[r.Name], reachSample{s.at, r.OK, r.Ms})
			}
			for name, h := range s.hist { // a day's worth
				if h = slices.DeleteFunc(h, func(x reachSample) bool { return s.at.Sub(x.At) > 24*time.Hour }); len(h) == 0 {
					delete(s.hist, name)
				} else {
					s.hist[name] = h
				}
			}
			saveCache("reach", s.hist)
		}
		if s.open {
			return s.tick()
		}
	case reachTick:
		if m.server == s.server && s.open && time.Since(s.at) >= reachEvery-time.Second {
			return s.run()
		}
	case spinner.TickMsg:
		return spinning(s.busy, &s.spin, m)
	case tea.KeyPressMsg:
		switch m.String() {
		case "r":
			return s.run()
		case "up", "k":
			s.top = max(0, s.top-1)
		case "down", "j":
			s.top++
		}
	}
	return nil
}

// verdict says what the results mean, and what to do; "" when all's well.
func reachVerdict(c *config.Config, ts []deploy.ReachTarget, last map[string]deploy.ReachResult) string {
	up, all := map[string]int{}, map[string]int{}
	for _, t := range ts {
		all[t.Group]++
		if last[t.Name].OK {
			up[t.Group]++
		}
	}
	mirror := last["interzone mirror"].OK
	switch {
	case len(last) == 0:
		return ""
	case up[deploy.ReachIran]+up[deploy.ReachWorld]+up[deploy.ReachInstalls]+up[deploy.ReachMatrix] == 0:
		return "Your server reaches nothing: its own connection or its DNS is down."
	case up[deploy.ReachWorld] == 0 && up[deploy.ReachIran] > 0:
		v := "The world outside Iran is cut off from your server, while Iran answers: a national cut, not your server."
		if mirror && !c.Sources.Blackout && !c.Sources.IPFS {
			v += " Installs and updates can still come from the in-country mirrors: Setup › network, Blackout."
		}
		return v
	case !last["Docker Hub"].OK || !last["GitHub"].OK:
		v := "Some of what installs come from is blocked from your server, though the world answers."
		if mirror && !c.Sources.Blackout && !c.Sources.IPFS {
			v += " The in-country mirrors carry it: Setup › network, Blackout."
		}
		return v
	case up[deploy.ReachMatrix] < all[deploy.ReachMatrix]:
		return "Some Matrix servers don't answer your server: d on Federations says why."
	}
	return ""
}

func (s *reachScreen) view(w, h int) string {
	if s.cfg.Target.Mode == "" {
		return sMuted.Render("Set the server in the setup first.")
	}
	var out []string
	switch {
	case s.busy:
		out = append(out, s.spin.View()+sMuted.Render(" checking from the server…"))
	case s.err != nil:
		out = append(out, sBad.Render(truncate("✗ "+s.err.Error(), w)))
	case !s.at.IsZero():
		out = append(out, sMuted.Render("Checked "+ago(s.at)+" from the server; again every 5 minutes while this is open."))
	}
	if v := reachVerdict(s.cfg, s.targets, s.last); v != "" {
		out = append(out, "")
		out = append(out, strings.Split(sWarn.Width(min(w, 100)).Render(v), "\n")...)
	}
	slots := max(12, min(48, w-48))
	group := ""
	for _, t := range s.targets {
		if t.Group != group {
			group = t.Group
			out = append(out, "", sSub.Render(map[string]string{deploy.ReachIran: "Inside Iran", deploy.ReachWorld: "Outside Iran",
				deploy.ReachInstalls: "What installs come from", deploy.ReachMatrix: "Matrix servers"}[group]))
			if group == s.targets[0].Group {
				out[len(out)-1] += sFaint.Render(strings.Repeat(" ", max(1, 46-lipgloss.Width(out[len(out)-1]))) + "last 24 hours") // over the strips
			}
		}
		r, ok := s.last[t.Name]
		dot, info := sFaint.Render("○"), sFaint.Render("–")
		switch {
		case ok && r.OK:
			dot, info = sGood.Render("●"), sMuted.Render(fmt.Sprintf("%d ms", r.Ms))
		case ok:
			dot, info = sBad.Render("●"), sBad.Render(truncate(r.Err, 22))
		}
		out = append(out, truncate(dot+" "+fmt.Sprintf("%-20s", truncate(t.Name, 20))+" "+padTo(info, 22)+" "+reachStrip(s.hist[t.Name], slots, time.Now()), w))
	}
	s.top = min(s.top, max(0, len(out)-h))
	return strings.Join(out[s.top:min(len(out), s.top+h)], "\n")
}

// padTo pads s, which may be styled, to w cells.
func padTo(s string, w int) string {
	return s + strings.Repeat(" ", max(0, w-lipgloss.Width(s)))
}

// reachStrip is the last day in n slots, oldest first: green when every
// check in it worked, red when one didn't, a dot when there were none.
func reachStrip(h []reachSample, n int, now time.Time) string {
	slot := 24 * time.Hour / time.Duration(n)
	state := make([]int, n) // 0 none, 1 up, 2 down
	for _, x := range h {
		i := n - 1 - int(now.Sub(x.At)/slot)
		if i < 0 || i >= n {
			continue
		}
		if !x.OK {
			state[i] = 2
		} else if state[i] == 0 {
			state[i] = 1
		}
	}
	var b strings.Builder
	for _, st := range state {
		b.WriteString([]string{sFaint.Render("·"), sGood.Render("▮"), sBad.Render("▮")}[st])
	}
	return b.String()
}
