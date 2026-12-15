package ui

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"charm.land/bubbles/v2/spinner"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"interzone/internal/catalog"
	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Welcome ────────────────────────────────────────────────────────

type welcomeScreen struct {
	loaded    bool
	installed bool // a previous run set up this server
	domain    string
	choice    int // 0: manage, 1: change the setup
	opened    bool
	from      int // animFrame when the title's burst began (noe.go)
}

func (s *welcomeScreen) name() string  { return "Welcome" }
func (s *welcomeScreen) title() string { return "" }
func (s *welcomeScreen) enter(c *config.Config) tea.Cmd {
	s.installed, s.domain = c.Installed(), c.Domain
	return nil
}
func (s *welcomeScreen) leave(*config.Config) { s.opened = false } // the burst again next time
func (s *welcomeScreen) typing() bool         { return false }
func (s *welcomeScreen) keys() [][2]string {
	if s.installed {
		return [][2]string{{"↑↓", "choose"}, {"enter", "continue"}, {"s", "servers"}, {"m", "mirrors"}}
	}
	return [][2]string{{"enter", "begin"}, {"i", "import a setup"}, {"s", "servers"}, {"m", "mirrors"}}
}
func (s *welcomeScreen) update(msg tea.Msg) tea.Cmd {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil
	}
	if s.opened && animFrame-s.from < noeLen() { // a key cuts the burst short
		s.from = animFrame - noeLen()
	}
	switch k.String() {
	case "up", "k", "down", "j", "tab", "shift+tab":
		s.choice = 1 - s.choice
	case "enter", "space":
		if s.installed && s.choice == 0 {
			return func() tea.Msg { return gotoMsg("Manage") }
		}
		return nav(1)
	case "s":
		return func() tea.Msg { return gotoMsg("Servers") }
	case "m":
		return func() tea.Msg { return gotoMsg("Mirrors") }
	case "i":
		return tea.Sequence(func() tea.Msg { return gotoMsg("Servers") }, func() tea.Msg { return importOpenMsg{} })
	}
	return nil
}

func (s *welcomeScreen) view(w, h int) string {
	tw := min(w, 84) // text width
	// wrap renders text tw wide with every line after indent.
	wrap := func(st lipgloss.Style, indent, text string) string {
		t := st.Width(max(10, tw-lipgloss.Width(indent))).Render(text)
		return strings.ReplaceAll(t, "\n", "\n"+indent)
	}
	feature := func(icon, title, text string) string {
		return sPink.Render(icon) + "  " + sTitle.Render(title) + "\n   " + wrap(sMuted, "   ", text)
	}
	if !s.opened {
		s.opened, s.from = true, animFrame
	}
	shot := noeTitleCard()
	if !still() && !calm() {
		shot = noeAt(animFrame - s.from)
	}
	brand := strings.Join(noeView(shot, min(w, 84), max(3, min(8, h/5))), "\n")
	if plain || w < 30 {
		brand = brandMark() + " " + gradient("interzone")
	}
	head := lipgloss.JoinVertical(lipgloss.Center,
		brand,
		"",
		sSub.Width(min(tw, 66)).Align(lipgloss.Center).Render("Your own Matrix server, set up with matrix-docker-ansible-deploy, without editing a single YAML file."),
	)
	feats := [][3]string{
		{"◆", "Pick any homeserver", "Synapse, Continuwuity, Tuwunel, Conduit or Dendrite."},
		{"⊕", "Opt into anything", fmt.Sprintf("%d bridges, bots, clients and services from the playbook.", len(catalog.Components))},
		{"⇅", "Works in a blackout", "Git, container, Docker, OS package and PyPI mirrors inside the country."},
	}
	var features []string
	if tw >= 72 { // side by side as tiles
		var tiles []func(w, h int) string
		for _, f := range feats {
			tiles = append(tiles, func(w, h int) string {
				text := strings.Split(sMuted.Width(w-4).Render(f[2]), "\n")
				return card("", append([]string{sPink.Render(f[0]) + "  " + sTitle.Render(f[1]), ""}, text...), w, h, cFaint)
			})
		}
		features = []string{columns(tw, tiles...), "", ""}
	} else {
		for _, f := range feats {
			features = append(features, feature(f[0], f[1], f[2]), "")
		}
		features = append(features, "")
	}
	var tail []string
	switch {
	case s.installed:
		seal, full := sealLines(s.domain), tw
		if tw < 72 {
			seal = nil
		}
		if seal != nil { // beside the choices, which make room
			tw -= sealN + 4
		}
		opt := func(i int, title, desc string) string {
			id := "welcome:" + strconv.Itoa(i)
			if i == s.choice {
				text := strings.Split(sMuted.Width(tw-9).Render(desc), "\n")
				for j := range text {
					text[j] = "   " + text[j]
				}
				return markLines(id, picked(append([]string{sAccent.Render("◉  ") + gradient(title)}, text...), tw))
			}
			return markRow(id, "  "+sFaint.Render("○  ")+sMuted.Render(title)+"\n"+"     "+wrap(sFaint, "     ", desc), tw)
		}
		tail = append(tail,
			wrap(lipgloss.NewStyle(), "", sGood.Render("✓ This computer already set up ")+sTitle.Render(s.domain)),
			"", "",
			opt(0, "Manage the server", "Update, check, users, backups, dashboard, rollback, logs…"),
			"",
			opt(1, "Change the setup", "Walk through the wizard again with your saved answers."))
		if seal != nil {
			tail = []string{lipgloss.JoinHorizontal(lipgloss.Center, strings.Join(seal, "\n"), "    ", lipgloss.JoinVertical(lipgloss.Left, tail...))}
			tw = full
		}
	case s.loaded:
		tail = append(tail, sGood.Render("✓ Picked up your previous answers."), "", "", mark("key:enter", sAccent.Render("Press enter to begin ›")))
	default:
		tail = append(tail, mark("key:enter", sAccent.Render("Press enter to begin ›")), "",
			mark("key:i", wrap(sMuted, "", "Already set up a server with the playbook yourself? Press i to import it.")))
	}
	full := lipgloss.JoinVertical(lipgloss.Left, append([]string{head, "", ""}, append(features, tail...)...)...)
	short := lipgloss.JoinVertical(lipgloss.Left, append([]string{head, "", ""}, tail...)...)
	block := full
	if lipgloss.Height(block) > h { // short or narrow: the choices matter more
		block = short
	}
	return lipgloss.Place(w, h, lipgloss.Center, lipgloss.Center, block)
}

// ── Server ─────────────────────────────────────────────────────────
//
// One form for where everything goes and comes from: the server, where
// downloads come from (normal internet or in-country mirrors), HTTPS
// certificates, and networking.

type checksMsg []deploy.Check

func (checksMsg) owner() string { return "Server" }

type serverScreen struct {
	cfg      *config.Config
	form     *form
	checks   []deploy.Check
	checking bool
	spin     spinner.Model
}

func newServerScreen() *serverScreen {
	return &serverScreen{spin: newSpinner()}
}

func (s *serverScreen) name() string  { return "Server" }
func (s *serverScreen) title() string { return "Tell me about your server" }
func (s *serverScreen) typing() bool  { return s.form.typing() }
func (s *serverScreen) keys() [][2]string {
	return [][2]string{{"↑↓", "move"}, {"←→", "choose"}, {"space", "toggle"}, {"ctrl+t", "test sources"}, {"ctrl+r", "reveal"}, {"enter", "next"}}
}

var sslModes = []string{"letsencrypt", "selfsigned", "custom", "server", "none"}
var sslLabels = []string{"Let's Encrypt", "Self-signed", "My own certificate", "My own, already on the server", "No HTTPS"}
var sslExplain = map[string]string{
	"letsencrypt": "Free, trusted certificates issued automatically. Needs access to letsencrypt.org, so it won't work during a blackout.",
	"selfsigned":  "interzone generates a 10-year wildcard certificate locally. Works fully offline; clients will have to trust it manually.",
	"custom":      "Use a certificate you already have (e.g. from a national CA). Point to the PEM files on this machine.",
	"server":      "You put the certificate on the server yourself, and renew it there: /matrix/traefik/ssl/cert.pem (the full chain) and privkey.pem. interzone doesn't touch them.",
	"none":        "Plain HTTP. Only if another reverse proxy in front of this server terminates TLS.",
}

func (s *serverScreen) enter(c *config.Config) tea.Cmd {
	s.cfg = c
	t := c.Target
	domain := textField("domain", "Base domain", c.Domain, "example.com",
		"User IDs look like @alice:<domain>. Point matrix.<domain> at your server.")
	domain.required = true
	domain.lock(c.Locked("domain"))
	host := textField("host", "Server address", t.Host, "203.0.113.10 or server.example.com", "IP or hostname reachable over SSH.")
	host.required = true
	sudoHelp := "Needed if you're not root and sudo asks for a password. Leave empty otherwise."
	if os.Geteuid() == 0 {
		sudoHelp = "You're root here, so this is only used for SSH targets."
	}

	src := c.Sources
	netMode := "online"
	if src.IPFS {
		netMode = "ipfs"
	}
	if src.Blackout {
		netMode = "blackout"
	} else {
		// Blackout fields are cleared outside blackout mode, so switching to it
		// starts from the known in-country mirrors.
		src.DockerPackageURL = config.DefaultMirror(config.MirrorDocker)
		src.APTMirror = config.DefaultMirror(config.MirrorOS)
		src.PyPIIndex = config.DefaultMirror(config.MirrorPyPI)
	}
	sslMode := c.SSL.Mode
	if src.Blackout && sslMode == "letsencrypt" {
		sslMode = "selfsigned"
	}

	f := newForm(
		domain,
		choiceField("mode", "Install where?", []string{"local", "ssh"},
			[]string{"This machine", "A remote server over SSH"}, t.Mode,
			"Run interzone on the server itself, or from your computer over SSH."),
		host,
		textField("user", "SSH user", t.User, "root", ""),
		textField("port", "SSH port", t.Port, "22", ""),
		textField("key", "SSH private key", t.SSHKey, "~/.ssh/id_ed25519", "Leave empty to use your SSH agent or default key."),
		secretField("become", "sudo password", t.BecomePass, sudoHelp),

		choiceField("net", "Network situation", []string{"online", "blackout", "ipfs"},
			[]string{"Normal internet", "Blackout: in-country mirrors only", "IPFS: from interzone's swarm"}, netMode,
			"Blackout points every download at in-country mirrors. Before deploying, interzone checks them against the server and the images it needs and switches to another known mirror where one falls short. IPFS fetches the playbook, images and packages from other servers in interzone's private IPFS swarm; the server only needs to reach one of them."),
		choiceField("ipfsSeed", "Share what this server downloads", []string{"", "yes", "no"},
			[]string{"Choose one", "Yes, seed it to other servers", "No, only download"}, src.IPFSSeed,
			"Seeding keeps IPFS running after the deploy so other servers can fetch from this one. It listens on TCP port 4001 (open it in your firewall), and the swarm's members can see that this server holds Matrix software."),
		textField("git", "Playbook git repository", src.PlaybookGit, config.DefaultPlaybookGit,
			"Where matrix-docker-ansible-deploy is cloned from."),
		textField("roles", "Git mirror for Ansible roles", src.RolesGitBase, "https://github.com/",
			"Replaces https://github.com/ for the roles in requirements.yml. Use https://github.com/ for upstream."),
		toggleField("useRegistry", "Pull container images from a mirror", src.UseRegistry,
			"Every image (docker.io, ghcr.io, quay.io…) is pulled from one registry."),
		textField("registry", "Container registry mirror", src.RegistryPrefix, config.DefaultRegistryPrefix,
			"Images are pulled as <mirror>/<owner>/<image>, e.g. mechatok.g0th.ir/element-hq/synapse."),
		textField("dockerpkg", "Docker Engine package mirror", src.DockerPackageURL, config.DefaultMirror(config.MirrorDocker),
			"A mirror of download.docker.com/linux. Leave empty if Docker is already installed on the server."+mirrorHint(config.MirrorDocker)),
		textField("apt", "OS package mirror", src.APTMirror, config.DefaultMirror(config.MirrorOS),
			"The server's package sources (Debian, Ubuntu, AlmaLinux, Rocky, CentOS Stream, Fedora, EPEL or Arch) are pointed here before installing, for whatever the mirror carries. Original files are backed up."+mirrorHint(config.MirrorOS)),
		textField("pypi", "PyPI mirror", src.PyPIIndex, config.DefaultMirror(config.MirrorPyPI),
			"Used to install Ansible on this machine if it's missing."+mirrorHint(config.MirrorPyPI)),

		choiceField("ssl", "Certificate source", sslModes, sslLabels, sslMode, ""),
		textField("ssl.email", "Contact email for Let's Encrypt", c.SSL.ACMEEmail, "you@example.com", "Optional. Used for expiry warnings."),
		textField("ssl.cert", "Certificate (fullchain PEM)", c.SSL.CertPath, "/path/to/fullchain.pem", ""),
		textField("ssl.key", "Private key (PEM)", c.SSL.KeyPath, "/path/to/privkey.pem", ""),

		toggleField("federation", "Federate with other Matrix servers", c.Federation,
			"Turn off for a private server that never talks to the outside world."),
		textField("fed.only", "Federate only with", strings.Join(c.FederateOnly, " "), "everyone",
			"Server names separated by spaces, e.g. matrix.org friends.example; empty federates with everyone."),
		textField("fed.never", "Never federate with", strings.Join(c.FederateNever, " "), "nobody",
			"Server names separated by spaces. Synapse can't block single servers; use the list above instead."),
		toggleField("ipv6", "Enable IPv6 networking for containers", c.IPv6, "Only if your server has working IPv6."),
	)
	f.get("fed.only").hidden = func() bool { return !f.get("federation").on }
	f.get("fed.never").hidden = func() bool { return !f.get("federation").on || c.Homeserver == "synapse" }
	remote := func() bool { return f.value("mode") != "ssh" }
	for _, k := range []string{"host", "user", "port", "key"} {
		f.get(k).hidden = remote
	}
	online := func() bool { return f.value("net") != "blackout" }
	ipfs := func() bool { return f.value("net") == "ipfs" }
	f.get("ipfsSeed").hidden = func() bool { return !ipfs() || mirrorNodeHere(f.value("mode")) }
	for _, k := range []string{"git", "roles", "useRegistry"} {
		f.get(k).hidden = ipfs
	}
	f.get("registry").hidden = func() bool { return ipfs() || !f.get("useRegistry").on }
	f.get("dockerpkg").hidden = online
	f.get("apt").hidden = online
	f.get("pypi").hidden = online
	f.get("ssl.email").hidden = func() bool { return f.value("ssl") != "letsencrypt" }
	custom := func() bool { return f.value("ssl") != "custom" }
	f.get("ssl.cert").hidden, f.get("ssl.key").hidden = custom, custom
	f.get("ssl.cert").required, f.get("ssl.key").required = true, true
	f.get("net").section = "Downloads"
	f.get("ssl").section = "HTTPS certificates"
	f.get("federation").section = "Networking"
	s.form = f
	s.explainSSL()
	return nil
}

// blackoutSources points every download at the in-country mirrors when
// blackout mode is chosen; the deploy then swaps in another known mirror
// wherever one lacks something the server needs.
func (s *serverScreen) blackoutSources() {
	f := s.form
	for k, v := range map[string]string{
		"git": config.DefaultPlaybookGit, "roles": config.DefaultRolesGitBase, "registry": config.DefaultRegistryPrefix,
		"dockerpkg": config.DefaultMirror(config.MirrorDocker), "apt": config.DefaultMirror(config.MirrorOS),
		"pypi": config.DefaultMirror(config.MirrorPyPI),
	} {
		f.get(k).input.SetValue(v)
	}
	f.get("useRegistry").on = true
}

// explainSSL makes the certificate choice's help describe the picked one.
func (s *serverScreen) explainSSL() {
	mode := s.form.value("ssl")
	help := sslExplain[mode]
	if mode == "letsencrypt" && s.form.value("net") == "blackout" {
		help += " ⚠ You chose blackout mode: Let's Encrypt will fail without international internet."
	}
	if mode == "letsencrypt" && s.form.value("net") == "ipfs" {
		help += " ⚠ IPFS doesn't help here: Let's Encrypt needs international internet."
	}
	s.form.get("ssl").help = help
}

// mirrorHint describes the known mirrors of kind for a field's help.
func mirrorHint(kind config.MirrorKind) string {
	var parts []string
	for i, m := range config.Mirrors(kind) {
		p := m.URL
		if len(m.Covers) > 0 {
			names := make([]string, len(m.Covers))
			for j, d := range m.Covers {
				names[j] = config.DistroNames[d]
			}
			p += " (" + strings.Join(names, ", ") + ")"
		}
		if i == 0 {
			p += " is the default"
		}
		parts = append(parts, p)
	}
	if len(parts) == 0 {
		return ""
	}
	return " Known mirrors in Iran: " + strings.Join(parts, "; ") + ". Run interzone mirrors to test them."
}

func (s *serverScreen) leave(c *config.Config) {
	f := s.form
	c.Domain = strings.ToLower(strings.TrimSpace(f.value("domain")))
	// A pasted link: keep only the name.
	for _, p := range []string{"https://", "http://"} {
		c.Domain = strings.TrimPrefix(c.Domain, p)
	}
	c.Domain = strings.TrimRight(c.Domain, "/")
	// People often type the homeserver's own name; the base domain is what
	// follows "matrix." (but "matrix.org" itself is a base domain).
	if rest, ok := strings.CutPrefix(c.Domain, "matrix."); ok && strings.Contains(rest, ".") {
		c.Domain = rest
	}
	c.Target = config.Target{
		Mode: f.value("mode"), Host: f.value("host"), User: f.value("user"),
		Port: f.value("port"), SSHKey: f.value("key"), BecomePass: f.value("become"),
	}
	if c.Target.User == "" {
		c.Target.User = "root"
	}
	s.leaveSources(c)
	c.SSL = config.SSL{Mode: f.value("ssl"), ACMEEmail: f.value("ssl.email"),
		CertPath: f.value("ssl.cert"), KeyPath: f.value("ssl.key")}
	c.Federation = f.get("federation").on
	names := func(v string) []string {
		return strings.FieldsFunc(v, func(r rune) bool { return r == ' ' || r == ',' })
	}
	c.FederateOnly, c.FederateNever = names(f.value("fed.only")), names(f.value("fed.never"))
	c.IPv6 = f.get("ipv6").on
}

func (s *serverScreen) leaveSources(c *config.Config) {
	f := s.form
	c.Sources = config.Sources{
		Blackout:         f.value("net") == "blackout",
		IPFS:             f.value("net") == "ipfs",
		IPFSVersion:      c.Sources.IPFSVersion, // the newest index seen; never go back
		PlaybookGit:      f.value("git"),
		RolesGitBase:     f.value("roles"),
		UseRegistry:      f.get("useRegistry").on,
		RegistryPrefix:   f.value("registry"),
		DockerPackageURL: f.value("dockerpkg"),
		APTMirror:        f.value("apt"),
		PyPIIndex:        f.value("pypi"),
	}
	if c.Sources.PlaybookGit == "" {
		c.Sources.PlaybookGit = config.DefaultPlaybookGit
	}
	if c.Sources.IPFS {
		c.Sources.IPFSSeed = f.value("ipfsSeed")
		if mirrorNodeHere(f.value("mode")) {
			c.Sources.IPFSSeed = "no" // the run uses the mirror's node, which shares anyway
		}
	}
	if !c.Sources.Blackout {
		c.Sources.DockerPackageURL, c.Sources.APTMirror, c.Sources.PyPIIndex = "", "", ""
	}
}

func (s *serverScreen) update(msg tea.Msg) tea.Cmd {
	switch m := msg.(type) {
	case checksMsg:
		s.checking = false
		s.checks = m
		return nil
	case spinner.TickMsg:
		return spinning(s.checking, &s.spin, m)
	case tea.KeyPressMsg:
		if m.String() == "ctrl+t" && !s.checking {
			cfg := config.Default()
			s.leaveSources(cfg)
			s.checking = true
			s.checks = nil
			return tea.Batch(s.spin.Tick, func() tea.Msg { return checksMsg(deploy.Preflight(cfg)) })
		}
	}
	was := s.form.value("net")
	cmd := s.form.Update(msg)
	if was != "blackout" && s.form.value("net") == "blackout" {
		s.blackoutSources()
	}
	s.cfg.Sources.Blackout = s.form.value("net") == "blackout" // keeps the header badge live
	s.cfg.Sources.IPFS = s.form.value("net") == "ipfs"
	s.explainSSL()
	return cmd
}

func (s *serverScreen) view(w, h int) string {
	results := s.checksView(w)
	formH := h - lipgloss.Height(results) - 2
	return s.form.View(w, formH) + "\n\n" + results
}

func (s *serverScreen) checksView(w int) string {
	if s.checking {
		return s.spin.View() + sMuted.Render(" testing every source…")
	}
	if s.checks == nil {
		if w < 72 {
			return keyLink("ctrl+t") + sMuted.Render(" tests the download sources")
		}
		return sMuted.Render("Press ") + keyLink("ctrl+t") + sMuted.Render(" to test that every download source is reachable from here.")
	}
	var lines []string
	for _, c := range s.checks {
		icon, style := sGood.Render("✓"), sMuted
		if !c.OK {
			icon, style = sBad.Render("✗"), sBad
		}
		name := lipgloss.NewStyle().Width(20).Render(sTitle.Render(c.Name))
		lines = append(lines, truncateANSI(icon+" "+name+" "+style.Render(truncate(c.Target, 40)+"  "+c.Detail), w))
	}
	return strings.Join(lines, "\n")
}
