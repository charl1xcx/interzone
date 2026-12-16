package ui

import (
	"context"
	"fmt"
	"image/color"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/catalog"
	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Review ─────────────────────────────────────────────────────────

type startDeployMsg struct{ opts deploy.Options }

// checksPartMsg is what the checks found so far, and the stage running now
// ("" when they're done).
type checksPartMsg struct {
	gen      int
	findings []deploy.Finding
	next     string
	ch       chan checksPartMsg
}

func (checksPartMsg) owner() string { return "Review" }

func waitChecks(ch chan checksPartMsg) tea.Cmd {
	return func() tea.Msg {
		m, ok := <-ch
		if !ok {
			return nil
		}
		m.ch = ch
		return m
	}
}

type reviewScreen struct {
	cfg      *config.Config
	missing  []string
	preview  string // what the preview panel shows
	scroll   int    // the page's first line shown
	toPrev   bool   // scroll to the preview once it's drawn
	yaml     string
	checks   []deploy.Finding
	checking bool
	stage    string             // the checks' stage running now
	since    time.Time          // when it started
	stop     context.CancelFunc // c stops the checks
	gen      int
	verbose  bool // list passed checks too
	confirm  bool // enter was pressed: y deploys
	spin     spinner.Model

	last     *deploy.Deploy // the last successful deploy, if any
	diff     []diffLine     // vars.yml then → now
	imported bool           // no deploy yet, but the server was imported:
	changes  []config.VarChange
	defaults map[string]string // the playbook's, to tell which additions change nothing
	showDiff bool
	zone     []string // DNS records shown instead of vars.yml (z)
}

// comparable reports whether there's an earlier vars.yml to compare with.
func (s *reviewScreen) comparable() bool { return s.last != nil || s.imported }

func newReviewScreen() *reviewScreen {
	return &reviewScreen{spin: newSpinner()}
}

func (s *reviewScreen) name() string     { return "Review" }
func (s *reviewScreen) title() string    { return "Everything look right?" }
func (s *reviewScreen) typing() bool     { return false }
func (s *reviewScreen) handlesEsc() bool { return s.confirm }
func (s *reviewScreen) keys() [][2]string {
	if s.confirm {
		return [][2]string{{"y", "deploy now"}, {"esc", "not yet"}}
	}
	again := "check again"
	if s.checking {
		again = "stop checking"
	}
	k := [][2]string{{"c", again}, {"v", "details"}, {"z", map[bool]string{false: "DNS records", true: "vars.yml"}[s.zone != nil]}, {"↑↓", "scroll"}, {"s", "save files only"}}
	if s.comparable() {
		k = append(k, [2]string{"x", map[bool]string{true: "whole vars.yml", false: "what changes"}[s.showDiff]})
	}
	if len(s.missing) == 0 {
		k = append([][2]string{{"enter", "deploy"}}, k...)
	}
	return k
}

func (s *reviewScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.zone = c, nil
	c.FillGenerated()
	s.missing = c.Missing()
	s.confirm, s.scroll = false, 0
	cert, key := "<generated during deploy>", "<generated during deploy>"
	if c.SSL.Mode == "custom" {
		cert, key = c.SSL.CertPath, c.SSL.KeyPath
	}
	mv := config.MigrationVersion(c.PlaybookDir)
	s.yaml = c.VarsYAML(mv, cert, key)
	s.last, s.diff, s.imported, s.changes = nil, nil, false, nil
	if h := deploy.History(); len(h) > 0 {
		if prev, err := config.LoadFile(filepath.Join(h[0].Dir, "config.json")); err == nil {
			s.last = &h[0]
			s.diff = lineDiff(strings.Split(prev.VarsYAML(mv, cert, key), "\n"), strings.Split(s.yaml, "\n"))
		}
	} else if orig, ok := config.ImportedVars(config.Active()); ok {
		s.imported = true
		s.changes = config.VarChanges(orig, s.yaml)
		s.defaults = config.PlaybookDefaults(c.PlaybookDir)
	}
	s.showDiff = s.comparable()
	s.setPreview()
	return s.runChecks()
}

func (s *reviewScreen) setPreview() {
	if s.showDiff && s.imported {
		if len(s.changes) == 0 {
			s.preview = sMuted.Render("Every variable keeps the value it had in the imported vars.yml.")
		} else {
			s.preview = changesView(s.changes, s.defaults)
		}
	} else if s.showDiff {
		if a, r := diffChanges(s.diff); a+r == 0 {
			s.preview = sMuted.Render("Nothing in vars.yml changes. An update still pulls the newest playbook and images.")
		} else {
			s.preview = diffView(s.diff, 2)
		}
	} else {
		s.preview = highlightYAML(s.yaml)
	}
}

// changesView lists variables that differ from the imported vars.yml.
// An added variable at the playbook's default changes nothing, and says so.
func changesView(cs []config.VarChange, defaults map[string]string) string {
	var out []string
	for _, c := range cs {
		was, now := c.Old, c.New
		if secretVar(c.Name, was) || secretVar(c.Name, now) {
			if was != "" {
				was = "••••••••"
			}
			if now != "" {
				now = "••••••••"
			}
		}
		switch {
		case was == "" && config.SameYAML(defaults[c.Name], c.New):
			out = append(out, sFaint.Render("+ "+c.Name+": "+now), sFaint.Render("    the playbook's default, changes nothing"))
		case was == "":
			out = append(out, sGood.Render("+ "+c.Name+": "+now))
		case now == "":
			out = append(out, sBad.Render("- "+c.Name+": "+was))
		default:
			out = append(out, sWarn.Render("~ "+c.Name), sFaint.Render("    was ")+was, sFaint.Render("    now ")+now)
		}
	}
	return strings.Join(out, "\n")
}

// previewTitle heads the vars.yml panel.
func (s *reviewScreen) previewTitle() string {
	if s.zone != nil {
		return sMuted.Render("DNS records to create (also: interzone dns)")
	}
	if !s.showDiff {
		return sMuted.Render("vars.yml preview")
	}
	if s.imported {
		return sMuted.Render("vars.yml compared with the imported one  ") + sWarn.Render(fmt.Sprintf("%d changed", len(s.changes)))
	}
	a, r := diffChanges(s.diff)
	return sMuted.Render("vars.yml since the deploy of "+s.last.Time.Local().Format("Jan 2 15:04")+"  ") +
		sGood.Render(fmt.Sprintf("+%d", a)) + " " + sBad.Render(fmt.Sprintf("-%d", r))
}

// estimate is "2.4 GB RAM, 8 GB disk".
func estimate(c *config.Config) string {
	mem, disk := c.Estimate()
	return fmt.Sprintf("%.1f GB RAM, %d GB disk", float64(mem)/1024, disk)
}

// zoneMsg carries the DNS records to show in the preview.
type zoneMsg []string

func (s *reviewScreen) runChecks() tea.Cmd {
	if s.checking || s.cfg.Domain == "" || (s.cfg.Target.Mode == "ssh" && s.cfg.Target.Host == "") {
		return nil
	}
	s.checking = true
	s.gen++
	cfg, gen := *s.cfg.Clone(), s.gen
	ctx, stop := context.WithTimeout(context.Background(), 40*time.Second)
	s.stop = stop
	s.stage, s.since = "the server", time.Now()
	ch := make(chan checksPartMsg, 16) // more than the stages: a stopped run never blocks
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		go func() {
			defer close(ch)
			deploy.CheckServer(ctx, &cfg, func(sofar []deploy.Finding, next string) {
				ch <- checksPartMsg{gen: gen, findings: sofar, next: next}
			})
		}()
		return waitChecks(ch)()
	})
}

func (s *reviewScreen) leave(*config.Config) {}

func (s *reviewScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case checksPartMsg:
		if m.gen != s.gen {
			return nil
		}
		if m.next != s.stage {
			s.stage, s.since = m.next, time.Now()
		}
		if m.findings != nil || m.next == "" {
			s.checks = m.findings
		}
		if m.next == "" {
			s.checking = false
			s.stop()
			return nil
		}
		return waitChecks(m.ch)
	case zoneMsg:
		s.zone, s.preview, s.toPrev = m, strings.Join(m, "\n"), true
		return nil
	case spinner.TickMsg:
		return spinning(s.checking, &s.spin, m)
	case tea.KeyPressMsg:
		key := m.String()
		if s.confirm { // only y deploys; anything else steps back
			s.confirm = false
			if key == "y" {
				return tea.Sequence(nav(1), func() tea.Msg { return startDeployMsg{deploy.Options{Action: deploy.ActionInstall}} })
			}
			return nil
		}
		switch key {
		case "enter", "d":
			if len(s.missing) == 0 {
				s.confirm, s.scroll = true, 0
			}
			return nil
		case "up", "k":
			s.scroll = max(0, s.scroll-1)
		case "down", "j":
			s.scroll++
		case "home":
			s.scroll = 0
		case "s":
			return tea.Sequence(nav(1), func() tea.Msg { return startDeployMsg{deploy.Options{Action: deploy.ActionSaveOnly}} })
		case "c":
			if s.checking { // stop them: what's found so far stays
				s.gen++
				s.checking, s.stage = false, "stopped"
				s.stop()
				return nil
			}
			return s.runChecks()
		case "v":
			s.verbose = !s.verbose
			return nil
		case "x":
			if s.comparable() {
				s.showDiff, s.zone, s.toPrev = !s.showDiff, nil, true
				s.setPreview()
			}
			return nil
		case "z":
			if s.zone != nil {
				s.zone, s.toPrev = nil, true
				s.setPreview()
				return nil
			}
			cfg := *s.cfg.Clone()
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
				defer cancel()
				return zoneMsg(deploy.ZoneRecords(ctx, &cfg))
			}
		}
	}
	return nil
}

// confirmLines say what pressing y will do.
func (s *reviewScreen) confirmLines(w int) []string {
	c := s.cfg
	where := "this machine"
	if c.Target.Mode == "ssh" {
		where = c.Target.User + "@" + c.Target.Host
	}
	what := sWarn.Render("Install Matrix on "+where+"?") + "\n" +
		sSub.Render("A first install usually takes 10 to 30 minutes. interzone downloads the playbook and its roles, then sets up Docker and every service there.")
	if c.Installed() {
		what = sWarn.Render("Update "+c.Domain+" on "+where+"?") + "\n" +
			sSub.Render("Services restart as they're updated, so the server is unreachable for a minute or two. It usually takes 5 to 15 minutes.")
	}
	var lines []string // between what it does and the keys
	switch {
	case s.imported:
		lines = append(lines, sMuted.Render(fmt.Sprintf("vars.yml: %d variable(s) differ from the imported one.", len(s.changes))))
	case s.last != nil:
		a, r := diffChanges(s.diff)
		lines = append(lines, sMuted.Render(fmt.Sprintf("vars.yml: %d line(s) added, %d removed since the last deploy.", a, r)))
	}
	var failed []string
	for _, f := range s.checks {
		if f.Level == deploy.Fail {
			failed = append(failed, f.Name)
		}
	}
	if len(failed) > 0 {
		lines = append(lines, sBad.Render(fmt.Sprintf("✗ %d check(s) failed: %s. The deploy may fail too.", len(failed), strings.Join(failed, ", "))))
	}
	if s.checking || s.stage == "stopped" {
		lines = append(lines, sWarn.Render("! The checks haven't finished."))
	}
	if len(lines) > 0 {
		lines = append([]string{""}, lines...)
	}
	lines = append(append([]string{what}, lines...), "", keyLink("y")+sMuted.Render(" deploy now   ")+keyLink("esc")+sMuted.Render(" not yet"))
	for i, l := range lines {
		lines[i] = lipgloss.NewStyle().Width(min(w, maxFormWidth) - 6).Render(l)
	}
	return lines
}

func (s *reviewScreen) view(w, h int) string {
	c := s.cfg
	n := 0
	for _, comp := range catalog.Components {
		if c.Enabled(comp) {
			n++
		}
	}
	where := "this machine"
	if c.Target.Mode == "ssh" {
		where = c.Target.User + "@" + c.Target.Host
	}
	kv := func(icon, k, v string) string {
		return sPink.Render(icon) + "  " + lipgloss.NewStyle().Width(14).Render(sMuted.Render(k)) + sTitle.Render(v)
	}
	summary := []string{
		kv("◎", "Domain", c.Domain),
		kv("◆", "Homeserver", homeserverName(c.Homeserver)),
		kv("⌂", "Install on", where),
		kv("▦", "Components", fmt.Sprint(n)),
		kv("≈", "Needs about", estimate(c)),
		kv("◈", "Certificates", sslLabels[indexOf(sslModes, c.SSL.Mode)]),
		kv("⇩", "Images from", map[bool]string{true: c.Sources.RegistryPrefix, false: "upstream registries"}[c.Sources.UseRegistry]),
	}

	wide := w >= 110
	lw := w
	if wide {
		lw = w * 3 / 5
	}

	gap := []string{""}
	cw := min(lw, 72) // the cards' width
	var status []string
	tone := color.Color(cMint)
	if len(s.missing) > 0 {
		tone = cRed
		status = append(status, sBad.Render(fmt.Sprintf("✗ %d required setting(s) missing. Go back with esc:", len(s.missing))))
		for i, m := range s.missing {
			if i == 5 {
				status = append(status, sMuted.Render(fmt.Sprintf("  …and %d more", len(s.missing)-5)))
				break
			}
			status = append(status, sBad.Render("  • ")+m)
		}
	} else if deploy.Worst(s.checks) == deploy.Fail {
		tone = cAmber
		status = append(status, sWarn.Render("! Settings are complete, but some checks below failed."))
	} else {
		status = append(status, sGood.Render("✓ Ready to deploy."))
	}
	for i, l := range status { // wrapped, as the card cuts long lines
		status[i] = lipgloss.NewStyle().Width(cw - 4).Render(l)
	}
	status = []string{card("", strings.Split(strings.Join(status, "\n"), "\n"), cw, 0, tone)}
	if s.confirm {
		status = []string{confirmView(lw, s.confirmLines(lw)...)}
	}
	status = append(status, gap...)
	status = append(status, s.checksView(lw-2)...)
	status = append(append(status, gap...), portsView(s.cfg, lw-2)...)
	summary = []string{card("", summary, cw, 0, cFaint)}

	left := lipgloss.JoinVertical(lipgloss.Left, append(summary, append(gap, status...)...)...)
	if s.confirm {
		left = lipgloss.JoinVertical(lipgloss.Left, append(status, append(gap, summary...)...)...)
	}
	var page string
	at := 0 // where the preview starts
	if wide {
		right := sPanel.Width(w - lw).Render(s.previewTitle() + "\n\n" + s.preview)
		page = lipgloss.JoinHorizontal(lipgloss.Top, lipgloss.NewStyle().Width(lw).Render(left), right)
	} else {
		at = lipgloss.Height(left) + 1
		page = left + "\n\n" + sPanel.Width(w).Render(s.previewTitle()+"\n"+lipgloss.NewStyle().MaxWidth(w-4).Render(s.preview))
	}
	if s.toPrev {
		s.scroll, s.toPrev = at, false
	}
	return scrolled(page, &s.scroll, h)
}

// checksView lists the pre-deploy checks. Passed server checks collapse
// into one line unless details are on; problems are always spelled out.
func (s *reviewScreen) checksView(w int) []string {
	head := rule("Pre-deploy checks", min(w, 72))
	if s.stage == "stopped" {
		head = sSection.Render("Pre-deploy checks") + sWarn.Render("  stopped before the end; ") + keyLink("c") + sMuted.Render(" checks again")
	}
	if s.checking {
		sep := "  "
		if w < 60 {
			sep = "\n"
		}
		head = sSection.Render("Pre-deploy checks") + sep + s.spin.View() +
			sMuted.Render(fmt.Sprintf(" checking %s… %ds  ", s.stage, int(time.Since(s.since).Seconds()))) + keyLink("c") + sMuted.Render(" stop")
	}
	lines := []string{head, ""}
	return append(lines, findingsLines(s.cfg, s.checks, s.verbose, w)...)
}

// findingsLines lists checks by group, passed ones collapsed unless
// verbose; nil checks list the hostnames still to check.
func findingsLines(c *config.Config, checks []deploy.Finding, verbose bool, w int) []string {
	var lines []string
	on := c.HostServices()
	svcW := 0
	for _, svc := range on {
		svcW = max(svcW, lipgloss.Width(svc)+2)
	}
	svcW = min(svcW, max(12, w/4))
	service := func(host string) string {
		if w < 60 {
			return sMuted.Render(on[host]) + "\n     " // its own line on a phone
		}
		return lipgloss.NewStyle().Width(svcW).Render(sMuted.Render(truncate(on[host], svcW-2)))
	}
	if checks == nil {
		for _, r := range c.DNSRecords() {
			lines = append(lines, sFaint.Render("  ○  ")+service(r)+r)
		}
		return lines
	}
	nameW, dnsW := 18, 18
	for _, f := range checks {
		if f.Group == "DNS" {
			dnsW = max(dnsW, min(34, len(f.Name)+2))
		}
	}
	collapsed := map[string]string{"Server": "%d server checks passed", "Ports": "%d ports get through", "Federation": "%d federation checks passed", "Clients": "%d app checks passed", "Certificates": "%d certificates good", "Censorship": "%d hostnames not seen blocked"}
	for _, g := range []string{"Server", "DNS", "Ports", "Federation", "Clients", "Certificates", "Censorship"} {
		passed := 0
		var rows []string
		for _, f := range checks {
			if f.Group != g {
				continue
			}
			if f.Level == deploy.Pass && !verbose && collapsed[g] != "" {
				passed++
				continue
			}
			if f.Service != "" && g == "Ports" {
				f.Detail = f.Service + ": " + f.Detail
			}
			nw := nameW
			if g == "DNS" {
				nw = dnsW
			}
			name := lipgloss.NewStyle().Width(nw).Render(sTitle.Render(truncate(f.Name, nw-2)))
			if w < 60 { // the detail goes under the name
				name = sTitle.Render(f.Name)
			}
			if g == "DNS" {
				name = service(f.Name) + name
			}
			rows = append(rows, findingRow(f, name, w, false))
		}
		if passed > 0 {
			rows = append([]string{"  " + sGood.Render("✓") + "  " + sMuted.Render(fmt.Sprintf(collapsed[g], passed)) + sFaint.Render("  (v for details)")}, rows...)
		}
		lines = append(lines, rows...)
	}
	return lines
}

// findingRow is a check's line: its icon, its name as the caller laid it
// out, and its detail, beside the name or, below 60 columns, under it.
// Passed checks get one line unless full.
func findingRow(f deploy.Finding, name string, w int, full bool) string {
	icon, style := sGood.Render("✓"), sMuted
	switch f.Level {
	case deploy.Warn:
		icon, style = sWarn.Render("!"), sWarn
	case deploy.Fail:
		icon, style = sBad.Render("✗"), sBad
	}
	if w < 60 {
		detail := style.Width(max(16, w-5)).Render(f.Detail)
		return "  " + icon + "  " + name + "\n     " + strings.ReplaceAll(detail, "\n", "\n     ")
	}
	pad := 5 + lipgloss.Width(name)
	detail := style.Width(max(16, w-pad)).Render(f.Detail)
	if f.Level == deploy.Pass && !full {
		detail = style.Render(truncate(f.Detail, max(8, w-pad)))
	}
	return "  " + icon + "  " + name + strings.ReplaceAll(detail, "\n", "\n"+strings.Repeat(" ", pad))
}

// dryRunLines list what an update would change on the server.
func dryRunLines(res *deploy.Result) []string {
	var lines []string
	if len(res.WouldChange) == 0 {
		lines = append(lines, sGood.Render("✓ Nothing on the server would change."))
	} else {
		lines = append(lines, sTitle.Render(fmt.Sprintf("%d task(s) would change something:", len(res.WouldChange))))
		for i, t := range res.WouldChange {
			if i == 25 {
				lines = append(lines, sFaint.Render(fmt.Sprintf("  …and %d more (see the output above)", len(res.WouldChange)-i)))
				break
			}
			lines = append(lines, sMuted.Render("  • "+t))
		}
	}
	if res.StoppedAt != "" {
		lines = append(lines, "", sWarn.Render("! Check mode couldn't get past "+res.StoppedAt+", so the tasks after it weren't checked."))
	}
	return append(lines, "", sMuted.Render("Nothing was changed, and your playbook copy wasn't updated. Updates › enter updates for real."))
}

// portsView lists the ports a firewall in front of the server must let in
// for the components turned on.
func portsView(c *config.Config, w int) []string {
	lines := []string{rule("Ports a firewall in front must let in", min(w, 72))}
	ports := c.Ports()
	fw, pw := 0, 0
	for _, p := range ports {
		fw, pw = max(fw, len(p.For)+2), max(pw, len(p.String()))
	}
	for _, p := range ports {
		if w < 60 || 2+fw+pw > w { // the ports go under the name
			lines = append(lines, "  "+sTitle.Render(p.For), "    "+sMuted.Render(p.String()))
			continue
		}
		lines = append(lines, "  "+lipgloss.NewStyle().Width(fw).Render(sTitle.Render(p.For))+sMuted.Render(p.String()))
	}
	return lines
}

func indexOf(xs []string, v string) int {
	for i, x := range xs {
		if x == v {
			return i
		}
	}
	return 0
}

var yamlKey = regexp.MustCompile(`^(\s*-?\s*)([A-Za-z0-9_.]+)(:)(.*)$`)

// secretVar reports whether a vars.yml variable holds a secret, which is
// shown masked.
func secretVar(name, val string) bool {
	return strings.Contains(name, "password") || strings.Contains(name, "secret") || strings.Contains(name, "token") ||
		strings.Contains(name, "passphrase") || strings.Contains(name, "key") && len(strings.TrimSpace(val)) > 30
}

// maskLine hides the value of a "name: value" line that holds a secret.
func maskLine(l string) string {
	if m := yamlKey.FindStringSubmatch(l); m != nil && secretVar(m[2], m[4]) && strings.TrimSpace(m[4]) != "" {
		return m[1] + m[2] + m[3] + " ••••••••"
	}
	return l
}

func highlightYAML(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		switch {
		case strings.HasPrefix(t, "# ──"):
			lines[i] = sPink.Render(l)
		case strings.HasPrefix(t, "#"):
			lines[i] = sMuted.Render(l)
		default:
			if m := yamlKey.FindStringSubmatch(l); m != nil {
				val := m[4]
				vs := lipgloss.NewStyle().Foreground(cText)
				if secretVar(m[2], val) {
					val = " " + sFaint.Render("••••••••")
				} else if strings.TrimSpace(val) == "true" {
					vs = sGood
				} else if strings.TrimSpace(val) == "false" {
					vs = sBad
				}
				lines[i] = m[1] + sAccent.Render(m[2]) + sFaint.Render(m[3]) + vs.Render(val)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// ── Deploy ─────────────────────────────────────────────────────────

type deployEventMsg struct {
	ev deploy.Event
	ok bool
}

// A run goes on while another screen shows, so its events and ticks are
// the Deploy screen's wherever they arrive.
func (deployEventMsg) owner() string { return "Deploy" }
func (tickMsg) owner() string        { return "Deploy" }

type stepState int

const (
	pending stepState = iota
	active
	done
	skipped
	failed
	warned
)

type deployScreen struct {
	cfg      *config.Config
	opts     deploy.Options
	running  bool
	shown    bool // the Deploy screen is the one showing
	unseen   bool // a run ended while another screen showed
	finished bool
	err      error
	result   *deploy.Result
	cancel   context.CancelFunc
	events   <-chan deploy.Event

	plan    []deploy.Step
	states  map[deploy.Step]stepState
	task    string
	tasks   int
	fails   int
	lastErr string // message of the most recent failed task
	metro   metro  // the roles reached, as a subway map (deploymap.go)
	started time.Time
	elapsed time.Duration

	fromManage bool      // started from Manage or one of its tools
	backAt     time.Time // when a finished quick action returns to Manage; zero: stay

	log     []string
	logFile *os.File
	vp      viewport.Model
	follow  bool
	spin    spinner.Model
}

func newDeployScreen() *deployScreen {
	sp := spinner.New()
	sp.Spinner = spinner.Points
	sp.Style = sPink
	return &deployScreen{
		spin: sp,
		vp:   viewport.New(),
	}
}

var actionTitles = map[deploy.Action][3]string{ // running, done, failed
	deploy.ActionInstall:      {"Deploying…", "Your Matrix server is live ✨", "Deployment stopped"},
	deploy.ActionSaveOnly:     {"Writing configuration…", "Configuration saved", "Couldn't write the configuration"},
	deploy.ActionSelfCheck:    {"Checking services…", "Self-check finished", "Self-check couldn't run"},
	deploy.ActionRestart:      {"Restarting services…", "Services restarted", "Restart failed"},
	deploy.ActionRegister:     {"Registering the user…", "User registered", "Couldn't register the user"},
	deploy.ActionBulkUsers:    {"Creating the users…", "Users created", "Couldn't create the users"},
	deploy.ActionBackup:       {"Backing up…", "Backup saved", "Backup failed"},
	deploy.ActionLogs:         {"Fetching logs…", "Logs", "Couldn't fetch logs"},
	deploy.ActionImages:       {"Checking container images…", "Image check finished", "Couldn't check the images"},
	deploy.ActionRollback:     {"Rolling back…", "Rolled back", "Rollback stopped"},
	deploy.ActionSelfUpdate:   {"Updating interzone…", "interzone updated", "Couldn't update interzone"},
	deploy.ActionRestore:      {"Restoring the database…", "Database restored", "Restore stopped"},
	deploy.ActionSchedule:     {"Setting up scheduled backups…", "Scheduled backups set", "Couldn't set up scheduled backups"},
	deploy.ActionFetchBackups: {"Downloading backups…", "Backups downloaded", "Couldn't download the backups"},
	deploy.ActionBuddyFetch:   {"Getting the newest backup from your friend…", "Backup from your friend downloaded", "Couldn't get the backup from your friend"},
	deploy.ActionTestBackup:   {"Testing the backup…", "The backup works", "The backup test failed"},
	deploy.ActionMigrate:      {"Moving the server…", "Moved to the new server ✨", "The move stopped"},
	deploy.ActionUninstall:    {"Removing everything…", "Everything was removed", "The removal stopped"},
	deploy.ActionDisk:         {"Measuring the disk…", "Disk usage", "Couldn't measure the disk"},
	deploy.ActionAlerts:       {"Setting up alerts…", "Alerts set", "Couldn't set up alerts"},
	deploy.ActionDryRun:       {"Trying the update without changing anything…", "What the update would change", "The dry run stopped"},
}

func (s *deployScreen) name() string { return "Deploy" }
func (s *deployScreen) title() string {
	t := actionTitles[s.opts.Action]
	if s.opts.Action == deploy.ActionTags {
		t = [3]string{s.opts.Title + "…", s.opts.Title + ": done", s.opts.Title + ": stopped"}
	}
	switch {
	case s.running:
		return t[0]
	case s.err != nil:
		return t[2]
	case s.finished && s.result != nil && len(s.result.Problems) > 0 && s.opts.Action == deploy.ActionInstall:
		return "Installed, but some services aren't answering"
	case s.finished && s.result != nil && len(s.result.Problems) > 0:
		return "Self-check found problems"
	case s.finished:
		return t[1]
	}
	return "Deploy"
}
func (s *deployScreen) typing() bool    { return false }
func (s *deployScreen) animating() bool { return s.running }
func (s *deployScreen) keys() [][2]string {
	if s.running {
		return [][2]string{{"↑↓", "scroll log"}, {"end", "follow"}, {"ctrl+c", "abort"}}
	}
	return [][2]string{{"r", "run again"}, {"↑↓", "scroll log"}, {"q", "quit"}}
}

func (s *deployScreen) enter(c *config.Config) tea.Cmd {
	s.cfg, s.shown, s.unseen = c, true, false
	if s.running {
		return s.spin.Tick // its ticks stopped while another screen had them
	}
	return nil
}
func (s *deployScreen) leave(*config.Config) { s.shown = false }

func (s *deployScreen) abort() {
	if s.cancel != nil {
		s.cancel()
	}
	s.appendLog(sWarn.Render("aborting… (waiting for the current command to stop)"))
}

func (s *deployScreen) start(opts deploy.Options) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	s.cancel = cancel
	s.opts = opts
	s.running, s.finished, s.err, s.result = true, false, nil, nil
	s.backAt = time.Time{}
	s.plan = deploy.Plan(opts.Action)
	s.states = map[deploy.Step]stepState{}
	s.task, s.tasks, s.fails, s.lastErr = "", 0, 0, ""
	s.metro.reset()
	s.log = nil
	s.follow = true
	s.started = time.Now()
	s.elapsed = 0
	if s.logFile != nil {
		s.logFile.Close()
	}
	_ = os.MkdirAll(config.Dir(), 0o700)
	s.logFile, _ = os.OpenFile(s.logPath(), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	s.events = deploy.Start(ctx, s.cfg, opts)
	return tea.Batch(s.spin.Tick, s.wait(), tick())
}

func (s *deployScreen) logPath() string { return filepath.Join(config.Dir(), "last-deploy.log") }

func (s *deployScreen) wait() tea.Cmd {
	ch := s.events
	return func() tea.Msg {
		ev, ok := <-ch
		return deployEventMsg{ev, ok}
	}
}

type tickMsg struct{}

// autoBackMsg asks the app to leave the Deploy screen after a quick action
// went fine; text is the toast to show.
type autoBackMsg struct{ text string }

// autoBackActions are the actions whose outcome a one-line toast tells in
// full, so their result screen needn't wait for esc. The rest show
// something to read (a password, logs, problems) or are rare and big.
var autoBackActions = map[deploy.Action]bool{
	deploy.ActionInstall: true, deploy.ActionSelfCheck: true, deploy.ActionRestart: true,
	deploy.ActionImages: true, deploy.ActionSchedule: true,
}

const autoBackDelay = 4 * time.Second

func tick() tea.Cmd { return tea.Tick(time.Second, func(time.Time) tea.Msg { return tickMsg{} }) }

func (s *deployScreen) appendLog(line string) {
	s.log = append(s.log, line)
	if len(s.log) > 5000 {
		s.log = s.log[len(s.log)-4000:]
	}
}

func (s *deployScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case startDeployMsg:
		if s.running {
			return nil // one run at a time; the app says so
		}
		return s.start(m.opts)
	case tickMsg:
		if s.running {
			s.elapsed = time.Since(s.started)
			return tick()
		}
		if !s.backAt.IsZero() {
			if time.Now().Before(s.backAt) {
				return tick()
			}
			s.backAt = time.Time{}
			text := actionTitles[s.opts.Action][1]
			return func() tea.Msg { return autoBackMsg{text} }
		}
	case spinner.TickMsg:
		return spinning(s.running, &s.spin, m)
	case deployEventMsg:
		if !m.ok {
			s.running = false
			s.metro.end()
			s.unseen = !s.shown // the drawer tells how it ended
			return nil
		}
		s.handle(m.ev)
		return s.wait()
	case tea.KeyPressMsg:
		s.backAt = time.Time{} // any key stays on the result
		switch m.String() {
		case "r":
			if !s.running && s.plan != nil {
				return s.start(s.opts)
			}
		case "end", "G":
			s.follow = true
			s.vp.GotoBottom()
			return nil
		case "up", "k", "pgup", "home":
			s.follow = false
		}
	}
	var cmd tea.Cmd
	s.vp, cmd = s.vp.Update(msg)
	return cmd
}

func (s *deployScreen) finishActive(to stepState) {
	for st, v := range s.states {
		if v == active {
			s.states[st] = to
		}
	}
}

func (s *deployScreen) handle(ev deploy.Event) {
	if ev.Line != "" && s.logFile != nil {
		fmt.Fprintln(s.logFile, ev.Line)
	}
	switch {
	case ev.Plan != nil:
		s.plan = ev.Plan
		return
	case ev.Err != nil:
		s.err = ev.Err
		s.running = false
		s.metro.end()
		s.finishActive(failed)
		s.appendLog(sBad.Render("✗ " + ev.Err.Error()))
		return
	case ev.Done:
		s.finished = true
		s.running = false
		s.metro.end()
		s.result = ev.Result
		s.elapsed = time.Since(s.started)
		s.finishActive(done)
		noteRunTime(s.runKey(), s.elapsed)
		switch s.opts.Action {
		case deploy.ActionInstall, deploy.ActionMigrate:
			s.cfg.MarkDeployed() // from now on the setup keeps what can't change
			_ = s.cfg.Save()
		case deploy.ActionUninstall:
			s.cfg.Deployed = nil // nothing left to break
			_ = s.cfg.Save()
		}
		if s.fromManage && autoBackActions[s.opts.Action] && (s.result == nil || len(s.result.Problems) == 0) && s.fails == 0 {
			s.backAt = time.Now().Add(autoBackDelay)
		}
		return
	case ev.Sources != nil:
		s.cfg.Sources = *ev.Sources
		_ = s.cfg.Save()
		return
	case ev.Moved:
		// The data now lives on the new server: from here on it is the
		// server, even if a later step fails.
		s.cfg.Target = s.opts.NewTarget
		_ = s.cfg.Save()
		s.appendLog(sGood.Render("✓ /matrix is on the new server; it is now the saved target"))
		return
	case ev.Started:
		s.finishActive(done)
		s.states[ev.Step] = active
		return
	case ev.Warn:
		s.states[ev.Step] = warned
		return
	case ev.Skipped:
		s.states[ev.Step] = skipped
		return
	}
	if ev.Task != "" {
		s.task = ev.Task
		s.metro.arrive(ev.Task)
		if strings.HasPrefix(ev.Line, "TASK") {
			s.tasks++
		}
	}
	if ev.Failed {
		s.fails++
		s.lastErr = ev.Line
		if msg := deploy.FailureMessage("", ev.Line); msg != "" {
			s.lastErr = msg
		}
		s.metro.fail(s.task, s.lastErr)
	}
	s.appendLog(styleLogLine(ev.Line, ev.Failed))
}

func styleLogLine(l string, failed bool) string {
	switch {
	case failed:
		return sBad.Render(l)
	case strings.HasPrefix(l, "TASK"), strings.HasPrefix(l, "PLAY"), strings.HasPrefix(l, "RUNNING HANDLER"):
		return sAccent.Render(l)
	case strings.HasPrefix(l, "ok:"):
		return sGood.Render(l)
	case strings.HasPrefix(l, "changed:"):
		return sWarn.Render(l)
	case strings.HasPrefix(l, "skipping:"), strings.HasPrefix(l, "included:"):
		return sFaint.Render(l)
	case strings.HasPrefix(l, "$ "):
		return sPink.Render(l)
	}
	return sMuted.Render(l)
}

// stations are the steps as stops on a line w wide, the track solid as
// far as it's come, and while a step runs a car rolls in towards it.
func (s *deployScreen) stations(w int) string {
	n := len(s.plan)
	if n < 2 || w < 2*n {
		return ""
	}
	at := func(i int) int { return i * (w - 1) / (n - 1) }
	cells, styles := []rune(strings.Repeat("─", w)), make([]lipgloss.Style, w)
	reached := 0 // the track's solid up to here
	for i, st := range s.plan {
		if v := s.states[st]; v != pending && v != active {
			reached = at(i)
		}
	}
	for x := range cells {
		styles[x] = sFaint
		if x < reached {
			cells[x], styles[x] = '━', sGood
		}
	}
	for i, st := range s.plan {
		r, style := '○', sFaint
		switch s.states[st] {
		case done:
			r, style = '●', sGood
		case active:
			r, style = '◉', sPink
			if i > 0 && s.running { // the car, rolling in from the last stop
				from, to := at(i-1)+1, at(i)
				if to > from {
					x := from + int(animT())/2%(to-from)
					cells[x], styles[x] = '▸', sPink
				}
			}
		case skipped:
			r = '–'
		case failed:
			r, style = '✗', sBad
		case warned:
			r, style = '!', sWarn
		}
		cells[at(i)], styles[at(i)] = r, style
	}
	var b strings.Builder
	for x, r := range cells {
		b.WriteString(styles[x].Render(string(r)))
	}
	return b.String()
}

func (s *deployScreen) click(id string) (tea.Cmd, bool) {
	if role, ok := strings.CutPrefix(id, "metro:"); ok {
		s.metro.picked = role
		return nil, true
	}
	return nil, false
}

func (s *deployScreen) view(w, h int) string {
	if s.plan == nil {
		return sMuted.Render("Waiting to start…")
	}
	var steps []string
	for _, st := range s.plan {
		var icon string
		style := sMuted
		switch s.states[st] {
		case pending:
			icon = sFaint.Render("○")
			style = sFaint
		case active:
			icon = s.spin.View()
			style = sTitle
		case done:
			icon = sGood.Render("✓")
		case skipped:
			icon = sFaint.Render("–")
			style = sFaint
		case failed:
			icon = sBad.Render("✗")
			style = sBad
		case warned:
			icon = sWarn.Render("!")
			style = sWarn
		}
		steps = append(steps, icon+"  "+style.Render(st.String()))
	}
	sep := "\n"
	if h >= 30 {
		sep = "\n\n" // room to spare: space the steps out
	}
	narrow := w < 72 // the stats go above the steps instead of beside them
	if narrow {
		sep = "\n"
	}
	stepsCol := lipgloss.NewStyle().Width(36).Render(strings.Join(steps, sep))

	nDone := 0
	for _, st := range s.plan {
		if v := s.states[st]; v == done || v == skipped || v == warned {
			nDone++
		}
	}
	barW := max(10, w-40)
	if narrow {
		barW = max(10, w-2)
	}
	stats := []string{
		flowBar(float64(nDone)/float64(len(s.plan)), barW, s.running),
		s.stations(barW),
		"",
		sMuted.Render("elapsed  ") + sTitle.Render(s.elapsed.Round(time.Second).String()) + s.eta(),
		sMuted.Render("tasks    ") + sTitle.Render(fmt.Sprint(s.tasks)),
	}
	if s.fails > 0 {
		stats = append(stats, sMuted.Render("errors   ")+sBad.Render(fmt.Sprint(s.fails)))
	}
	if s.task != "" && s.running {
		stats = append(stats, "", sPink.Render("▸ ")+truncate(s.task, w-44))
		if narrow {
			stats[len(stats)-1] = sPink.Render("▸ ") + truncate(s.task, w-4)
		}
	}
	top := lipgloss.JoinHorizontal(lipgloss.Top, stepsCol, "    ", strings.Join(stats, "\n"))
	if narrow {
		top = strings.Join(stats, "\n") + "\n\n" + stepsCol
	}

	var result string
	if s.finished || s.err != nil {
		result = s.resultView(w)
	}
	if !s.backAt.IsZero() {
		left := max(1, int(time.Until(s.backAt).Round(time.Second)/time.Second))
		result += "\n" + sMuted.Render(fmt.Sprintf("↩ back to Manage in %ds · any key stays here", left))
	}

	gaps := 1 // blank lines between the sections below
	if result != "" {
		gaps = 2
	}
	// The map, when the log keeps 8 lines beside it.
	room := h - lipgloss.Height(top) - lipgloss.Height(result) - gaps - 3 - 8 - 1
	var subway string
	if lines := s.metro.view(w, min(3, (room-2)/2), s.running); len(lines) > 0 {
		subway = strings.Join(lines, "\n")
		gaps++
	}
	logH := max(3, h-lipgloss.Height(top)-lipgloss.Height(result)-gaps-3)
	if subway != "" {
		logH = max(3, logH-lipgloss.Height(subway))
	}
	s.vp.SetWidth(w - 4)
	s.vp.SetHeight(logH)
	lines := make([]string, len(s.log))
	for i, l := range s.log {
		lines[i] = truncateANSI(l, w-4)
	}
	s.vp.SetContent(strings.Join(lines, "\n"))
	if s.follow {
		s.vp.GotoBottom()
	}
	logBox := sPanel.Width(w).Render(s.vp.View())

	parts := []string{top}
	if subway != "" {
		parts = append(parts, subway)
	}
	if result != "" {
		parts = append(parts, result)
	}
	parts = append(parts, logBox)
	return strings.Join(parts, "\n\n")
}

func (s *deployScreen) resultView(w int) string {
	c := s.cfg
	panel := func(color color.Color, lines ...string) string {
		return sPanel.BorderForeground(color).Width(w).Render(strings.Join(lines, "\n"))
	}
	if s.err != nil {
		hint := "Fix the problem (esc goes back) and press "
		lines := []string{sBad.Render("✗ " + s.err.Error())}
		if s.lastErr != "" {
			lines = append(lines, sMuted.Render(truncate(s.lastErr, 3*(w-6))))
		}
		return panel(cRed, append(lines,
			sMuted.Render("Full log: ")+s.logPath(),
			sMuted.Render(hint)+keyLink("r")+sMuted.Render(" to try again."))...)
	}
	res := s.result
	if res == nil {
		res = &deploy.Result{}
	}
	switch s.opts.Action {
	case deploy.ActionSaveOnly:
		inv := filepath.Join(c.PlaybookDir, "inventory")
		return panel(cMint,
			sGood.Render("✓ Files written to ")+inv,
			sMuted.Render("Deploy later with: ")+sTitle.Render("cd "+tildePath(c.PlaybookDir)+" && ansible-playbook -i inventory/hosts setup.yml --tags=install-all,ensure-matrix-users-created,start"))
	case deploy.ActionSelfCheck:
		color := color.Color(cMint)
		if len(res.Problems) > 0 {
			color = cAmber
		}
		return panel(color, checkSummary(res))
	case deploy.ActionRestart:
		return panel(cMint, sGood.Render("✓ Every service was restarted in "+s.elapsed.Round(time.Second).String()+"."))
	case deploy.ActionRegister:
		return panel(cMint,
			sGood.Render("✓ Registered ")+sTitle.Render("@"+s.opts.User.Name+":"+c.Domain),
			sMuted.Render("Password  ")+sTitle.Render(s.opts.User.Password)+sMuted.Render("   (shown once; it isn't saved)"))
	case deploy.ActionBulkUsers:
		return panel(cMint,
			sGood.Render(fmt.Sprintf("✓ %d users created on %s", len(s.opts.Users), c.Domain)),
			sMuted.Render("Their passwords are in ")+sTitle.Render(tildePath(s.opts.Output))+sMuted.Render("; hand them out, then delete it."),
			sMuted.Render("Accounts that already existed kept their own passwords."))
	case deploy.ActionBackup:
		return panel(cMint,
			sGood.Render("✓ Database dump saved to ")+sTitle.Render(res.File),
			sMuted.Render("Restore it from Manage › Restore a backup."))
	case deploy.ActionImages:
		if len(res.MissingImages) == 0 {
			return panel(cMint, sGood.Render(fmt.Sprintf("✓ All %d images can be pulled.", len(res.Images))))
		}
		return panel(cAmber, imageSummary(res, w)...)
	case deploy.ActionSelfUpdate:
		if res.File == "" {
			return panel(cMint, sGood.Render("✓ interzone "+res.Version+" is the newest release."))
		}
		return panel(cMint, sGood.Render("✓ Installed interzone ")+sTitle.Render(res.Version)+sGood.Render(" to ")+sTitle.Render(res.File),
			sMuted.Render("Quit (q) and start interzone again to use it."))
	case deploy.ActionRestore:
		return panel(cMint, sGood.Render("✓ The database of "+c.Domain+" was restored from ")+sTitle.Render(filepath.Base(s.opts.Backup)),
			sMuted.Render("The database as it was just before is in "+tildePath(deploy.BackupDir())+"; every service was started again."))
	case deploy.ActionSchedule:
		if !c.Backups.Enabled {
			return panel(cMint, sGood.Render("✓ Scheduled backups are off."),
				sMuted.Render("Dumps already on the server stay in "+deploy.ServerBackupDir+"."))
		}
		return panel(cMint, sGood.Render("✓ The server backs up its database ")+sTitle.Render(c.Backups.When)+
			sGood.Render(fmt.Sprintf(", keeping %d.", c.Backups.Keep)),
			sMuted.Render("Dumps go to "+deploy.ServerBackupDir+"; download them from Manage › Restore with d."))
	case deploy.ActionDryRun:
		return panel(cMint, dryRunLines(res)...)
	case deploy.ActionAlerts:
		if !c.Alerts.Enabled {
			return panel(cMint, sGood.Render("✓ Alerts are off; the server no longer checks itself."))
		}
		return panel(cMint, sGood.Render("✓ The server checks itself ")+sTitle.Render(c.Alerts.Every)+sGood.Render(" and a test message was sent."),
			sMuted.Render("If it didn't arrive, check the address on Manage › Alerts."))
	case deploy.ActionFetchBackups, deploy.ActionBuddyFetch:
		n := len(deploy.ListBackups(c.Domain))
		return panel(cMint, sGood.Render("✓ The server's backups are in ")+sTitle.Render(res.File),
			sMuted.Render(fmt.Sprintf("%d backup(s) of %s on this computer now.", n, c.Domain)))
	case deploy.ActionTestBackup:
		t := res.Tested
		if t == nil {
			t = &deploy.BackupTest{}
		}
		held := fmt.Sprintf("%s, %s", plural(t.Databases, "database"), plural(t.Tables, "table"))
		if t.Users >= 0 {
			held = fmt.Sprintf("%s, %s", plural(t.Users, "account"), plural(t.Rooms, "room")) + " in " + held
		}
		return panel(cMint, sGood.Render("✓ ")+sTitle.Render(t.File)+sGood.Render(" restores in "+t.Took.Round(time.Second).String()+"."),
			sMuted.Render("It holds "+held+". The copy it was restored into is deleted; your database wasn't touched."))
	case deploy.ActionLogs:
		return ""
	case deploy.ActionDisk:
		return panel(cMint, sGood.Render("✓ What uses the disk is in the output above."),
			sMuted.Render("Manage › Disk space removes unused Docker data, or deletes old media from other servers."))
	case deploy.ActionTags:
		return panel(cMint, sGood.Render("✓ Done in "+s.elapsed.Round(time.Second).String()+"."),
			sMuted.Render("The full output is above and in ")+s.logPath())
	case deploy.ActionUninstall:
		return panel(cMint, sGood.Render("✓ The Matrix services, their images and /matrix are gone from the server."),
			sMuted.Render("Docker and the matrix-* Docker networks stay. interzone keeps your answers: Manage › Update the server installs it all again."))
	}

	scheme := "https://"
	if c.SSL.Mode == "none" {
		scheme = "http://"
	}
	lines := []string{sGood.Render("✓ Done in " + s.elapsed.Round(time.Second).String())}
	switch s.opts.Action {
	case deploy.ActionRollback:
		if pin := c.PinnedCommit; pin != "" {
			lines = append(lines, sWarn.Render("The playbook is held at "+pin[:min(10, len(pin))]+"; Manage › Update the server releases it."))
		}
	case deploy.ActionMigrate:
		lines = append(lines,
			sWarn.Render("Point these DNS records at the new server now: ")+sTitle.Render(hostList(c)),
			sMuted.Render("The old server's Matrix services are stopped and disabled; its /matrix stays until you delete it."))
	}
	lines = append(lines, sMuted.Render("Homeserver  ")+sTitle.Render(scheme+c.ClientHost()))
	if c.Components["element"] {
		lines = append(lines, sMuted.Render("Element     ")+sTitle.Render(scheme+"element."+c.Domain))
	}
	switch c.Homeserver {
	case "synapse", "dendrite":
		lines = append(lines, sMuted.Render("Admin       ")+sTitle.Render("@"+c.AdminUser+":"+c.Domain)+sMuted.Render("  (password saved in "+tildePath(config.Dir())+")"))
		if c.RegistrationOpen() {
			lines = append(lines, sMuted.Render("Sign-up     ")+sTitle.Render(c.SignupToken)+sMuted.Render("  (share this token; close sign-up from Manage)"))
		}
	case "continuwuity", "tuwunel":
		if c.RegistrationOpen() {
			lines = append(lines, sMuted.Render("Register your first account with token ")+sTitle.Render(c.AdminPassword)+sMuted.Render(", then close registration from Manage."))
		}
	case "conduit":
		if c.RegistrationOpen() {
			lines = append(lines, sWarn.Render("Registration is open: create your account now, then close it from Manage."))
		}
	}
	if c.SSL.Mode == "selfsigned" {
		lines = append(lines, sWarn.Render("Self-signed certificate: import "+tildePath(filepath.Join(config.Dir(), "ssl", c.Domain, "cert.pem"))+" on your devices."))
	}
	if len(res.MissingImages) > 0 {
		lines = append(lines, "")
		lines = append(lines, imageSummary(res, w)...)
	}
	if len(res.Passed) > 0 || len(res.Problems) > 0 {
		lines = append(lines, "", checkSummary(res))
	}
	color := color.Color(cMint)
	if len(res.Problems) > 0 || len(res.MissingImages) > 0 {
		color = cAmber
	}
	return panel(color, lines...)
}

// checkSummary lists self-check results: what answered and what didn't.
func checkSummary(res *deploy.Result) string {
	var lines []string
	if len(res.Passed) > 0 {
		lines = append(lines, sGood.Render("✓ Working: ")+sMuted.Render(strings.Join(res.Passed, ", ")))
	}
	for _, p := range res.Problems {
		lines = append(lines, sBad.Render("✗ ")+p)
	}
	if len(res.Problems) > 0 {
		lines = append(lines, sFaint.Render("The self-check stops at the first failure; fix it and run it again from Manage."))
	} else if len(res.Passed) == 0 {
		lines = append(lines, sMuted.Render("Nothing to check for the enabled services."))
	}
	return strings.Join(lines, "\n")
}

// imageSummary lists the images the registries couldn't serve.
func imageSummary(res *deploy.Result, w int) []string {
	lines := []string{sWarn.Render(fmt.Sprintf("! %d of %d images can't be pulled:", len(res.MissingImages), len(res.MissingImages)+len(res.Images)))}
	for i, m := range res.MissingImages {
		if i == 8 {
			lines = append(lines, sFaint.Render(fmt.Sprintf("  …and %d more (see the log)", len(res.MissingImages)-i)))
			break
		}
		lines = append(lines, sMuted.Render("  "+truncate(m, w-8)))
	}
	return append(lines, sMuted.Render("Copy them into your registry mirror, or switch the container registry in the setup."))
}

// hostList is the DNS records with what each serves, for a sentence:
// "Synapse: matrix.example.org; Element Web: element.example.org".
func hostList(c *config.Config) string {
	on := c.HostServices()
	var parts []string
	for _, h := range c.DNSRecords() {
		if on[h] != "" {
			h = on[h] + ": " + h
		}
		parts = append(parts, h)
	}
	return strings.Join(parts, "; ")
}

// ── How long a run usually takes here ──

// runKey is which kind of run this is, for its usual time.
func (s *deployScreen) runKey() string { return fmt.Sprint(s.opts.Action) + " " + s.opts.Tags }

// noteRunTime keeps a good run's time, the last five of each kind, per server.
func noteRunTime(key string, d time.Duration) {
	times, _, _ := loadCache[map[string][]time.Duration]("run-times")
	if times == nil {
		times = map[string][]time.Duration{}
	}
	times[key] = append(times[key], d.Round(time.Second))
	times[key] = times[key][max(0, len(times[key])-5):]
	saveCache("run-times", times)
}

// usualRunTime is the middle of the kind's last runs here, 0 before any.
func usualRunTime(key string) time.Duration {
	times, _, _ := loadCache[map[string][]time.Duration]("run-times")
	ts := slices.Clone(times[key])
	if len(ts) == 0 {
		return 0
	}
	slices.Sort(ts)
	return ts[len(ts)/2]
}

// eta is, beside a running run's elapsed time, how long it usually takes
// on this server and about how long is left.
func (s *deployScreen) eta() string {
	u := usualRunTime(s.runKey())
	if u == 0 || !s.running {
		return ""
	}
	out := sMuted.Render(fmt.Sprintf("   usually %dm %02ds here", int(u.Minutes()), int(u.Seconds())%60))
	switch left := u - s.elapsed; {
	case left > 30*time.Second:
		out += sMuted.Render(" · about ") + sTitle.Render(fmt.Sprintf("%d min", max(1, int(left.Round(time.Minute).Minutes())))) + sMuted.Render(" left")
	case left > 0:
		out += sMuted.Render(" · nearly done")
	default:
		out += sWarn.Render(" · longer than usual")
	}
	return out
}
