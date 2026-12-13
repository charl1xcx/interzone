package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/deploy"
)

// ── Rooms › inside ─────────────────────────────────────────────────
//
// i on a room reads its state: its members grouped by server, who has
// power, and the latest joins and leaves, shown in its card.

type roomInside struct {
	id      string
	running bool
	in      *deploy.RoomInside
	err     error
}

type roomInsideMsg struct {
	id, token string
	in        *deploy.RoomInside
	err       error
}

func (roomInsideMsg) owner() string { return "Rooms" }

func (s *roomsScreen) readInside(id string) tea.Cmd {
	s.inside = roomInside{id: id, running: true}
	cfg, login := *s.cfg.Clone(), s.login()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		in, err := deploy.ReadRoomInside(ctx, &cfg, &login, id)
		return roomInsideMsg{id, login.Token, in, err}
	})
}

var memberVerbs = map[string]string{"join": "joined", "leave": "left", "ban": "banned", "invite": "invited", "knock": "knocked"}

// view is what's inside, w wide.
func (r roomInside) view(w int, spin string) []string {
	lines := []string{"", sSub.Render("Inside")}
	switch {
	case r.running:
		return append(lines, spin+sMuted.Render(" reading the room's state…"))
	case r.err != nil:
		return append(lines, sBad.Render(truncate("✗ "+r.err.Error(), w)))
	}
	kv := func(k, v string) { lines = append(lines, truncate(sMuted.Render(fmt.Sprintf("%-11s", k))+v, w)) }
	var servers []string
	for _, sc := range r.in.Servers[:min(len(r.in.Servers), 6)] {
		servers = append(servers, sTitle.Render(sc.Name)+" "+sMuted.Render(fmt.Sprint(sc.Members)))
	}
	if more := len(r.in.Servers) - 6; more > 0 {
		servers = append(servers, sFaint.Render(fmt.Sprintf("+%d more", more)))
	}
	kv("Servers", strings.Join(servers, sFaint.Render(" · ")))
	if len(r.in.Power) == 0 {
		kv("Power", sFaint.Render("nobody above the rest"))
	}
	for i, p := range r.in.Power[:min(len(r.in.Power), 4)] {
		kv(map[bool]string{true: "Power"}[i == 0], sTitle.Render(p.User)+sMuted.Render(fmt.Sprintf(" %d", p.Level)))
	}
	for i, c := range r.in.Changes[:min(len(r.in.Changes), 5)] {
		verb := memberVerbs[c.Membership]
		if verb == "" {
			verb = c.Membership
		}
		kv(map[bool]string{true: "Lately"}[i == 0], sFaint.Render(c.At.Local().Format("01-02 15:04"))+" "+c.User+" "+sMuted.Render(verb))
	}
	return lines
}
