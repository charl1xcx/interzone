package ui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ── Shift-click marks a range ──────────────────────────────────────
//
// On a list that marks with space (Users, Rooms, Reports), a click with
// shift (or ctrl, where the terminal keeps shift for selecting text)
// marks every row from the cursor to the one clicked.

type ranger interface{ markTo(to int) }

func (s *usersScreen) markTo(to int) {
	rows := s.rows()
	if s.picked == nil {
		s.picked = map[string]bool{}
	}
	for i := min(s.cursor, to); i <= max(s.cursor, to) && i < len(rows); i++ {
		if r := rows[i]; r.u != nil && r.u.Person() {
			s.picked[r.u.ID] = true
		}
	}
	s.cursor = to
}

func (s *roomsScreen) markTo(to int) {
	if s.picked == nil {
		s.picked = map[string]bool{}
	}
	for i := min(s.cursor, to); i <= max(s.cursor, to) && i < len(s.list); i++ {
		s.picked[s.list[i].ID] = true
	}
	s.cursor = to
}

func (s *reportsScreen) markTo(to int) {
	if s.picked == nil {
		s.picked = map[int64]bool{}
	}
	for i := min(s.cursor, to); i <= max(s.cursor, to) && i < len(s.reports); i++ {
		s.picked[s.reports[i].ID] = true
	}
	s.cursor = to
}

// rangeClick takes a shift- or ctrl-click on a row of a list that marks.
func (a *App) rangeClick(ids []string, m tea.Mouse) bool {
	r, ok := a.cur().(ranger)
	if !ok || m.Mod&(tea.ModShift|tea.ModCtrl) == 0 {
		return false
	}
	n, ok := strings.CutPrefix(firstWith(ids, "row:"), "row:")
	if !ok {
		return false
	}
	i, err := strconv.Atoi(n)
	if err != nil {
		return false
	}
	r.markTo(i)
	return true
}
