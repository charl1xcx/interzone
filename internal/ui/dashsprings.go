package ui

import (
	"math"
	"os"

	"github.com/charmbracelet/harmonica"
)

// ── Dashboard springs ──────────────────────────────────────────────
//
// The four meters spring to each new reading (Harmonica) instead of
// jumping. Still pictures (the layout tests' frame 0, plain mode,
// INTERZONE_MOTION=off) show the reading itself.

var meterSpring = harmonica.NewSpring(harmonica.FPS(int(1000/animEvery.Milliseconds())), 7, 0.65)

type springBar struct {
	pos, vel, target float64
	frame            int // the animFrame pos was last moved for
}

// aim points the meters at the current reading.
func (s *dashboardScreen) aim() {
	if s.st == nil {
		return
	}
	_, df := s.rootDisk()
	for i, f := range [4]float64{s.cpuFrac(), s.memFrac(), df, s.containerFrac()} {
		s.bars[i].target = f
	}
}

func still() bool { return animFrame == 0 || plain || os.Getenv("INTERZONE_MOTION") == "off" }

// ease is where the bar is drawn this frame on its way to target, caught up
// when frames were skipped.
func (b *springBar) ease(target float64) float64 {
	if still() || calm() {
		b.pos, b.vel, b.target = target, 0, target
		return target
	}
	b.target = target
	for range min(animFrame-b.frame, 25) {
		b.pos, b.vel = meterSpring.Update(b.pos, b.vel, b.target)
	}
	b.frame = animFrame
	return b.pos
}

func (b *springBar) moving() bool {
	return math.Abs(b.pos-b.target) > 0.002 || math.Abs(b.vel) > 0.002
}

// eased is where meter i is drawn this frame.
func (s *dashboardScreen) eased(i int, reading float64) float64 {
	b := &s.bars[i]
	if still() {
		b.pos, b.vel, b.target = reading, 0, reading
		return reading
	}
	if b.frame != animFrame {
		b.frame = animFrame
		b.pos, b.vel = meterSpring.Update(b.pos, b.vel, b.target)
	}
	return min(1, max(0, b.pos))
}

// animating keeps frames coming while a meter is still moving.
func (s *dashboardScreen) animating() bool {
	if !s.shown || s.zoom && s.focus > pCtr {
		return false
	}
	if len(pulses) >= 2 && !s.zoom { // the heartbeat's sweep
		return true
	}
	for _, b := range s.bars {
		if b.moving() {
			return true
		}
	}
	return false
}
