package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Manage › Seen from outside ─────────────────────────────────────
//
// The server as the internet sees it, from this computer and without SSH:
// DNS, ports, federation, what apps find, and how long each hostname's
// certificate has left. Review runs the same checks before a deploy; this
// is for any time after, as often as wanted. r runs them again, v shows
// the passed ones too.

type outsideMsg struct {
	gen      int
	findings []deploy.Finding
	next     string
	ch       chan outsideMsg
}

func (outsideMsg) owner() string { return "Outside" }

func waitOutside(ch chan outsideMsg) tea.Cmd {
	return func() tea.Msg {
		m, ok := <-ch
		if !ok {
			return nil
		}
		m.ch = ch
		return m
	}
}

type outsideScreen struct {
	cfg      *config.Config
	server   string // whose checks these are
	checks   []deploy.Finding
	stage    string // running now; "" when done
	since    time.Time
	at       time.Time // when the last run finished
	verbose  bool
	top      int
	gen      int
	stop     context.CancelFunc
	spin     spinner.Model
	checking bool
}

func newOutsideScreen() *outsideScreen { return &outsideScreen{spin: newSpinner()} }

func (s *outsideScreen) tool()                {}
func (s *outsideScreen) name() string         { return "Outside" }
func (s *outsideScreen) title() string        { return s.cfg.Domain + " seen from outside" }
func (s *outsideScreen) typing() bool         { return false }
func (s *outsideScreen) handlesEsc() bool     { return false }
func (s *outsideScreen) leave(*config.Config) {} // a run carries on, to be read on coming back

func (s *outsideScreen) keys() [][2]string {
	return [][2]string{{"↑↓", "scroll"}, {"r", "check again"}, {"v", map[bool]string{true: "problems only", false: "all checks"}[s.verbose]}}
}

func (s *outsideScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	if srv := config.Active(); srv != s.server && !s.checking {
		s.server, s.checks, s.at = srv, nil, time.Time{}
		if f, at, ok := loadCache[[]deploy.Finding]("outside"); ok {
			s.checks, s.at = f, at // shown while they're checked again
		}
	}
	if s.checking || !s.at.IsZero() && time.Since(s.at) < 5*time.Minute {
		return nil // fresh enough: r runs them again
	}
	return s.run()
}

func (s *outsideScreen) run() tea.Cmd {
	if s.checking || s.cfg.Domain == "" {
		return nil
	}
	s.checking, s.top = true, 0 // the last checks stay until the first new ones come
	s.gen++
	cfg, gen := *s.cfg.Clone(), s.gen
	ctx, stop := context.WithTimeout(context.Background(), 60*time.Second)
	s.stop = stop
	s.stage, s.since = "DNS", time.Now()
	ch := make(chan outsideMsg, 16)
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		go func() {
			defer close(ch)
			deploy.OutsideChecks(ctx, &cfg, func(sofar []deploy.Finding, next string) {
				ch <- outsideMsg{gen: gen, findings: sofar, next: next}
			})
		}()
		return waitOutside(ch)()
	})
}

func (s *outsideScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case outsideMsg:
		if m.gen != s.gen {
			return nil
		}
		if m.next != s.stage {
			s.stage, s.since = m.next, time.Now()
		}
		if m.findings != nil || m.next == "" {
			s.checks = m.findings
		}
		if m.next == "" {
			s.checking, s.at = false, time.Now()
			saveCache("outside", s.checks)
			s.stop()
			return nil
		}
		return waitOutside(m.ch)
	case spinner.TickMsg:
		return spinning(s.checking, &s.spin, m)
	case tea.KeyPressMsg:
		switch m.String() {
		case "r":
			return s.run()
		case "v":
			s.verbose = !s.verbose
		case "up", "k":
			s.top = max(0, s.top-1)
		case "down", "j":
			s.top++
		}
	}
	return nil
}

func (s *outsideScreen) view(w, h int) string {
	if s.cfg.Domain == "" {
		return sMuted.Render("Set the domain in the setup first.")
	}
	var head string
	switch {
	case s.checking:
		head = s.spin.View() + sMuted.Render(fmt.Sprintf(" checking %s… %ds", s.stage, int(time.Since(s.since).Seconds())))
	case len(s.checks) == 0:
		head = sMuted.Render("Nothing to check: is the server installed?")
	default:
		bad, warn := 0, 0
		for _, f := range s.checks {
			bad += map[bool]int{true: 1}[f.Level == deploy.Fail]
			warn += map[bool]int{true: 1}[f.Level == deploy.Warn]
		}
		head = sGood.Render("✓ Everything the internet needs works")
		switch {
		case bad > 0:
			head = sBad.Render(fmt.Sprintf("✗ %s, %s", plural(bad, "problem"), plural(warn, "warning")))
		case warn > 0:
			head = sWarn.Render("! " + plural(warn, "warning"))
		}
		head += sFaint.Render("  checked " + ago(s.at) + " from this computer")
	}
	lines := append([]string{head, ""}, findingsLines(s.cfg, s.checks, s.verbose, w)...)
	return scrolled(strings.Join(lines, "\n"), &s.top, h)
}
