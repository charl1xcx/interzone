package ui

import (
	"context"
	"net"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"interzone/internal/config"
	"interzone/internal/deploy"
)

func TestAddress(t *testing.T) {
	c := config.Default()
	c.Domain = "example.org"
	if c.ClientHost() != "matrix.example.org" {
		t.Errorf("apps use matrix.<domain> until moved, got %s", c.ClientHost())
	}
	c.Overrides["matrix_server_fqn_matrix"] = `"chat.example.net"`
	if c.ClientHost() != "chat.example.net" || c.HostName() != "matrix.example.org" {
		t.Errorf("moving it changes where apps go, not the inventory: %s, %s", c.ClientHost(), c.HostName())
	}
	if !strings.Contains(c.VarsYAML("", "", ""), `matrix_server_fqn_matrix: "chat.example.net"`) || !strings.Contains(strings.Join(c.DNSRecords(), " "), "chat.example.net") {
		t.Error("the playbook isn't told, or the DNS list doesn't have it")
	}

	ctx := context.Background() // real lookups: localhost is in /etc/hosts, .invalid never resolves
	if err := pointsAtServer(ctx, "localhost", []string{"blocked.invalid", "127.0.0.1"}); err != nil {
		t.Errorf("the SSH target's address counts when the old name won't resolve: %v", err)
	}
	if err := pointsAtServer(ctx, "localhost", []string{"192.0.2.1"}); err == nil {
		t.Error("a name pointing elsewhere is refused")
	}
	if err := pointsAtServer(ctx, "nothing.invalid", []string{"127.0.0.1"}); err == nil {
		t.Error("a name that doesn't resolve is refused")
	}
}

// H on Manage asks for the new hostname, refuses one that points
// elsewhere, and deploys one that points at the server.
func TestChangeAddress(t *testing.T) {
	a := demoApp(t, 120, 36)
	installed(a)
	defer func(old func(context.Context, string) ([]string, error)) { lookupHost = old }(lookupHost)
	lookupHost = func(ctx context.Context, h string) ([]string, error) {
		if h == "chat.example.net" {
			return []string{"127.0.0.1"}, nil
		}
		return nil, &net.DNSError{Err: "no such host", Name: h, IsNotFound: true} // no real DNS in tests
	}
	a.cfg.Target = config.Target{Mode: "ssh", Host: "127.0.0.1", User: "root", Port: "22"}
	a.jump(a.index("Manage"))
	typeIn := func(s string) []tea.Msg {
		var ks []tea.Msg
		for _, r := range s {
			ks = append(ks, tea.KeyPressMsg{Code: r, Text: string(r)})
		}
		return ks
	}
	if opts := keysCatchingRuns(a, tea.KeyPressMsg{Code: 'H', Text: "H"}); opts != nil {
		t.Fatal("H should only open the form")
	}
	if v := ansi.Strip(a.frame()); !strings.Contains(v, "New hostname") {
		t.Fatalf("no form:\n%s", v)
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	if opts := keysCatchingRuns(a, append(typeIn("nothing.invalid"), enter)...); opts != nil {
		t.Fatal("deployed a name that doesn't resolve")
	}
	if v := ansi.Strip(a.frame()); !strings.Contains(v, "doesn't resolve yet") {
		t.Errorf("the reason isn't shown:\n%s", v)
	}
	ms := a.cur().(*manageScreen)
	ms.addressForm() // start again with an empty field
	opts := keysCatchingRuns(a, append(typeIn("chat.example.net"), enter)...)
	if opts == nil || opts.Action != deploy.ActionInstall {
		t.Fatalf("a name pointing at the server should deploy, got %+v; %s %v\n%s", opts, ms.addrErr, ms.mode, ansi.Strip(a.frame()))
	}
	saved, err := config.LoadFile(config.Path())
	if err != nil || saved.ClientHost() != "chat.example.net" {
		t.Errorf("the new address isn't saved: %v %v", err, saved)
	}
}
