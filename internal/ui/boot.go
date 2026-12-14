package ui

import (
	"cmp"
	"fmt"
	"image/color"
	"slices"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
)

// ── The boot screen ────────────────────────────────────────────────
//
// It comes on as an old tube does, then runs like a film's opening
// credits: what it's reading flashes up as cards across the screen in a
// new typeface, shape and colour each (the config, the server's name, its
// health, the screens), each line under them decoding out of noise as it
// comes, the credits scrolling along the top and the bottom, and at the
// end the tube goes off into the app. Only the letters flash. Still
// (calm, motion off) it's the lines alone.

// bootRowEvery is the time between the boot lines, the first once the
// tube is on.
const (
	bootRowEvery = 240 * time.Millisecond
	decodeFor    = 200 * time.Millisecond
	crtOffFor    = 240 * time.Millisecond
)

// bootSteps is the boot's cards: what it reads as it reads it.
func (a *App) bootSteps() []noeStep {
	health := "asking"
	if h := a.health; h != nil && h.Up {
		health = "up"
	} else if h != nil {
		health = "down"
	}
	return []noeStep{{"interzone", 5}, {"boot", 3}, {"", 1}, {"config", 6}, {"server", 3},
		{cmp.Or(a.cfg.Domain, "no server"), 3}, {"health", 3}, {health, 3}, {"menu", 3},
		{plural(len(a.screens), "screen"), 3}, {"", 1}, {"matrix", 2}, {"deployed", 2}, {"anywhere", 2}, {"", 1}}
}

// bootView is the boot screen: the name, and what it's reading coming up
// a line at a time, as an old machine's start.
func (a *App) bootView() string {
	since := time.Since(a.bootAt)
	moving := !plain && !motionOff() && !calm()
	f := int(since / animEvery)
	health := sMuted.Render("asking…")
	if h := a.health; h != nil && h.Up {
		health = sGood.Render("✓ up") + sFaint.Render(fmt.Sprintf(" %dms", h.Took.Milliseconds()))
	} else if h != nil {
		health = sBad.Render("✗ down")
	}
	server := cmp.Or(a.cfg.Domain, "no server yet")
	rows := [][2]string{{"config", sGood.Render("✓ ") + sMuted.Render(tildePath(config.Dir()))}, {"server", sTitle.Render(server)},
		{"health", health}, {"menu", sGood.Render("✓ ") + sMuted.Render(plural(len(a.screens), "screen"))}}
	lines := []string{brandMark() + " " + brandName(), sFaint.Render("matrix, deployed anywhere"), ""}
	for i, r := range rows {
		at := crtFor + time.Duration(i)*bootRowEvery
		if !moving {
			at = time.Duration(i) * bootFor / 6
		}
		line := sPink.Render("▸ ") + sMuted.Render(fmt.Sprintf("%-8s", r[0])) + r[1]
		switch {
		case since < at:
			line = ""
		case moving:
			line = noeDecode(line, float64(since-at)/float64(decodeFor), i, f)
		}
		lines = append(lines, line)
	}
	if a.loadingAhead() {
		shown := since >= crtFor+time.Duration(len(rows)-1)*bootRowEvery || !moving && since >= time.Duration(len(rows)-1)*bootFor/6
		spin := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}[int(animT())%10]
		lines = append(lines, "")
		for _, n := range prefetched {
			name := sMuted.Render(fmt.Sprintf("%-12s", strings.ToLower(n)))
			line := ""
			switch {
			case manageHidden(a.cfg, n):
				continue
			case a.background[n]:
				line = sPink.Render("  "+spin+" ") + name + sFaint.Render("loading…")
			case slices.Contains(a.fetchLater, n):
				line = sFaint.Render("  · ") + name + sFaint.Render("after users signs in")
			case fresh(n):
				line = sGood.Render("  ✓ ") + name
			default:
				line = sWarn.Render("  ! ") + name + sFaint.Render("didn't load; it tries again when opened")
			}
			lines = append(lines, map[bool]string{true: line}[shown])
		}
		lines = append(lines, "", map[bool]string{true: sFaint.Render("any key goes in now; the rest load behind")}[shown])
	}
	// The lines keep their place as they come: their block is as wide as
	// it will be, and every line is in it from the start.
	lw := 0
	for _, l := range lines {
		lw = max(lw, ansi.StringWidth(l))
	}
	lw = max(lw, 36+lipgloss.Width(sTitle.Render(server)))
	for i, l := range lines {
		lines[i] = l + strings.Repeat(" ", max(0, lw-ansi.StringWidth(l)))
	}
	if !moving {
		return lipgloss.Place(a.w, a.h, lipgloss.Center, lipgloss.Center, strings.Join(lines, "\n"))
	}

	var body []string
	if cardH := min(12, a.h-len(lines)-6); cardH >= 3 && a.w >= 30 {
		cw := min(a.w-4, 140)
		body = append(noeView(noePlay(a.bootSteps(), 500, f), cw, cardH), "")
	}
	body = append(body, lines...)
	out := make([]string, a.h)
	top := max(0, (a.h-len(body))/2)
	for i := range out {
		if k := i - top; k >= 0 && k < len(body) {
			out[i] = centreIn(body[k], a.w)
		} else {
			out[i] = strings.Repeat(" ", a.w)
		}
	}
	if a.h >= len(body)+4 {
		out[0], out[a.h-1] = bootMarquee(a.w, f, 1), bootMarquee(a.w, f, -1)
	}
	switch left := bootFor - since; {
	case since < crtFor:
		out = crtOn(out, a.w, float64(since)/float64(crtFor))
	case left > 0 && left < crtOffFor && !a.waiting(): // the tube goes off into the app
		out = crtOn(out, a.w, float64(left)/float64(crtOffFor))
	}
	return strings.Join(out, "\n")
}

func centreIn(s string, w int) string {
	sw := ansi.StringWidth(s)
	if sw >= w {
		return ansi.Truncate(s, w, "")
	}
	l := (w - sw) / 2
	return strings.Repeat(" ", l) + s + strings.Repeat(" ", w-sw-l)
}

var decodeRunes = []rune("!<>-_\\/[]{}=+*^?#%&$@░▒▓▚▞")

// noeDecode is line p of the way through decoding: the letters left of
// the front settled, those right of it noise, each in a neon of its own.
// Done, it's line itself.
func noeDecode(line string, p float64, row, f int) string {
	if p >= 1 {
		return line
	}
	plainLine := []rune(ansi.Strip(line))
	settled := int(max(0, p) * float64(len(plainLine)))
	var cells []mcell
	for i, r := range plainLine {
		c := mcell{r: r, c: cText}
		if i >= settled && r != ' ' {
			k := noeRand(row, i, f)
			c = mcell{r: decodeRunes[k%uint64(len(decodeRunes))], c: neon[k/97%uint64(len(neon))]}
			if i == settled {
				c.c, c.bold = color.White, true
			}
		}
		cells = append(cells, c)
	}
	return cellLine(cells)
}

var marqueeWords = []string{"INTERZONE", "MATRIX", "SYNAPSE", "ELEMENT", "BRIDGES", "FEDERATION", "ENCRYPTED", "NO YAML",
	"BLACKOUT", "MIRRORS", "SPACES", "ROOMS", "COTURN", "JITSI", "DEPLOYED ANYWHERE"}

// bootMarquee is the credits scrolling along a line w wide, the way dir
// says, each word in a neon that changes as it goes.
func bootMarquee(w, f, dir int) string {
	var cells []mcell
	for i, word := range marqueeWords {
		col := neon[(i+f/4)%len(neon)]
		for _, r := range word {
			cells = append(cells, mcell{r: r, c: col, bold: true})
		}
		cells = append(cells, mcell{r: ' '}, mcell{r: '✦', c: dimTo(col, 0.5)}, mcell{r: ' '})
	}
	if !darkBackground {
		for i := range cells {
			if cells[i].c == color.Color(neon[6]) {
				cells[i].c = cText
			}
		}
	}
	n := len(cells)
	off := ((f*dir)%n + n) % n
	line := make([]mcell, w)
	for x := range line {
		line[x] = cells[(x+off)%n]
		if line[x].c == nil {
			line[x].c = cText
		}
	}
	return cellLine(line)
}
