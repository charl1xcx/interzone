package ui

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

// ── Manage › Change the address ────────────────────────────────────
//
// A Matrix server's name (the base domain, in every @user:domain) can
// never change, but the hostname apps and other servers connect to can:
// it's matrix_server_fqn_matrix, which the well-knowns on the base domain
// point at. When that hostname is blocked, this moves it to a new one
// that already points at the server, and deploys.

type addressMsg struct {
	host string
	err  error
}

func (addressMsg) owner() string { return "Manage" }

func (s *manageScreen) addressForm() {
	host := textField("host", "New hostname", "", "chat.example.net",
		"Now "+s.cfg.ClientHost()+". Point the new name's DNS at the server first; it can be on any domain. "+
			"Accounts and rooms stay as they are; apps signed in at the old address must sign in again. "+
			"If you serve "+s.cfg.Domain+"'s /.well-known yourself rather than through the playbook, update it to the new name too.")
	host.required = true
	s.addrForm, s.addrErr, s.addrChecking = newForm(host), "", false
	s.mode = modeAddress
}

// checkAddress makes sure host is a hostname that resolves to the server.
func (s *manageScreen) checkAddress() tea.Cmd {
	host := strings.ToLower(strings.TrimSpace(s.addrForm.value("host")))
	if !config.ValidHost(host) {
		s.addrErr = host + " isn't a hostname like chat.example.net"
		return nil
	}
	if host == s.cfg.ClientHost() {
		s.addrErr = "That's already the address."
		return nil
	}
	s.addrErr, s.addrChecking = "", true
	old := []string{s.cfg.ClientHost()}
	if s.cfg.Target.Mode != "local" {
		old = append(old, s.cfg.Target.Host)
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return addressMsg{host, pointsAtServer(ctx, host, old)}
	}
}

// lookupHost resolves names; tests replace it.
var lookupHost = net.DefaultResolver.LookupHost

// pointsAtServer is nil if host resolves to an address any of old does.
// The old hostname may itself be blocked at the DNS, so the SSH target
// counts too.
func pointsAtServer(ctx context.Context, host string, old []string) error {
	got, err := lookupHost(ctx, host)
	if err != nil {
		return fmt.Errorf("%s doesn't resolve yet: add its DNS record pointing at the server", host)
	}
	for _, o := range old {
		if ip := net.ParseIP(o); ip != nil && slices.Contains(got, ip.String()) {
			return nil
		}
		ips, _ := lookupHost(ctx, o)
		for _, ip := range ips {
			if slices.Contains(got, ip) {
				return nil
			}
		}
	}
	return fmt.Errorf("%s points at %s, not at the server (%s)", host, strings.Join(got, ", "), strings.Join(old, ", "))
}

// moveAddress saves the checked hostname and deploys it.
func (s *manageScreen) moveAddress(m addressMsg) tea.Cmd {
	s.addrChecking = false
	if m.err != nil {
		s.addrErr = m.err.Error()
		return nil
	}
	if m.host == s.cfg.HostName() {
		delete(s.cfg.Overrides, "matrix_server_fqn_matrix") // back to the playbook's own
	} else {
		s.cfg.Overrides["matrix_server_fqn_matrix"] = strconv.Quote(m.host)
	}
	if err := s.cfg.Save(); err != nil {
		s.addrErr = err.Error()
		return nil
	}
	s.mode = modeList
	return run(deploy.Options{Action: deploy.ActionInstall})
}

func (s *manageScreen) addressView(w, h int) string {
	switch {
	case s.addrChecking:
		return sMuted.Render("Looking up "+s.addrForm.value("host")+"…") + "\n\n" + s.addrForm.View(w, h-2)
	case s.addrErr != "":
		return sBad.Width(min(w, maxFormWidth)).Render("✗ "+s.addrErr) + "\n\n" + s.addrForm.View(w, h-3)
	}
	return s.addrForm.View(w, h)
}
