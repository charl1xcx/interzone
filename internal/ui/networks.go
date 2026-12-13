package ui

import (
	"cmp"
	"fmt"
	"slices"
	"time"
)

// ── Networks ───────────────────────────────────────────────────────
//
// Live map's people grouped by their network (TCI, MCI, Irancell…): how
// many of each were active, minute by minute, and whether one went quiet
// all at once while the others carried on, which is that network's
// trouble, not the server's.

type network struct {
	name   string
	active []float64 // people active each minute, oldest first
	people int       // seen on it in the window
	out    bool      // went quiet while others didn't
	quiet  time.Time // the minute it went quiet
}

const (
	netMins   = 30 // the strip's minutes
	netBefore = 3  // people it needs before, to call a silence an outage
	netQuiet  = 3  // minutes of silence that make one
)

// networks are the Iranian networks people use, the most people first.
// Who's abroad or on a local network isn't on one.
func networks(users []liveUser, l *live, now time.Time) []network {
	by := map[string][]string{}
	for _, u := range users {
		if _, isp := peerWhere(u.ip); isp != "" && isp != "abroad" {
			by[isp] = append(by[isp], u.id)
		}
	}
	var out []network
	recentOthers := map[string]bool{} // networks with anyone active in the last netQuiet minutes
	for name, ids := range by {
		n := network{name: name, active: make([]float64, netMins)}
		seen := map[string]bool{}
		for _, id := range ids {
			for i, v := range l.series(id, netMins, now) {
				if v > 0 {
					n.active[i]++
					seen[id] = true
				}
			}
		}
		n.people = len(seen)
		if n.people == 0 {
			continue
		}
		if sum(n.active[netMins-netQuiet:]) > 0 {
			recentOthers[name] = true
		}
		out = append(out, n)
	}
	for i := range out {
		n := &out[i]
		before := 0.0
		for _, v := range n.active[netMins-15 : netMins-5] {
			before = max(before, v)
		}
		othersOn := len(recentOthers) > 0 && !(len(recentOthers) == 1 && recentOthers[n.name])
		if before >= netBefore && sum(n.active[netMins-netQuiet:]) == 0 && othersOn {
			n.out = true
			for j := netMins - 1; j >= 0; j-- {
				if n.active[j] > 0 {
					n.quiet = now.Truncate(time.Minute).Add(-time.Duration(netMins-j-1) * time.Minute)
					break
				}
			}
		}
	}
	slices.SortFunc(out, func(a, b network) int { return cmp.Or(cmp.Compare(b.people, a.people), cmp.Compare(a.name, b.name)) })
	return out
}

// networkRows are the strip, w wide, at most n networks, an outage's
// warning first.
func networkRows(nets []network, w, n int) []string {
	if len(nets) == 0 {
		return nil
	}
	var out []string
	for _, nt := range nets {
		if nt.out {
			out = append(out, sBad.Render(truncate(fmt.Sprintf("! %s's people all went quiet at %s while others carry on: likely %s's trouble, not your server's",
				nt.name, nt.quiet.Format("15:04"), nt.name), w)))
		}
	}
	out = append(out, sSub.Render("networks")+sFaint.Render(fmt.Sprintf("  people active a minute, last %d", netMins)))
	top := 1.0
	for _, nt := range nets {
		top = max(top, slices.Max(nt.active))
	}
	for _, nt := range nets[:min(len(nets), n)] {
		scaled := make([]float64, len(nt.active))
		for i, v := range nt.active {
			scaled[i] = 0.7 * v / top // the busiest network's peak, with a gap above for the next row
		}
		line := sparkline(scaled, min(netMins, max(8, w-26)))
		dot := sGood.Render("●")
		if nt.out {
			line, dot = sBad.Render(line), sBad.Render("●")
		} else {
			line = sGood.Render(line)
		}
		now := nt.active[len(nt.active)-1]
		out = append(out, dot+" "+fmt.Sprintf("%-12s", truncate(nt.name, 12))+" "+line+" "+sMuted.Render(fmt.Sprintf("%.0f now", now)))
	}
	for i := range out {
		out[i] = truncate(out[i], w)
	}
	return append(out, "")
}
