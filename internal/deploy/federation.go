package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"time"

	"interzone/internal/config"
)

// FedServer is a server this one federates with, as Synapse's admin API
// and database know it.
type FedServer struct {
	Name string
	Addr netip.Addr // its name's address (DNS), invalid if it has none
	// Failing is since when sending to it fails, zero while it works;
	// NextTry is when Synapse tries again.
	Failing, NextTry time.Time
	// Rooms and Users are what its people share with this server's: rooms
	// both are in, and its users in them.
	Rooms, Users int
	// Software and Version are what its federation API says, "" if it
	// wasn't asked (failing, or past the 400 with most users) or didn't say.
	Software, Version string
}

// Status is "working", "failing" or "backing off" (failing, and Synapse
// waits before trying again), at now.
func (s FedServer) Status(now time.Time) string {
	switch {
	case s.Failing.IsZero():
		return "working"
	case s.NextTry.After(now):
		return "backing off"
	}
	return "failing"
}

// Federation is every server this one federates with, and this server's
// own address.
type Federation struct {
	Servers []FedServer
	Self    netip.Addr
}

// ListFederation asks Synapse who it federates with. It takes a while:
// each name is looked up, and the working servers asked their software.
//
// known, from an earlier call, saves most of that: its servers' addresses
// and software are taken as they were, and only new servers are looked up.
func ListFederation(ctx context.Context, c *config.Config, login *AdminLogin, known *Federation) (*Federation, error) {
	req := map[string]any{"op": "federation"}
	if known != nil {
		k := map[string][]string{}
		for _, s := range known.Servers {
			a := ""
			if s.Addr.IsValid() {
				a = s.Addr.String()
			}
			k[s.Name] = []string{a, s.Software, s.Version}
		}
		req["known"] = k
	}
	out, err := adminCall(ctx, c, login, req)
	if err != nil {
		return nil, err
	}
	return parseFederation(out)
}

func parseFederation(out []byte) (*Federation, error) {
	var v struct {
		Servers []struct {
			Name          string   `json:"name"`
			Addr          string   `json:"addr"`
			Failure       int64    `json:"failure"`
			RetryLast     int64    `json:"retry_last"`
			RetryInterval int64    `json:"retry_interval"`
			Rooms         int      `json:"rooms"`
			Users         int      `json:"users"`
			Software      []string `json:"software"`
		} `json:"servers"`
		Self string `json:"self"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the federation list: %w", err)
	}
	f := &Federation{Servers: make([]FedServer, 0, len(v.Servers))}
	f.Self, _ = netip.ParseAddr(v.Self)
	for _, s := range v.Servers {
		fs := FedServer{Name: Printable(s.Name), Rooms: s.Rooms, Users: s.Users, Failing: msTime(s.Failure)}
		fs.Addr, _ = netip.ParseAddr(s.Addr)
		if s.RetryLast > 0 {
			fs.NextTry = time.UnixMilli(s.RetryLast + s.RetryInterval)
		}
		if len(s.Software) == 2 {
			fs.Software, fs.Version = Printable(s.Software[0]), Printable(s.Software[1])
		}
		f.Servers = append(f.Servers, fs)
	}
	return f, nil
}

// RetryServer clears Synapse's backoff for a server, so it's tried again
// at once.
func RetryServer(ctx context.Context, c *config.Config, login *AdminLogin, name string) error {
	return roomCall(ctx, c, login, "POST", "/_synapse/admin/v1/federation/destinations/"+url.PathEscape(name)+"/reset_connection", map[string]any{})
}

// FedStep is one step of reaching a server: what, whether it worked, and
// what was found.
type FedStep struct {
	What, Detail string
	OK           bool
}

// CheckFederation follows, from the server, the steps Synapse takes to
// reach name: its own record of sending there, .well-known, DNS, the
// port, the certificate, and the federation API. It stops at the first
// step that fails.
func CheckFederation(ctx context.Context, c *config.Config, login *AdminLogin, name string) ([]FedStep, error) {
	out, err := adminCall(ctx, c, login, map[string]any{"op": "fedcheck", "name": name})
	if err != nil {
		return nil, err
	}
	var v struct{ Steps [][3]any }
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the check: %w", err)
	}
	var steps []FedStep
	for _, s := range v.Steps {
		what, _ := s[0].(string)
		ok, _ := s[1].(bool)
		detail, _ := s[2].(string)
		steps = append(steps, FedStep{What: what, OK: ok, Detail: Printable(detail)})
	}
	return steps, nil
}
