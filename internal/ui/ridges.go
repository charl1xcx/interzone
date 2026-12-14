package ui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"interzone/internal/deploy"
)

// ── Ridges ─────────────────────────────────────────────────────────
//
// Trends draws the busiest rooms' last 14 days as ridges, one behind
// another as a mountain range: each a filled outline over its own
// baseline, rising past the one behind it and hiding it there. They share
// one scale, so a tall ridge is a room that talked more.

const (
	ridgeDays = 14
	ridgeRows = 2 // a room's band, in cells; its ridge rises up to twice that
)

func ridges(rooms []deploy.RoomDays, w int, now time.Time) []string {
	if len(rooms) == 0 || w < 40 {
		return nil
	}
	nameW := min(22, w/4)
	pw := w - nameW - 8
	p := newPlot(pw, len(rooms)*ridgeRows+2)
	today := now.UTC().Truncate(24 * time.Hour)
	top := 1
	for _, r := range rooms {
		for _, n := range r.Days {
			top = max(top, n)
		}
	}
	hues := []ac{cPurple, cPink, cMint, cAmber}
	dw := 2 * pw
	peak := float64(4*ridgeRows*2 - 2)
	labels, counts := map[int]string{}, map[int]string{} // by row
	for i, r := range rooms {
		base := (i+1)*4*ridgeRows + 6 // in dots, the front ridge lowest
		day := func(k int) float64 { return float64(r.Days[today.AddDate(0, 0, k-ridgeDays+1)]) }
		c := hues[i%len(hues)]
		fill := mix(c, cPanel, 0.6)
		total := 0
		for k := range ridgeDays {
			total += int(day(k))
		}
		ys := make([]int, dw)
		for x := range dw {
			at := float64(x) / float64(dw-1) * (ridgeDays - 1)
			k := int(at)
			v := day(k)
			if k+1 < ridgeDays {
				v += (day(k+1) - v) * (at - float64(k))
			}
			ys[x] = base - int(v/float64(top)*peak+0.5)
			for yy := ys[x]; yy <= base; yy++ { // what's behind it is hidden
				if yy >= 0 && yy < 4*p.h {
					p.bits[(yy/4)*p.w+x/2] &^= brailleBit[yy%4][x%2]
				}
				if yy > ys[x]+1 && x%4 == 0 && yy%2 == 0 {
					p.dot(x, yy, fill)
				}
			}
		}
		for x, y := range ys { // after the fill, for its cells to take the ridge's colour
			p.dot(x, y, c)
		}
		name := r.Name
		if name == "" {
			name = r.ID
		}
		labels[base/4] = sTitle.Foreground(c).Render(fmt.Sprintf("%-*s", nameW, truncate(name, nameW)))
		counts[base/4] = sMuted.Render(fmt.Sprintf("%6d", total))
	}
	lines := strings.Split(p.String(), "\n")
	for i := range lines {
		lines[i] = cmp.Or(labels[i], strings.Repeat(" ", nameW)) + " " + lines[i] + " " + counts[i]
	}
	axis := sFaint.Render(fmt.Sprintf("%*s%-*s%s", nameW+1, "", pw-5, "14 days ago", "today"))
	return append(lines, axis)
}
