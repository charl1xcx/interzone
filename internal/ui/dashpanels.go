package ui

import (
	"image/color"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ── Dashboard panels ───────────────────────────────────────────────
//
// The Dashboard's cards are panels: tab moves the focus between them,
// enter (or a click on the focused one) zooms it to fill the screen
// with what goes with it, and esc shows them all again.

const (
	pCPU = iota
	pMem
	pDisk
	pCtr
	pSystem
	pTop
	pHistory
	pCerts
	pContainers
)

// border is a panel's border: lit when it's focused.
func (s *dashboardScreen) border(id int, calm color.Color) color.Color {
	if id == s.focus && !s.zoom {
		return cPurple
	}
	return calm
}

// marked makes a panel's card clickable.
func (s *dashboardScreen) marked(id int, f func(w, h int) string) func(w, h int) string {
	return func(w, h int) string { return markLines("panel:"+strconv.Itoa(id), f(w, h)) }
}

func (s *dashboardScreen) panelKey(k string) {
	order := s.drawn
	if len(order) == 0 {
		return
	}
	i := max(0, slices.Index(order, s.focus))
	switch k {
	case "tab", "right", "l":
		s.focus = order[(i+1)%len(order)]
	case "shift+tab", "left", "h":
		s.focus = order[(i+len(order)-1)%len(order)]
	case "enter", "z":
		s.zoom = !s.zoom
	case "esc":
		s.zoom = false
	default:
		return
	}
	s.follow = true
	if s.zoom {
		s.scroll = 0
	}
}

func (s *dashboardScreen) handlesEsc() bool { return s.zoom }

func (s *dashboardScreen) click(id string) (tea.Cmd, bool) {
	n, ok := strings.CutPrefix(id, "panel:")
	if !ok || s.zoom {
		return nil, false
	}
	p, _ := strconv.Atoi(n)
	if p == s.focus {
		s.zoom, s.scroll = true, 0
	}
	s.focus = p
	return nil, true
}

// zoomView is the focused panel across the screen, with what goes with it.
func (s *dashboardScreen) zoomView(w int) []string {
	tiles := s.tiles()
	history := func() []string {
		if len(s.st.History) >= 2 {
			return []string{s.historyCard(w)}
		}
		return nil
	}
	head := []string{sAccent.Render(map[int]string{pCPU: "CPU", pMem: "Memory", pDisk: "Disk", pCtr: "Containers", pSystem: "System",
		pTop: "Heaviest containers", pHistory: "History", pCerts: "Certificates", pContainers: "Containers"}[s.focus]) +
		sFaint.Render("  ·  tab next  ·  esc all panels")}
	switch s.focus {
	case pCPU:
		return append(append(head, tiles[0](w, 0), s.topCard(w, 0)), history()...)
	case pMem:
		return append(append(head, tiles[1](w, 0), s.systemCard(w, 0)), history()...)
	case pDisk:
		return append(head, tiles[2](w, 0), s.systemCard(w, 0))
	case pCtr, pContainers:
		return append(head, tiles[3](w, 0), s.containerCard(w, true))
	case pSystem:
		return append(head, s.systemCard(w, 0))
	case pTop:
		return append(head, s.topCard(w, 0))
	case pHistory:
		return append(head, history()...)
	case pCerts:
		return append(head, s.certCard(w))
	}
	return head
}
