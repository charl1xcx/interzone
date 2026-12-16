package ui

import (
	"image/color"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Weather ────────────────────────────────────────────────────────
//
// The server's state as the sky over the whole app: clear while all is
// well, rain in the empty space between the panels while it's overloaded
// or not answering, and lightning for a moment when a service dies. A
// clear sky draws nothing and ticks nothing.

type sky int

const (
	skyClear sky = iota
	skyCloud     // above 75%, or a service is down
	skyRain      // above 90%, or the server isn't answering
	skyStorm     // a service died just now
)

// stormFor is how long the lightning lasts.
const stormFor = 12 * time.Second

// struckAt is when a service, or the server, last died.
var struckAt time.Time

// vitalsNow is the Dashboard's last reading of this server, nil when
// there's none from the last 10 minutes.
func vitalsNow(now time.Time) *deploy.ServerStatus {
	if vitals.st == nil || vitals.server != config.Active() || now.Sub(vitals.st.Taken) > 10*time.Minute {
		return nil
	}
	return vitals.st
}

// skyNow is the weather now. A full disk isn't weather: it would rain for
// weeks, and the header and Overview say it.
func skyNow(now time.Time) sky {
	if now.Sub(struckAt) < stormFor {
		return skyStorm
	}
	if h := healthNow; h != nil && !h.Up && !snoozed("down", h.Err) {
		return skyRain
	}
	st := vitalsNow(now)
	if st == nil {
		return skyClear
	}
	d := &dashboardScreen{st: st}
	_, stopped, unhealthy, _ := d.counts()
	// The CPU is read over a second: the minute's load says it isn't a blip.
	cpu := min(d.cpuFrac(), st.Load[0]/float64(max(1, st.CPUs)))
	switch load := max(cpu, d.memFrac()); {
	case load > 0.9:
		return skyRain
	case load > 0.75, stopped+unhealthy > 0:
		return skyCloud
	}
	return skyClear
}

// rainInk is the rain's colour: there, but behind everything.
func rainInk() color.Color { return mix(cPurple, cFaint, 0.5) }

// raindrop is what rain, falling h rows, draws at x, y this frame; 0 for
// nothing.
func raindrop(x, y, h int) rune {
	r := noeRand(x, 911)
	if r%100 >= 16 {
		return 0
	}
	span := h + 3 + int(r/100%11)
	switch (int(animT()*(0.8+float64(r/1100%5)/10)) + int(r/5500%997)) % span {
	case y:
		return '╷'
	case y + 1:
		return '│'
	}
	return 0
}

// bolt is the lightning's column at row y of a stroke starting at x0, with
// its glyph; lit is whether it shows now: two short strokes every 3
// seconds, well under what could trouble anyone sensitive to flashes.
func bolt(x0, y int) (x int, glyph rune) {
	x = x0
	seed := int(time.Since(struckAt) / boltEvery)
	for i := range y + 1 {
		glyph = '│'
		switch noeRand(i, seed, 37) % 5 {
		case 0, 1:
			x, glyph = x+1, '╲'
		case 2, 3:
			x, glyph = x-1, '╱'
		}
	}
	return x, glyph
}

const boltEvery = 3 * time.Second

func boltLit() bool {
	d := time.Since(struckAt)
	if d < 0 || d > stormFor {
		return false
	}
	d %= boltEvery
	return d < 200*time.Millisecond || d > 450*time.Millisecond && d < 800*time.Millisecond
}

// raining is whether the app's own rain falls: not over the City, which has
// a sky of its own, nor while something's typed.
func (a *App) raining() bool {
	return skyNow(time.Now()) >= skyRain && !plain && !a.gotoOpen && !a.sheetOpen && a.cur().name() != "City" && !a.cur().typing()
}

// weathered is the frame with the rain falling in its empty space.
func (a *App) weathered(out string) string {
	if still() || calm() || a.booting() || a.w == 0 || !a.raining() {
		return out
	}
	rain, flash := lipgloss.NewStyle().Foreground(rainInk()), lipgloss.NewStyle().Foreground(cAmber).Bold(true)
	struck := boltLit()
	x0 := a.w/4 + int(noeRand(int(time.Since(struckAt)/boltEvery), 5)%uint64(max(1, a.w/2)))
	lines := strings.Split(out, "\n")
	for y, l := range lines {
		bx, glyph := -1, ' '
		if struck && y < len(lines)*2/3 {
			bx, glyph = bolt(x0, y)
		}
		lines[y] = inBlanks(l, func(x int) string {
			if x == bx {
				return flash.Render(string(glyph))
			}
			if d := raindrop(x, y, len(lines)); d != 0 {
				return rain.Render(string(d))
			}
			return ""
		})
	}
	return strings.Join(lines, "\n")
}

// blankRun is the fewest spaces in a row it rains in, and blankGap how far
// the rain keeps from what's beside them.
const (
	blankRun = 10
	blankGap = 3
)

// inBlanks puts what at gives for a column into line's empty stretches:
// long runs of spaces with no style on them. Text, bars and coloured
// backgrounds are never touched.
func inBlanks(line string, at func(x int) string) string {
	var b strings.Builder
	styled, x, run := false, 0, 0
	flush := func() {
		if run >= blankRun {
			for i := x - run; i < x; i++ {
				s := ""
				if i-(x-run) >= blankGap && x-i > blankGap {
					s = at(i)
				}
				if s == "" {
					s = " "
				}
				b.WriteString(s)
			}
		} else {
			b.WriteString(strings.Repeat(" ", run))
		}
		run = 0
	}
	var state byte
	for len(line) > 0 {
		seq, width, n, next := ansi.DecodeSequence(line, state, nil)
		if seq == " " && !styled {
			run++
			x++
		} else {
			flush()
			if strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m") {
				styled = seq != "\x1b[m" && seq != "\x1b[0m"
			}
			b.WriteString(seq)
			x += width
		}
		line, state = line[n:], next
	}
	flush()
	return b.String()
}
