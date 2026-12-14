package ui

import (
	"context"
	"fmt"
	"image/color"
	"math"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/lucasb-eyer/go-colorful"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// Trends: how the server changes over time. Messages a day over the last
// year as a heatmap (Synapse's database), the disk over the days the
// server has noted it with when it's full at that rate, and the updates
// installed from here, rollbacks marked.

type trendsMsg struct {
	server string
	gen    int
	act    *deploy.Activity
	actErr error
	grow   int // +/-: the people the growth plan is for; 0 until set
	st     *deploy.ServerStatus
	stErr  error
	token  string
}

func (trendsMsg) owner() string { return "Trends" }

type trendsScreen struct {
	cfg      *config.Config
	server   string
	gen      int
	busy     bool
	spin     spinner.Model
	act      *deploy.Activity
	actErr   error
	grow     int // +/-: the people the growth plan is for; 0 until set
	st       *deploy.ServerStatus
	stErr    error
	top      int               // first line in view
	punch    map[time.Time]int // the week's requests an hour
	punchErr error
	punching bool
}

func newTrendsScreen() *trendsScreen { return &trendsScreen{spin: newSpinner()} }

func (s *trendsScreen) tool()         {}
func (s *trendsScreen) name() string  { return "Trends" }
func (s *trendsScreen) title() string { return "Trends on " + s.cfg.Domain }
func (s *trendsScreen) typing() bool  { return false }
func (s *trendsScreen) leave(*config.Config) {
	saveViewPrefs(map[string]int{"trends.grow": s.grow})
}
func (s *trendsScreen) keys() [][2]string {
	return [][2]string{{"↑↓", "scroll"}, {"+ -", "grow to more or fewer people"}, {"r", "reload"}}
}

func (s *trendsScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	if srv := config.Active(); srv != s.server {
		s.server, s.act, s.st, s.top, s.punch, s.punchErr = srv, nil, nil, 0, nil, nil
		s.grow = viewPrefs()["trends.grow"] // 0: twice the people, once they're counted
		if act, at, ok := loadCache[deploy.Activity]("activity"); ok {
			s.act = &act // shown while the fresh figures load
			known(s.name(), at)
		}
		if st, _, ok := loadCache[deploy.ServerStatus]("trends-status"); ok {
			s.st = &st
		}
		if hours, at, ok := loadCache[map[time.Time]int]("punch"); ok && time.Since(at) < 24*time.Hour {
			s.punch = hours // a week of logs: read again daily, or on r
		}
	}
	if s.act != nil && fresh(s.name()) {
		return nil
	}
	return s.reload()
}

func (s *trendsScreen) reload() tea.Cmd {
	if s.busy {
		return nil
	}
	s.busy = true
	s.gen++
	cfg, srv, gen := *s.cfg.Clone(), s.server, s.gen
	var punch tea.Cmd
	if cfg.Homeserver == "synapse" && !s.punching && s.punch == nil { // a week of logs: once, and again on r
		s.punching, punch = true, readPunch(&cfg, srv)
	}
	login := deploy.AdminLogin{User: cfg.AdminUser, Password: cfg.AdminPassword, Token: cfg.AdminToken}
	return tea.Batch(s.spin.Tick, punch, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
		defer cancel()
		m := trendsMsg{server: srv, gen: gen}
		done := make(chan struct{})
		go func() {
			defer close(done)
			m.st, m.stErr = deploy.Status(ctx, &cfg, false)
		}()
		if cfg.Homeserver == "synapse" {
			m.act, m.actErr = deploy.ReadActivity(ctx, &cfg, &login)
		}
		<-done
		m.token = login.Token
		return m
	})
}

func (s *trendsScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case trendsMsg:
		if m.server != s.server || m.gen != s.gen {
			return nil
		}
		s.busy = false
		if m.token != "" && m.token != s.cfg.AdminToken {
			s.cfg.AdminToken = m.token
			_ = s.cfg.Save()
		}
		s.actErr, s.stErr = m.actErr, m.stErr
		if m.actErr == nil {
			s.act = m.act
			if m.act != nil {
				saveCache("activity", *m.act) // Overview's week
			}
		}
		if m.stErr == nil {
			s.st = m.st
			if m.st != nil {
				saveCache("trends-status", *m.st)
			}
		}
		if m.actErr == nil && m.stErr == nil {
			noteFetched(s.name())
		}
		return nil
	case punchMsg:
		if m.server == s.server {
			s.punching, s.punch, s.punchErr = false, m.hours, m.err
			if m.err == nil {
				saveCache("punch", m.hours) // the notice form names the quietest hour
			}
		}
		return nil
	case spinner.TickMsg:
		return spinning(s.busy || s.punching, &s.spin, m)
	case tea.KeyPressMsg:
		switch m.String() {
		case "r":
			if !s.busy {
				s.punch = nil
			}
			return s.reload()
		case "up", "k":
			s.top = max(0, s.top-1)
		case "down", "j":
			s.top++
		case "pgup":
			s.top = max(0, s.top-10)
		case "pgdown":
			s.top += 10
		case "+", "=", "-":
			if s.act != nil {
				s.grow = growTarget(s.act.People, map[bool]int{true: -1, false: 1}[m.String() == "-"]*max(1, s.grow))
			}
		}
	}
	return nil
}

func (s *trendsScreen) view(w, h int) string {
	w = min(w, 120)
	var out []string
	head := func(t string) { out = append(out, sTitle.Render(t), "") }
	failed := func(err error) { out = append(out, sBad.Render("✗ "+err.Error()), "") }

	head("Messages a day")
	switch {
	case s.cfg.Homeserver != "synapse":
		out = append(out, sMuted.Render("They're counted in Synapse's database, and this server runs "+homeserverName(s.cfg.Homeserver)+"."), "")
	case s.act != nil:
		out = append(out, strings.Split(heatmap(s.act.Days, w, time.Now()), "\n")...)
		out = append(out, "")
		if rs := ridges(s.act.Rooms, w, time.Now()); rs != nil {
			head("The busiest rooms, the last two weeks")
			out = append(append(out, rs...), "")
		}
	case s.actErr != nil:
		failed(s.actErr)
	default:
		out = append(out, s.spin.View()+sMuted.Render(" counting them in the database…"), "")
	}

	head("When it's busy")
	switch {
	case s.cfg.Homeserver != "synapse":
		out = append(out, sMuted.Render("It's read from Synapse's logs, and this server runs "+homeserverName(s.cfg.Homeserver)+"."), "")
	case s.punch != nil:
		out = append(out, strings.Split(punchcard(s.punch), "\n")...)
		out = append(out, "")
	case s.punchErr != nil:
		failed(s.punchErr)
	default:
		out = append(out, s.spin.View()+sMuted.Render(" counting the week's requests in the server's logs…"), "")
	}

	head("Disk")
	switch {
	case s.st != nil:
		out = append(out, strings.Split(diskChart(s.st, w, 9), "\n")...)
		out = append(out, "")
	case s.stErr != nil:
		failed(s.stErr)
	default:
		out = append(out, s.spin.View()+sMuted.Render(" reading the server's notes…"), "")
	}

	head("If you grow")
	switch {
	case s.act != nil && s.st != nil:
		if s.grow == 0 {
			s.grow = growTarget(s.act.People, 0)
		}
		out = append(out, strings.Split(growthPlan(s.cfg, s.act, s.st, s.grow, w), "\n")...)
	case s.cfg.Homeserver != "synapse":
		out = append(out, sMuted.Render("It scales from the people counted in Synapse's database."))
	case s.actErr != nil || s.stErr != nil:
		out = append(out, sMuted.Render("It needs both of the above."))
	default:
		out = append(out, s.spin.View()+sMuted.Render(" waiting for the figures above…"))
	}
	out = append(out, "")

	head("Updates installed from here")
	out = append(out, strings.Split(updatesTimeline(deploy.History(), w), "\n")...)

	s.top = min(s.top, max(0, len(out)-h))
	return strings.Join(out[s.top:min(len(out), s.top+h)], "\n")
}

// shade is t of the way from the faint colour to the accent, for heat.
func shade(t float64) color.Color {
	a, _ := colorful.MakeColor(cFaint)
	z, _ := colorful.MakeColor(cMint)
	return lipgloss.Color(a.BlendLab(z, t).Clamped().Hex())
}

// heatmap draws days (UTC midnights) as weeks by weekday, a year at most,
// as many weeks as fit in w, the newest on the right.
func heatmap(days map[time.Time]int, w int, now time.Time) string {
	cw := 2
	if 4+53*cw > w {
		cw = 1
	}
	weeks := max(4, min(53, (w-4)/cw))
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monday := today.AddDate(0, 0, -((int(today.Weekday()) + 6) % 7))
	start := monday.AddDate(0, 0, -7*(weeks-1))

	var counts []int
	total, busiest, busyDay := 0, 0, time.Time{}
	for d, n := range days {
		if !d.Before(start) && !d.After(today) && n > 0 {
			counts = append(counts, n)
			total += n
			if n > busiest {
				busiest, busyDay = n, d
			}
		}
	}
	slices.Sort(counts)
	level := func(n int) int { // 0 none, then quarters of the busy days
		if n <= 0 || len(counts) == 0 {
			return 0
		}
		i, _ := slices.BinarySearch(counts, n)
		return 1 + min(3, 4*i/len(counts))
	}
	cellOf := func(l int) string {
		if l == 0 {
			return sFaint.Render("·")
		}
		if plain { // no colours: the level itself
			return fmt.Sprint(l)
		}
		return lipgloss.NewStyle().Foreground(shade(float64(l) / 4)).Render("■")
	}
	gap := strings.Repeat(" ", cw-1)

	months := []rune(strings.Repeat(" ", weeks*cw+4))
	for wk := range weeks {
		d := start.AddDate(0, 0, 7*wk)
		if wk == 0 || d.AddDate(0, 0, -7).Month() != d.Month() {
			name := d.Format("Jan")
			if at := 4 + wk*cw; at+len(name) <= len(months) && (wk > 0 || weeks > 6) {
				copy(months[at:], []rune(name))
			}
		}
	}
	lines := []string{sFaint.Render(strings.TrimRight(string(months), " "))}
	for wd := range 7 {
		label := map[int]string{0: "Mon", 2: "Wed", 4: "Fri"}[wd]
		var b strings.Builder
		b.WriteString(sFaint.Render(fmt.Sprintf("%-4s", label)))
		for wk := range weeks {
			d := start.AddDate(0, 0, 7*wk+wd)
			if d.After(today) {
				break
			}
			b.WriteString(cellOf(level(days[d])) + gap)
		}
		lines = append(lines, b.String())
	}
	legend := sFaint.Render("less ") + cellOf(0) + " " + cellOf(1) + " " + cellOf(2) + " " + cellOf(3) + " " + cellOf(4) + sFaint.Render(" more")
	sum := sSub.Render(fmt.Sprintf("%s in %d weeks", plural(total, "message"), weeks))
	if busiest > 0 {
		sum += sMuted.Render(fmt.Sprintf(" · busiest %s, %d", busyDay.Format("2 Jan 2006"), busiest))
	}
	return strings.Join(append(lines, "", sum+"   "+legend), "\n")
}

// diskChart draws the disk used over the server's notes and, while it
// grows, the line on at the last week's rate to where the disk is full
// (or as far ahead as the history goes back), h lines.
func diskChart(st *deploy.ServerStatus, w, h int) string {
	hist := st.History
	if len(hist) < 2 {
		return sMuted.Render("No history yet: the server notes its disk every 10 minutes once the Dashboard has been opened.")
	}
	last := hist[len(hist)-1]
	total := float64(last.DiskTotal)
	full := st.DiskFull()
	from, to := hist[0].At, last.At
	end := to.Add(to.Sub(from)) // look as far ahead as back
	if !full.IsZero() && full.Before(end) {
		end = full
	}
	axis := 9 // "123.4 GB "
	cw := max(10, w-axis)
	p := newPlot(cw, h)
	xOf := func(t time.Time) float64 { return float64(2*cw-1) * float64(t.Sub(from)) / float64(end.Sub(from)) }
	yOf := func(b int64) float64 { return float64(4*h-1) * (1 - float64(b)/total) }
	warn := int64(0.9 * total)
	p.line(0, yOf(warn), float64(2*cw-1), yOf(warn), 4, cAmber)
	for i := 1; i < len(hist); i++ {
		a, b := hist[i-1], hist[i]
		p.line(xOf(a.At), yOf(a.DiskUsed), xOf(b.At), yOf(b.DiskUsed), 1, usageColor(float64(b.DiskUsed)/total))
	}
	if !full.IsZero() {
		p.line(xOf(to), yOf(last.DiskUsed), xOf(end), yOf(last.DiskUsed+int64(float64(last.DiskTotal-last.DiskUsed)*float64(end.Sub(to))/float64(full.Sub(to)))), 3, cRed)
	}
	lines := strings.Split(p.String(), "\n")
	for i := range lines {
		label := ""
		switch i {
		case 0:
			label = humanBytes(last.DiskTotal)
		case h - 1:
			label = "0"
		}
		lines[i] = sFaint.Render(fmt.Sprintf("%*s ", axis-1, label)) + lines[i]
	}
	dates := strings.Repeat(" ", axis) + from.Local().Format("2 Jan")
	now := to.Local().Format("2 Jan")
	if at := axis + int(xOf(to))/2; at > len(dates)+1 {
		dates += strings.Repeat(" ", at-len(dates)-len(now)/2) + now
	}
	if end.After(to.Add(24 * time.Hour)) {
		e := end.Local().Format("2 Jan")
		dates += strings.Repeat(" ", max(1, axis+cw-len(dates)-len(e))) + e
	}
	lines = append(lines, sFaint.Render(dates))

	sum := sSub.Render(fmt.Sprintf("%s of %s used", humanBytes(last.DiskUsed), humanBytes(last.DiskTotal)))
	if full.IsZero() {
		sum += sMuted.Render(" · not growing")
	} else {
		sum += sMuted.Render(" · at the last week's rate, ") + sWarn.Render(fmt.Sprintf("full around %s (~%d days)", full.Local().Format("2 Jan 2006"), max(1, int(time.Until(full).Hours()/24))))
	}
	return strings.Join(append(lines, "", sum+sFaint.Render("  ┄ 90%")), "\n")
}

// updatesTimeline marks each recorded install on a line through time and
// lists them, newest first; one that went back to an earlier install's
// playbook is a rollback.
func updatesTimeline(ds []deploy.Deploy, w int) string {
	if len(ds) == 0 {
		return sMuted.Render("None recorded yet: each install from interzone is kept for Roll back.")
	}
	backTo := func(i int) int { // the earlier install whose playbook i went back to, or -1
		for j := i + 2; j < len(ds); j++ { // past the install it replaced
			if ds[j].Commit == ds[i].Commit && ds[i+1].Commit != ds[i].Commit {
				return j
			}
		}
		return -1
	}
	rollback := func(i int) bool { return backTo(i) >= 0 }
	first, last := ds[len(ds)-1].Time, ds[0].Time
	lw := max(10, w-2)
	axis := []rune(strings.Repeat("─", lw))
	for i, d := range ds {
		at := 0
		if last.After(first) {
			at = int(float64(lw-1) * float64(d.Time.Sub(first)) / float64(last.Sub(first)))
		}
		axis[at] = map[bool]rune{true: '↶', false: '●'}[rollback(i)]
	}
	dates := first.Local().Format("2 Jan 2006")
	if e := last.Local().Format("2 Jan 2006"); len(ds) > 1 && e != dates {
		dates += strings.Repeat(" ", max(1, lw-len(dates)-len(e))) + e
	}
	lines := []string{" " + sAccent.Render(string(axis)), " " + sFaint.Render(dates), ""}
	for i, d := range ds {
		mark := sGood.Render("●")
		if rollback(i) {
			mark = sWarn.Render("↶")
		}
		commit := d.Commit[:min(10, len(d.Commit))]
		line := mark + " " + sTitle.Render(d.Time.Local().Format("2006-01-02 15:04")) + "  " + sAccent.Render(commit) + "  " + sMuted.Render(d.Subject)
		if j := backTo(i); j >= 0 {
			line += sWarn.Render("  back to " + ds[j].Time.Local().Format("2 Jan") + "'s")
		}
		lines = append(lines, truncateANSI(line, w))
	}
	return strings.Join(lines, "\n")
}

// growSteps are the sizes the growth plan steps through.
var growSteps = []int{10, 25, 50, 100, 250, 500, 1000, 2500, 5000, 10000, 25000, 50000, 100000}

// growTarget is the next size up from at (or down, at negative), or with
// at 0 the first at least twice people.
func growTarget(people, at int) int {
	switch {
	case at == 0:
		for _, n := range growSteps {
			if n >= 2*people {
				return n
			}
		}
	case at > 0:
		for _, n := range growSteps {
			if n > at {
				return n
			}
		}
		return at
	default:
		for i := len(growSteps) - 1; i >= 0; i-- {
			if growSteps[i] < -at {
				return growSteps[i]
			}
		}
		return -at
	}
	return growSteps[len(growSteps)-1]
}

// growthPlan scales this server's own figures (messages a day over the
// last 30 days, the disk's growth over the last week, memory beyond what
// the setup needs empty, load) from its people to target people, and says
// what a server would need for that, a year of growth included.
func growthPlan(c *config.Config, act *deploy.Activity, st *deploy.ServerStatus, target, w int) string {
	people := max(1, act.People)
	f := float64(target) / float64(people)
	msgs, since := 0, time.Now().AddDate(0, 0, -30)
	for d, n := range act.Days {
		if d.After(since) {
			msgs += n
		}
	}
	perDay := float64(msgs) / 30
	disk := max(0, st.DiskPerDay())
	baseMB, _ := c.Estimate()
	base := float64(baseMB) * (1 << 20)
	used := float64(st.MemTotal - st.MemAvail)
	mem := base + max(0, used-base)*f
	load := st.Load[1] * f // the 5-minute average
	var diskUsed, diskTotal float64
	if n := len(st.History); n > 0 {
		diskUsed, diskTotal = float64(st.History[n-1].DiskUsed), float64(st.History[n-1].DiskTotal)
	}
	yearDisk := (diskUsed + disk*f*365) / 0.8 // keeping a fifth free
	cpus := int(math.Ceil(load / 0.7))
	gb := func(b float64) string { return humanBytes(int64(b)) }
	row := func(what, now, then string) string {
		return sMuted.Render(fmt.Sprintf("%-18s", what)) + lipgloss.NewStyle().Foreground(cText).Render(fmt.Sprintf("%-16s", now)) + sTitle.Render(then)
	}
	lines := []string{
		sMuted.Render(fmt.Sprintf("%-18s", "")) + sSub.Render(fmt.Sprintf("%-16s", fmt.Sprintf("now, %d", act.People))) + sAccent.Render(fmt.Sprintf("at %d people", target)),
		row("messages a day", fmt.Sprintf("%.0f", perDay), fmt.Sprintf("%.0f", perDay*f)),
		row("disk growth", gb(disk)+"/day", gb(disk*f)+"/day"),
		row("memory", gb(used), gb(mem)),
		row("load", fmt.Sprintf("%.1f", st.Load[1]), fmt.Sprintf("%.1f", load)),
		"",
	}
	need := func(label string, v, have float64, show string) string {
		s := lipgloss.NewStyle().Foreground(cText).Render(show)
		if have > 0 && v > have {
			s = sWarn.Render(show + " (more than this server's " + label + ")")
		}
		return s
	}
	lines = append(lines, sSub.Render("A server for that: ")+need(gb(float64(st.MemTotal)), mem/0.8, float64(st.MemTotal), gb(mem/0.8)+" memory")+sMuted.Render(", ")+
		need(fmt.Sprintf("%d", st.CPUs), float64(max(1, cpus)), float64(st.CPUs), fmt.Sprintf("%d CPUs", max(1, cpus)))+sMuted.Render(", ")+
		need(gb(diskTotal), yearDisk, diskTotal, gb(yearDisk)+" disk for a year"))
	lines = append(lines, sFaint.Render(truncate("Scaled straight from this server's own month and week: bridges, big public rooms and how much media people send change it a lot.", w)))
	return strings.Join(lines, "\n")
}
