package ui

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
	"interzone/internal/logx"
)

// The help bundle: what someone helping needs to see what's wrong, in a
// zip to send them, with names, addresses and secrets taken out:
// interzone's version and system, the server's setup in outline, its last
// known state, the log and the changes that failed.

type redactor struct{ repl *strings.Replacer }

var (
	reMXID   = regexp.MustCompile(`@[A-Za-z0-9._=\-/+]+:[A-Za-z0-9.\-]+(:\d+)?`)
	reEmail  = regexp.MustCompile(`[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`)
	reIPv4   = regexp.MustCompile(`\b(\d{1,3}\.){3}\d{1,3}\b`)
	reIPv6   = regexp.MustCompile(`\b([0-9A-Fa-f]{1,4}:){4,7}[0-9A-Fa-f]{1,4}\b|[0-9A-Fa-f:]*::[0-9A-Fa-f:]*[0-9A-Fa-f]`)
	reSecret = regexp.MustCompile(`\b[A-Za-z0-9_\-+/]{24,}={0,2}`)
	reHex    = regexp.MustCompile(`^[0-9a-f]+$`)
)

// newRedactor takes out c's secrets, and every saved server's name,
// domain, host and login.
func newRedactor(c *config.Config) *redactor {
	var pairs []string
	add := func(s, as string) {
		if len(strings.TrimSpace(s)) >= 3 && !slices.Contains(pairs, s) {
			pairs = append(pairs, s, as)
		}
	}
	for _, s := range []string{c.AdminPassword, c.AdminToken, c.APIToken, c.SignupToken, c.GenericSecret, c.PostgresPassword,
		c.BuddyKey, c.Target.BecomePass, c.Alerts.Token} {
		add(s, "<secret>")
	}
	add(c.AdminUser, "<admin>")
	add(c.Target.Host, "<host>")
	add(c.Target.User, "<login>")
	add(c.Domain, "<domain>")
	for i, p := range config.Profiles() {
		add(p.Domain, fmt.Sprintf("<domain%d>", i+1))
		add(p.Name, fmt.Sprintf("<server%d>", i+1))
	}
	if home, err := os.UserHomeDir(); err == nil {
		add(home, "~")
	}
	// Longest first, so a domain inside a longer one goes with it.
	idx := make([]int, len(pairs)/2)
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool { return len(pairs[2*idx[a]]) > len(pairs[2*idx[b]]) })
	var sorted []string
	for _, i := range idx {
		sorted = append(sorted, pairs[2*i], pairs[2*i+1])
	}
	return &redactor{repl: strings.NewReplacer(sorted...)}
}

func (r *redactor) clean(s string) string {
	s = reMXID.ReplaceAllString(s, "@<user>") // before the domain goes, so the ID still looks like one
	s = reEmail.ReplaceAllString(s, "<email>")
	s = r.repl.Replace(s)
	s = reIPv6.ReplaceAllString(s, "<ip>")
	s = reIPv4.ReplaceAllString(s, "<ip>")
	return reSecret.ReplaceAllStringFunc(s, func(m string) string {
		if reHex.MatchString(m) { // commits and hashes say which version, not who
			return m
		}
		return "<secret>"
	})
}

// helpBundle writes the zip into dir and says where.
func helpBundle(c *config.Config, dir string, now time.Time) (string, error) {
	r := newRedactor(c)
	path := filepath.Join(dir, "interzone-help-"+now.Format("2006-01-02-1504")+".zip")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	z := zip.NewWriter(f)
	put := func(name, body string) {
		if w, err := z.Create(name); err == nil {
			_, _ = w.Write([]byte(r.clean(body)))
		}
	}
	put("README.txt", `A help bundle from interzone, made `+now.Format(time.RFC1123)+`.

about.txt    interzone, this computer, and the server's setup in outline
server.txt   the server's state when interzone last looked
log.txt      interzone's log, newest first
failed.txt   changes that didn't work

Names, domains, hosts, logins, Matrix IDs, email and IP addresses,
passwords and tokens are replaced with <placeholders>. Look through it
before sending it anyway.
`)

	var b strings.Builder
	fmt.Fprintf(&b, "interzone %s on %s/%s\n\n", deploy.Version, runtime.GOOS, runtime.GOARCH)
	var comps []string
	for k, on := range c.Components {
		if on {
			comps = append(comps, k)
		}
	}
	sort.Strings(comps)
	mode := c.Target.Mode
	if c.APIOnly {
		mode = "admin API only"
	}
	fmt.Fprintf(&b, "homeserver   %s\nreached      %s\npreset       %s\nfederation   %v\nIPv6         %v\nsign-up      closed=%v open-with-token=%v\nMAS          %v\nbackups      %v\nalerts       %v\nplaybook     %s\ndeployed     %v\ncomponents   %s\n",
		c.Homeserver, mode, c.Preset, c.Federation, c.IPv6, c.CloseRegistration, c.Signup, c.UsesMAS(), c.Backups.Enabled, c.Alerts.Enabled,
		map[bool]string{true: "pinned at " + c.PinnedCommit, false: "latest"}[c.PinnedCommit != ""], c.Deployed != nil, strings.Join(comps, ", "))
	put("about.txt", b.String())

	b.Reset()
	if st, taken, ok := loadCache[deploy.ServerStatus]("status"); ok {
		fmt.Fprintf(&b, "as of %s\n\n%s · kernel %s · Docker %s\nload %.2f %.2f %.2f on %d CPUs · up %s\nmemory %d of %d MiB free · swap %d of %d MiB free\n\n",
			taken.UTC().Format(time.RFC3339), st.OS, st.Kernel, st.Docker, st.Load[0], st.Load[1], st.Load[2], st.CPUs, st.Uptime.Round(time.Minute),
			st.MemAvail>>20, st.MemTotal>>20, st.SwapFree>>20, st.SwapTotal>>20)
		for _, d := range st.Disks {
			fmt.Fprintf(&b, "disk %-16s %d of %d GiB used\n", d.Mount, d.Used>>30, d.Total>>30)
		}
		b.WriteString("\n")
		for _, ct := range st.Containers {
			fmt.Fprintf(&b, "%-40s %-10s %-24s restarts %d %s\n", ct.Name, ct.State, ct.Status, ct.Restarts, ct.Health)
		}
		b.WriteString("\n")
		for _, ce := range st.Certs {
			fmt.Fprintf(&b, "certificate %s: until %s, by %s %s\n", ce.Host, ce.NotAfter.Format("2006-01-02"), ce.Issuer, ce.Err)
		}
	} else {
		b.WriteString("interzone hasn't read the server's state yet: the Dashboard does.\n")
	}
	if units, _, ok := loadCache[[]string]("services"); ok {
		b.WriteString("\nservices: " + strings.Join(units, ", ") + "\n")
	}
	put("server.txt", b.String())

	b.Reset()
	for _, e := range logx.Read(3000) {
		fmt.Fprintf(&b, "%s %-5s %s %s", e.At.UTC().Format("2006-01-02 15:04:05"), e.Level, e.Server, e.Msg)
		for _, a := range e.Attrs {
			fmt.Fprintf(&b, " %s=%q", a[0], a[1])
		}
		b.WriteString("\n")
	}
	put("log.txt", b.String())

	b.Reset()
	audits, _ := deploy.ReadAudit(config.Active())
	for _, e := range audits {
		if e.Err != "" {
			fmt.Fprintf(&b, "%s via %s: %s\n  %s\n", e.At.UTC().Format("2006-01-02 15:04"), e.Via, e.What, e.Err)
		}
	}
	put("failed.txt", b.String())
	if err := z.Close(); err != nil {
		f.Close()
		return "", err
	}
	return path, f.Close()
}

func (s *logsScreen) bundle() tea.Cmd {
	c := s.cfg
	return func() tea.Msg {
		home, err := os.UserHomeDir()
		if err == nil {
			var path string
			if path, err = helpBundle(c, home, time.Now()); err == nil {
				return noteMsg("✓ saved the help bundle to " + path + ": look through it before sending it")
			}
		}
		return failNoteMsg("✗ the help bundle: " + err.Error())
	}
}
