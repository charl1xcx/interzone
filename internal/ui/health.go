package ui

import (
	"context"
	"fmt"
	"math"
	"os"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/deploy"
)

// ── Health ─────────────────────────────────────────────────────────
//
// Once a server is installed the header shows whether it answers over
// HTTPS and how long its certificate has left, checked every minute from
// this machine (no SSH involved). INTERZONE_HEALTH=off turns it off.

const healthEvery = time.Minute

type healthMsg struct {
	gen int
	h   *deploy.Health // nil: not installed, nothing was checked
}

type healthTickMsg struct{ gen int }

// checkHealth starts a check for the current server; results of checks
// started before the last switch are dropped by gen.
func (a *App) checkHealth() tea.Cmd {
	gen := a.healthGen
	if !a.cfg.Installed() || os.Getenv("INTERZONE_HEALTH") == "off" {
		return func() tea.Msg { return healthMsg{gen: gen} }
	}
	host := a.cfg.ClientHost()
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		h := deploy.CheckHealth(ctx, host)
		return healthMsg{gen, &h}
	}
}

// restartHealth forgets the last result and checks again now.
func (a *App) restartHealth() tea.Cmd {
	a.healthGen++
	a.health, healthNow, a.beats, pulses = nil, nil, nil, nil
	struckAt = time.Time{}
	return a.checkHealth()
}

func (a *App) onHealth(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case healthMsg:
		if m.gen != a.healthGen {
			return nil
		}
		var ring tea.Cmd
		if a.ringsFor(m.h) {
			ring = tea.Raw("\a")
		}
		if a.health != nil && a.health.Up && m.h != nil && !m.h.Up && !snoozed("down", m.h.Err) {
			struckAt = time.Now()
		}
		a.health = m.h
		healthNow = m.h
		notePulse(m.h)
		if m.h != nil && m.h.Up && m.h.Took > 0 {
			a.beats = append(a.beats, m.h.Took)[max(0, len(a.beats)+1-beatsKept):]
		}
		return tea.Batch(ring, tea.Tick(healthEvery, func(time.Time) tea.Msg { return healthTickMsg{m.gen} }))
	case healthTickMsg:
		if m.gen == a.healthGen {
			return tea.Batch(a.checkHealth(), checkOthers())
		}
	}
	return nil
}

// ringsFor is whether h rings a loud bell: the server went down, or came
// back.
func (a *App) ringsFor(h *deploy.Health) bool {
	return a.health != nil && h != nil && a.health.Up != h.Up && bellLoud()
}

// healthBadge is "● up · cert 63d" and the like; short drops the words.
func (a *App) healthBadge(short bool) string {
	h := a.health
	if h == nil {
		return ""
	}
	if !h.Up {
		st := sBad
		if snoozed("down", h.Err) {
			st = sMuted // snoozed on Overview: still said, no longer shouted
		}
		if short {
			return st.Render("● down")
		}
		return st.Render("● not answering") + sFaint.Render(" · "+truncate(h.Err, 32))
	}
	out := sGood.Render("●")
	if !short {
		out += sMuted.Render(" up") + a.heartbeat()
	}
	if h.CertLeft != 0 {
		days := int(h.CertLeft.Hours() / 24)
		style := sMuted
		switch {
		case days < 7:
			style = sBad
		case days < 21:
			style = sWarn
		}
		if snoozed("cert", certState(h.CertLeft)) {
			style = sMuted
		}
		label := fmt.Sprintf("cert %dd", days)
		switch {
		case days < 0:
			label = "cert expired"
		case short:
			label = fmt.Sprintf("%dd", days)
		}
		if !h.Trusted && !short {
			label += " (untrusted)"
		}
		out += sFaint.Render(" · ") + style.Render(label)
	}
	return out
}

// beatsKept is how many answers the heartbeat shows: the last quarter hour's
// at healthEvery.
const beatsKept = 15

// heartbeat is the last answers' times as a sparkline, and the newest's.
func (a *App) heartbeat() string {
	if len(a.beats) < 2 {
		return ""
	}
	top := slices.Max(a.beats)
	vals := make([]float64, len(a.beats))
	for i, b := range a.beats {
		vals[i] = float64(b) / float64(top)
	}
	last := a.beats[len(a.beats)-1]
	return " " + sAccent.Render(sparkline(vals, len(vals))) + sFaint.Render(fmt.Sprintf(" %dms", last.Milliseconds()))
}

// weather is the server's state as the sky: sun (moon at night) while it
// answers quickly, cloud when slow, busy or its certificate is near its
// end, rain while it's down or overloaded, lightning when a service died. "" before the first check and under --plain.
func (a *App) weather(now time.Time) string {
	h := a.health
	switch {
	case h == nil || plain:
		return ""
	case !h.Up:
		return sBad.Render("☂")
	case skyNow(now) == skyStorm:
		return sBad.Render("↯")
	case skyNow(now) == skyRain:
		return sWarn.Render("☂")
	case skyNow(now) == skyCloud, h.CertLeft != 0 && h.CertLeft < 7*24*time.Hour,
		len(a.beats) > 0 && a.beats[len(a.beats)-1] > 800*time.Millisecond:
		return sMuted.Render("☁")
	case now.Hour() >= 20 || now.Hour() < 6:
		return sAccent.Render("☾")
	}
	return sWarn.Render("☀")
}

// seasonDay is today, for feast; the layout tests hold it still.
var seasonDay = time.Now

// feast is the header's line on Iran's feasts, in their colours, in
// place of the tagline: Nowruz's thirteen days, Sizdah Bedar, Yalda's
// night. "" on other days.
func feast(t time.Time) string {
	m, d := t.Month(), t.Day()
	switch {
	case m == time.March && d >= 20 || m == time.April && d == 1:
		return sGood.Render("✿") + sMuted.Render(" nowruz mobarak, a happy new year")
	case m == time.April && d == 2:
		return sGood.Render("❦") + sMuted.Render(" sizdah bedar: out to the green")
	case m == time.December && (d == 20 || d == 21):
		return sBad.Render("●") + sMuted.Render(" shab-e yalda, the longest night")
	}
	return ""
}

// vitals is the Dashboard's last reading of the host, for the header.
var vitals struct {
	server string
	st     *deploy.ServerStatus
}

// vitalSigns is the header's strip of the host's CPU, memory and fullest
// disk, a tick each, and a face for how it's doing overall; "" unless the
// Dashboard read this server in the last 10 minutes.
func vitalSigns(now time.Time) string {
	st := vitalsNow(now)
	if st == nil {
		return ""
	}
	d := &dashboardScreen{st: st}
	_, disk := d.rootDisk()
	const ticks = "▁▂▃▄▅▆▇█"
	worst, out := 0.0, ""
	for _, v := range []struct {
		name string
		f    float64
	}{{"cpu", d.cpuFrac()}, {"mem", d.memFrac()}, {"disk", disk}} {
		f := math.Min(1, math.Max(0, v.f))
		worst = math.Max(worst, f)
		tick := string([]rune(ticks)[int(f*7+0.5)])
		style := sGood
		switch {
		case f >= 0.9:
			style = sBad
		case f >= 0.75:
			style = sWarn
		}
		out += sFaint.Render(v.name) + style.Render(tick) + " "
	}
	face := sGood.Render("◡‿◡")
	switch {
	case worst >= 0.9:
		face = sBad.Render("×_×")
	case worst >= 0.75:
		face = sWarn.Render("•_•")
	}
	return out + face
}
