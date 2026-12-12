package ui

import (
	"math"
	"os"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/harmonica"
	"github.com/lucasb-eyer/go-colorful"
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

const animEvery = 100 * time.Millisecond

// animator is a screen that moves while animating says so.
type animator interface{ animating() bool }

// animate asks for the next frame if the screen showing moves and no tick
// is on its way already.
func (a *App) animate() tea.Cmd {
	an, ok := a.cur().(animator)
	if a.animOn || plain || !ok || !an.animating() || os.Getenv("INTERZONE_MOTION") == "off" {
		return nil
	}
	a.animOn = true
	return tea.Tick(animEvery, func(time.Time) tea.Msg { return animTickMsg{} })
}

func (s *welcomeScreen) animating() bool { return true }

// flowBar is a progress bar w wide in the theme's ramp; while running, a
// highlight sweeps along its filled part.
func flowBar(frac float64, w int, running bool) string {
	n := int(max(0, min(1, frac))*float64(w) + 0.5)
	stops := gradientStops()
	hi := -100.0
	if running && n > 0 {
		hi = cycle(float64(animFrame), float64(n+12))*float64(n+12) - 6 // starts off the bar, so frame 0 is plain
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

// Every motion moves on a Harmonica spring: springCurve is one going from 0
// to 1, sampled once, and ease reads it, so a sweep, ping or trip starts
// quick and settles. Drawing stays a function of the phase alone, and
// frame 0 still the still picture.
var springCurve = func() []float64 {
	s := harmonica.NewSpring(harmonica.FPS(60), 6, 1)
	pos, vel, out := 0.0, 0.0, []float64{0}
	for range 600 {
		pos, vel = s.Update(pos, vel, 1)
		out = append(out, pos)
		if 1-pos < 1e-2 && math.Abs(vel) < 1e-2 {
			break
		}
	}
	out[len(out)-1] = 1
	return out
}()

// ease is t (0 to 1) along the spring.
func ease(t float64) float64 {
	t = min(1, max(0, t)) * float64(len(springCurve)-1)
	i := min(int(t), len(springCurve)-2)
	return springCurve[i] + (springCurve[i+1]-springCurve[i])*(t-float64(i))
}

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
