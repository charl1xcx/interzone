package ui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"interzone/internal/deploy"
)

// ── Federations › diagnose ─────────────────────────────────────────
//
// d follows, from the server, the steps Synapse takes to reach the chosen
// server, and says in plain words which one fails and what that means.

type fedDiag struct {
	name    string
	running bool
	steps   []deploy.FedStep
	err     error
}

type fedDiagMsg struct {
	name, token string
	steps       []deploy.FedStep
	err         error
}

func (fedDiagMsg) owner() string { return "Federations" }

func (s *fedScreen) diagnose(name string) tea.Cmd {
	s.diag = fedDiag{name: name, running: true}
	cfg, login := *s.cfg.Clone(), s.login()
	return tea.Batch(s.spin.Tick, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
		defer cancel()
		steps, err := deploy.CheckFederation(ctx, &cfg, &login, name)
		return fedDiagMsg{name, login.Token, steps, err}
	})
}

var fedStepNames = map[string]string{"synapse": "Synapse", "name": "Name", "well-known": "Delegation", "dns": "DNS",
	"port": "Port", "certificate": "Certificate", "federation": "Federation"}

// view is the check's steps and what they mean, w wide.
func (d fedDiag) view(r deploy.FedServer, w int, spin string) []string {
	lines := []string{sSub.Render("Diagnosis") + sFaint.Render(" from your server")}
	switch {
	case d.running:
		return append(lines, spin+sMuted.Render(" following the steps to "+r.Name+"…"))
	case d.err != nil:
		return append(lines, sBad.Render(truncate("✗ "+d.err.Error(), w)))
	}
	for _, st := range d.steps {
		mark := sGood.Render("✓")
		if !st.OK {
			mark = sBad.Render("✗")
		}
		lines = append(lines, truncate(mark+" "+sMuted.Render(fmt.Sprintf("%-13s", fedStepNames[st.What]))+st.Detail, w))
	}
	return append(append(lines, ""), strings.Split(sTitle.Width(w).Render(fedVerdict(d.steps)), "\n")...)
}

// fedVerdict says in plain words what the steps mean.
func fedVerdict(steps []deploy.FedStep) string {
	failing := false
	for _, st := range steps {
		if st.What == "synapse" {
			failing = !st.OK
			continue
		}
		if st.OK {
			continue
		}
		switch st.What {
		case "name":
			return "That isn't a server name Synapse can reach."
		case "dns":
			return "Its name doesn't resolve from your server: the name may be gone, or your server's DNS is filtered. If other names resolve, it's on their side."
		case "port":
			return "Nothing answers there from your server: theirs is down, a firewall drops the connection, or the route between is cut. If it answers from elsewhere (a VPN, another country), it's the route."
		case "certificate":
			return "Their certificate is refused, so Synapse won't send to them: they need to renew or fix it. Nothing to do on your side."
		case "federation":
			return "The port answers but no Matrix server does: something else is there, or their server is broken."
		}
	}
	if failing {
		return "Everything answers now: t has Synapse try again at once, instead of waiting out its backoff."
	}
	return "Everything answers: sending there should work."
}
