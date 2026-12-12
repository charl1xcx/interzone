package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Remote is what a homeserver interzone doesn't deploy says about itself.
type Remote struct {
	Domain     string // its server name, from the token's user
	Homeserver string // catalog ID, "" when it couldn't be told
	Software   string // as it names itself
	Admin      bool   // the token's user is a server admin
}

// ProbeRemote asks the homeserver at base who the token belongs to and
// what software it runs: from its federation API at base, else where
// federation finds it.
func ProbeRemote(ctx context.Context, base, token string, insecure bool) (*Remote, error) {
	base = strings.TrimRight(base, "/")
	req, err := http.NewRequestWithContext(ctx, "GET", base+"/_matrix/client/v3/account/whoami", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := httpClient(insecure, "").Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s doesn't answer: %s", base, netReason(err))
	}
	defer resp.Body.Close()
	var who struct {
		UserID  string `json:"user_id"`
		Errcode string `json:"errcode"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&who)
	switch {
	case who.Errcode == "M_UNKNOWN_TOKEN" || resp.StatusCode == 401:
		return nil, fmt.Errorf("%s refused the token", base)
	case !strings.Contains(who.UserID, ":"):
		return nil, fmt.Errorf("%s isn't a Matrix homeserver's client API (HTTP %d)", base, resp.StatusCode)
	}
	r := &Remote{Domain: who.UserID[strings.Index(who.UserID, ":")+1:]}
	var v struct {
		Server struct{ Name, Version string } `json:"server"`
	}
	if _, err := getJSON(ctx, base+"/_matrix/federation/v1/version", insecure, &v); err == nil && v.Server.Name != "" {
		r.Software = v.Server.Name + " " + v.Server.Version
	} else if name := ownVersion(ctx, base, insecure); name != "" {
		r.Software = name // federation's off there, but it still says
	} else if _, fr := federationProbe(ctx, r.Domain); fr.software != "" {
		r.Software = fr.software + " " + fr.version
	}
	r.Homeserver = softwareID(r.Software)
	// Synapse's admin API answers admins only; the admin room is joined by them.
	if r.Homeserver == "synapse" || r.Homeserver == "tuwunel" {
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/_synapse/admin/v2/users?limit=1", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		if resp, err := httpClient(insecure, "").Do(req); err == nil {
			resp.Body.Close()
			r.Admin = resp.StatusCode == 200
		}
	} else {
		r.Admin = true // the admin room says when it isn't
	}
	return r, nil
}

// softwareID is the catalog's ID for what a server calls its software.
func softwareID(name string) string {
	n := strings.ToLower(name)
	for _, id := range []string{"synapse", "tuwunel", "continuwuity"} {
		if strings.Contains(n, id) {
			return id
		}
	}
	switch {
	case strings.Contains(n, "conduwuit"):
		return "continuwuity"
	case strings.Contains(n, "conduit"):
		return "conduit"
	}
	return ""
}

// ownVersion is what a Conduit fork says on its own version endpoint.
func ownVersion(ctx context.Context, base string, insecure bool) string {
	for _, p := range []string{"continuwuity", "tuwunel", "conduwuit"} {
		var v struct{ Name, Version string }
		if _, err := getJSON(ctx, base+"/_"+p+"/server_version", insecure, &v); err == nil && v.Name != "" {
			return v.Name + " " + v.Version
		}
	}
	return ""
}
