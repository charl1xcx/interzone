package ui

import (
	"context"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Server switcher ────────────────────────────────────────────────
//
// alt+s, from anywhere: the go-to box with the servers only, each with a
// dot for whether it answers; enter or 1…9 switches. Each server comes
// back on the screen and tabs it was left on.

type serverHealthMsg struct {
	name string
	h    deploy.Health
}

func (a *App) openSwitcher() tea.Cmd {
	a.openGoto()
	a.gotoServers, a.gotoFind = true, nil
	a.gotoIn.Placeholder = "a server"
	return checkOthers()
}

// checkOthers checks whether the other servers answer, for alt+s and the
// header's strip of their dots.
func checkOthers() tea.Cmd {
	if os.Getenv("INTERZONE_HEALTH") == "off" {
		return nil
	}
	var cmds []tea.Cmd
	for _, p := range config.Profiles() {
		if p.Name == config.Active() {
			continue // the header's dot has it
		}
		c, err := config.LoadFile(config.ProfilePath(p.Name))
		if err != nil || !c.Installed() && !c.APIOnly {
			continue
		}
		host := c.ClientHost()
		if u, err := url.Parse(c.APIBase); c.APIOnly && err == nil && u.Host != "" {
			host = u.Host
		}
		name := p.Name
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			return serverHealthMsg{name, deploy.CheckHealth(ctx, host)}
		})
	}
	return tea.Batch(cmds...)
}

// otherDots is the header's strip: a dot for each other server checked,
// green while it answers, red when it doesn't.
func (a *App) otherDots() string {
	var b strings.Builder
	for _, p := range config.Profiles() {
		switch h := a.serverHealth[p.Name]; {
		case p.Name == config.Active() || h == nil:
		case h.Up:
			b.WriteString(sGood.Render("•"))
		default:
			b.WriteString(sBad.Render("•"))
		}
	}
	return b.String()
}

// serverEntries are the go-to box's rows while it switches servers.
func (a *App) serverEntries() []gotoEntry {
	var es []gotoEntry
	for i, p := range config.Profiles() {
		label := p.Name
		if p.Domain != "" && p.Domain != p.Name {
			label += "  " + p.Domain
		}
		h := a.serverHealth[p.Name]
		if p.Name == config.Active() {
			label, h = label+"  (this one)", a.health
		}
		dot := sFaint.Render("○")
		switch {
		case h != nil && h.Up:
			dot = sGood.Render("●")
		case h != nil:
			dot = sBad.Render("●")
		}
		if i < 9 {
			dot = sFaint.Render(strconv.Itoa(i+1)) + " " + dot
		}
		es = append(es, gotoEntry{label: label, dot: dot, id: "side:server:" + p.Name})
	}
	return es
}

// noteServerPlace keeps where the server being left was, and restores
// where the one switched to was; it says the screen to open, or "".
func (a *App) noteServerPlace(from, to string, c *config.Config) string {
	if a.lastScreen == nil {
		a.lastScreen, a.serverTabs = map[string]string{}, map[string][]string{}
	}
	a.lastScreen[from], a.serverTabs[from] = a.cur().name(), a.tabs
	a.tabs = slices.DeleteFunc(slices.Clone(a.serverTabs[to]), func(s string) bool { return manageHidden(c, s) })
	last := a.lastScreen[to]
	if _, seen := a.lastScreen[to]; !seen { // not this run: as it was left before
		if p, ok := a.placeFor(to, c); ok {
			last, a.tabs = p.Screen, p.Tabs
		}
	}
	if last == "" || last == "Servers" || !c.Installed() && !c.APIOnly || manageHidden(c, last) || !a.isTool(a.index(last)) && last != "Manage" {
		return ""
	}
	return last
}
