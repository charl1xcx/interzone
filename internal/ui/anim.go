package ui

import (
	"cmp"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/harmonica"
	"github.com/lucasb-eyer/go-colorful"

	"interzone/internal/config"
)

// ── Motion ─────────────────────────────────────────────────────────
//
// A few things move: Welcome's logo flows through the theme's colours and
// the deploy bar shimmers while it runs. Frames tick only while the screen
// showing asks for them, and never in plain mode or with
// INTERZONE_MOTION=off (for slow links, and screenshots that don't depend on
// the moment). Frame 0 is the still picture, which the layout tests draw.

var animFrame int

type animTickMsg struct{}

// animEvery is 25 frames a second, so the maps and bars glide. Only a
// screen that moves ticks, while the window has focus: Federations' map
// takes about a fifth of a core, a still screen none.
const animEvery = 40 * time.Millisecond

// animT is the motion clock in tenths of a second, what a frame was at 10
// fps: the spinners and sweeps keep their pace whatever the frame rate.
func animT() float64 { return float64(animFrame) * animEvery.Seconds() * 10 }

// frameTiming is ctrl+f's readout: a frame's time, averaged, and the
// frames drawn in the last second.
type frameTiming struct {
	on      bool
	avg     time.Duration
	fps, n  int
	countAt time.Time
}

func (a *App) noteFrame(took time.Duration) {
	t := &a.timing
	t.avg = (t.avg*4 + took) / 5
	t.n++
	if now := time.Now(); now.Sub(t.countAt) >= time.Second {
		t.fps, t.n, t.countAt = t.n, 0, now
	}
}

// animator is a screen that moves while animating says so.
type animator interface{ animating() bool }

// animate asks for the next frame if the screen showing moves and no tick
// is on its way already.
func (a *App) animate() tea.Cmd {
	an, ok := a.cur().(animator)
	moving := ok && an.animating() || a.changeTicks() || a.booting()
	if a.animOn || plain || !moving || a.away || calm() || motionOff() { // away: nobody's looking
		return nil
	}
	a.animOn = true
	return tea.Tick(animEvery, func(time.Time) tea.Msg { return animTickMsg{} })
}

func (s *welcomeScreen) animating() bool { return true }

func motionOff() bool { return os.Getenv("INTERZONE_MOTION") == "off" }

const bootFor = 1200 * time.Millisecond

// booting is whether the boot screen shows: the first moments after the
// start, and while the lists loaded ahead are on their way (up to
// bootWaitMax), until a key.
func (a *App) booting() bool {
	since := time.Since(a.bootAt)
	return !a.bootAt.IsZero() && (since < bootFor || a.waiting() && since < bootWaitMax)
}

// bootView is the boot screen: the name, and what it's reading coming up
// a line at a time, as an old machine's start.
func (a *App) bootView() string {
	health := sMuted.Render("asking…")
	if h := a.health; h != nil && h.Up {
		health = sGood.Render("✓ up") + sFaint.Render(fmt.Sprintf(" %dms", h.Took.Milliseconds()))
	} else if h != nil {
		health = sBad.Render("✗ down")
	}
	server := cmp.Or(a.cfg.Domain, "no server yet")
	rows := [][2]string{{"config", sGood.Render("✓ ") + sMuted.Render(tildePath(config.Dir()))}, {"server", sTitle.Render(server)},
		{"health", health}, {"menu", sGood.Render("✓ ") + sMuted.Render(plural(len(a.screens), "screen"))}}
	shown := min(len(rows), 1+int(time.Since(a.bootAt)/(bootFor/6)))
	lines := []string{brandMark() + " " + brandName(), sFaint.Render("matrix, deployed anywhere"), ""}
	for _, r := range rows[:shown] {
		lines = append(lines, sPink.Render("▸ ")+sMuted.Render(fmt.Sprintf("%-8s", r[0]))+r[1])
	}
	if shown == len(rows) && a.loadingAhead() {
		spin := []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}[int(animT())%10]
		lines = append(lines, "")
		for _, n := range prefetched {
			name := sMuted.Render(fmt.Sprintf("%-12s", strings.ToLower(n)))
			switch {
			case manageHidden(a.cfg, n):
			case a.background[n]:
				lines = append(lines, sPink.Render("  "+spin+" ")+name+sFaint.Render("loading…"))
			case slices.Contains(a.fetchLater, n):
				lines = append(lines, sFaint.Render("  · ")+name+sFaint.Render("after users signs in"))
			case fresh(n):
				lines = append(lines, sGood.Render("  ✓ ")+name)
			default:
				lines = append(lines, sWarn.Render("  ! ")+name+sFaint.Render("didn't load; it tries again when opened"))
			}
		}
		lines = append(lines, "", sFaint.Render("any key goes in now; the rest load behind"))
	}
	out := lipgloss.Place(a.w, a.h, lipgloss.Center, lipgloss.Center, lipgloss.JoinVertical(lipgloss.Left, lines...))
	if since := time.Since(a.bootAt); since < crtFor && !plain && !motionOff() && !calm() {
		out = strings.Join(crtOn(strings.Split(out, "\n"), a.w, float64(since)/float64(crtFor)), "\n")
	}
	return out
}

// crtFor is how long the boot screen takes to come on, as an old tube's.
const crtFor = 350 * time.Millisecond

// crtOn is the screen lines, w wide, a fraction f of the way through
// coming on: a bright line grows out from the middle, then opens up and
// down into the picture.
func crtOn(lines []string, w int, f float64) []string {
	out := make([]string, len(lines))
	mid := len(lines) / 2
	beam := lipgloss.NewStyle().Foreground(cText).Bold(true)
	if f < 0.3 {
		n := int(float64(w) * f / 0.3)
		out[mid] = strings.Repeat(" ", (w-n)/2) + beam.Render(strings.Repeat("━", n))
		return out
	}
	half := int((f - 0.3) / 0.7 * float64(len(lines)) / 2)
	for i := range lines {
		switch d := i - mid; {
		case d == -half-1: // the edges glow
			out[i] = sAccent.Render(strings.Repeat("▁", w))
		case d == half+1:
			out[i] = sAccent.Render(strings.Repeat("▔", w))
		case d >= -half && d <= half:
			out[i] = lines[i]
		}
	}
	return out
}

// loadingAhead is whether the boot screen has lists to wait for.
func (a *App) loadingAhead() bool {
	if len(a.background) > 0 || len(a.fetchLater) > 0 {
		return true
	}
	for _, n := range prefetched {
		if fresh(n) {
			return true // all back: still listed, ticked, for the moment the screen shows
		}
	}
	return false
}

// calmFile, there, stops everything moving: ctrl+a.
func calmFile() string { return filepath.Join(config.Dir(), "calm") }

func calm() bool { _, err := os.Stat(calmFile()); return err == nil }

// toggleCalm is ctrl+a: nothing moves, the pictures still at their first
// frame, or everything moves again.
func toggleCalm() string {
	if calm() {
		_ = os.Remove(calmFile())
		return "motion: on"
	}
	_ = os.MkdirAll(config.Dir(), 0o700)
	_ = os.WriteFile(calmFile(), nil, 0o600)
	animFrame = 0
	return "motion: calm (ctrl+a moves it again)"
}

// flowBar is a progress bar w wide in the theme's ramp; while running, a
// highlight sweeps along its filled part.
func flowBar(frac float64, w int, running bool) string {
	n := int(max(0, min(1, frac))*float64(w) + 0.5)
	stops := gradientStops()
	hi := -100.0
	if running && n > 0 {
		hi = cycle(animT(), float64(n+12))*float64(n+12) - 6 // starts off the bar, so frame 0 is plain
	}
	white, _ := colorful.Hex("#FFFFFF")
	var b strings.Builder
	for i := range n {
		c, _ := colorful.Hex(ramp(stops, float64(i)/float64(max(1, w-1))))
		if d := math.Abs(float64(i) - hi); d < 4 {
			c = c.BlendLuv(white, 0.55*(1-d/4))
		}
		b.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color(c.Clamped().Hex())).Render("█"))
	}
	return b.String() + sFaint.Render(strings.Repeat("░", w-n))
}

// Every motion moves on a Harmonica spring. A spring is one's step
// response, sampled once: let go at 0 toward 1, where it is t seconds
// later. Drawing stays a function of the phase alone, and frame 0 still the
// still picture.
type spring []float64

const springFPS = 60

// newSpring samples a Harmonica spring until it's within tol of rest.
func newSpring(freq, damp, tol float64) spring {
	s := harmonica.NewSpring(harmonica.FPS(springFPS), freq, damp)
	pos, vel, out := 0.0, 0.0, spring{0}
	for range 20 * springFPS {
		pos, vel = s.Update(pos, vel, 1)
		out = append(out, pos)
		if math.Abs(1-pos) < tol && math.Abs(vel) < tol {
			break
		}
	}
	out[len(out)-1] = 1
	return out
}

// at is where the spring is t seconds after it's let go.
func (s spring) at(t float64) float64 {
	f := t * springFPS
	if f <= 0 {
		return 0
	}
	if f >= float64(len(s)-1) {
		return 1
	}
	i := int(f)
	return s[i] + (s[i+1]-s[i])*(f-float64(i))
}

// secs is how long the spring takes to settle.
func (s spring) secs() float64 { return float64(len(s)-1) / springFPS }

// steps is how far a spring has followed a target stepping up by one at
// 0, every, 2*every…, t seconds in. A spring is linear, so the steps'
// responses add up: the ones long settled count whole.
func (s spring) steps(t, every float64) float64 {
	if t < 0 {
		return 0
	}
	n := math.Floor(t / every)
	first := math.Max(0, n-math.Ceil(s.secs()/every))
	sum := first
	for k := first; k <= n; k++ {
		sum += s.at(t - k*every)
	}
	return sum
}

// easeSpring is critically damped: no overshoot, for motion along a path.
var easeSpring = newSpring(6, 1, 1e-2)

// ease is t (0 to 1) along easeSpring, its settling stretched to fit.
func ease(t float64) float64 { return easeSpring.at(min(1, max(0, t)) * easeSpring.secs()) }

// cycle is how far through the current one of cycles every seconds long
// phase is, on the spring.
func cycle(phase, every float64) float64 { return ease(phase/every - math.Floor(phase/every)) }

// swing goes 0 to 1 and back every seconds, on the spring each way.
func swing(phase, every float64) float64 {
	f := 2 * (phase/every - math.Floor(phase/every))
	if f < 1 {
		return ease(f)
	}
	return 1 - ease(f-1)
}

// ── A living header ────────────────────────────────────────────────
//
// Left alone for a while, the header's name lets its colours hueDrift along
// it, slowly; a key stops it where it is. Not in plain mode or with
// INTERZONE_MOTION=off.

const (
	hueEvery = 300 * time.Millisecond
	hueAfter = 15 * time.Second // of no keys
)

type hueMsg struct{}

var hueDrift int // steps drifted so far

func hueTick() tea.Cmd { return hueTickIn(hueEvery) }

func hueTickIn(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return hueMsg{} })
}

// onHue moves the colours a step when it's been quiet, and ticks on.
func (a *App) onHue() tea.Cmd {
	if plain || os.Getenv("INTERZONE_MOTION") == "off" {
		return nil // and no more ticks
	}
	// Each tick redraws the screen: tick quickly only while it drifts, and
	// not while the terminal isn't looked at.
	idle := time.Since(a.lastKey)
	switch {
	case a.away:
		return hueTickIn(5 * time.Second)
	case a.lastKey.IsZero():
		return hueTickIn(hueAfter)
	case idle < hueAfter:
		return hueTickIn(hueAfter - idle)
	}
	hueDrift++
	return hueTick()
}

// brandName is "interzone" in the ramp, drifted as far as it has.
func brandName() string {
	if hueDrift == 0 {
		return gradient("interzone")
	}
	return gradientLinesAt("interzone", float64(hueDrift)/50)
}
