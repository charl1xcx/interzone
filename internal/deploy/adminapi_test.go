package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"interzone/internal/config"
)

// With the admin API exposed and a token pasted, calls go to it from
// here; when it isn't there, they're left to SSH, and a refused token
// says so.
func TestAdminOverAPI(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	var got []string
	answer := `{"block": true}`
	code := 200
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Method+" "+r.URL.Path+" "+r.Header.Get("Authorization"))
		w.WriteHeader(code)
		_, _ = io.WriteString(w, answer)
	}))
	defer srv.Close()
	old := adminAPIBase
	adminAPIBase = func(*config.Config) string { return srv.URL }
	defer func() { adminAPIBase = old }()

	c := &config.Config{Homeserver: "synapse", APIToken: "pasted", Overrides: map[string]string{SynapseAdminAPIVar: "true"}}
	ctx := context.Background()
	login := &AdminLogin{Token: "session"}
	out, _, err, ok := adminOverAPI(ctx, c, login, map[string]any{"op": "call", "method": "GET", "path": "/_synapse/admin/v1/rooms/!r:x/block"})
	if !ok || err != nil || !strings.Contains(string(out), `"block": true`) || len(got) != 1 || got[0] != "GET /_synapse/admin/v1/rooms/!r:x/block Bearer pasted" {
		t.Fatalf("ok %v err %v out %s requests %q", ok, err, out, got)
	}
	if login.Token != "session" {
		t.Error("the pasted token replaced the saved session")
	}
	if _, _, _, ok := adminOverAPI(ctx, c, login, map[string]any{"op": "media"}); ok {
		t.Error("media's figures went to the API")
	}
	code, answer = 401, `{"errcode": "M_UNKNOWN_TOKEN", "error": "Invalid access token"}`
	if _, _, err, ok := adminOverAPI(ctx, c, login, map[string]any{"op": "call", "method": "GET", "path": "/x"}); !ok || err == nil || !strings.Contains(err.Error(), "pasted in Users was refused") {
		t.Errorf("a refused token: ok %v err %v", ok, err)
	}
	code, answer = 404, `<html>404 page not found</html>`
	if _, _, _, ok := adminOverAPI(ctx, c, login, map[string]any{"op": "call", "method": "GET", "path": "/x"}); ok {
		t.Error("not exposed, yet not left to SSH")
	}
	n := len(got)
	if _, _, _, ok := adminOverAPI(ctx, c, login, map[string]any{"op": "call", "method": "GET", "path": "/x"}); ok || len(got) != n {
		t.Error("asked again right after it didn't answer")
	}
	c.APIToken = ""
	if _, _, _, ok := adminOverAPI(ctx, c, login, map[string]any{"op": "call"}); ok {
		t.Error("used the API without a token")
	}
}

// On this computer, the list takes the bridges' registrations fetched
// over SSH, so their puppets are still grouped under the bridge.
func TestAdminScriptWithParts(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_synapse/admin/v2/users":
			_, _ = io.WriteString(w, `{"users": [{"name": "@telegram_1:x"}, {"name": "@alice:x"}]}`)
		case strings.HasPrefix(r.URL.Path, "/_synapse/admin/v1/statistics"):
			_, _ = io.WriteString(w, `{"users": [{"user_id": "@alice:x", "media_count": 2, "media_length": 9}]}`)
		default:
			_, _ = io.WriteString(w, `{"total": 1, "total_rooms": 3}`)
		}
	}))
	defer srv.Close()
	cmd := exec.Command("python3", "-c", adminScript)
	cmd.Stdin = strings.NewReader(`{"op": "list", "base": "` + srv.URL + `", "token": "t", "mas": true,
		"db": {"appservices": [["telegram", "telegrambot", ["@telegram_.*:x"]]]}}`)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	l, err := parseUsers(out, nil)
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	var bridge string
	var alice MatrixUser
	for _, u := range l.Users {
		if u.ID == "@telegram_1:x" {
			bridge = u.Bridge
		}
		if u.ID == "@alice:x" {
			alice = u
		}
	}
	if bridge != "telegram" || alice.Bridge != "" || alice.MediaBytes != 9 || l.Rooms != 3 {
		t.Errorf("bridge %q, alice %+v, rooms %d: %s", bridge, alice, l.Rooms, out)
	}
}

// Tuwunel serves Synapse's admin API but has no SSH path: without the
// API set up it says how, and the database's parts are simply missing.
func TestAdminOverAPITuwunel(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	c := &config.Config{Homeserver: "tuwunel", Overrides: map[string]string{}}
	if _, err := adminCall(context.Background(), c, &AdminLogin{}, map[string]any{"op": "rooms"}); err == nil || !strings.Contains(err.Error(), "press k on Users") {
		t.Errorf("not set up: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"rooms": [{"room_id": "!a:x", "name": "A"}], "total_rooms": 1}`)
	}))
	old := adminAPIBase
	adminAPIBase = func(*config.Config) string { return srv.URL }
	defer func() { adminAPIBase = old }()
	c.Overrides[AdminAPIVar(c)], c.APIToken = "true", "tok"
	out, err := adminCall(context.Background(), c, &AdminLogin{}, map[string]any{"op": "rooms"})
	if err != nil || !strings.Contains(string(out), `"room_id": "!a:x"`) {
		t.Fatalf("rooms: %v %s", err, out)
	}
	srv.Close()
	if _, err := adminCall(context.Background(), c, &AdminLogin{}, map[string]any{"op": "rooms"}); err == nil || !strings.Contains(err.Error(), "doesn't answer") {
		t.Errorf("unreachable: %v", err)
	}
}

// Servers an earlier list found keep their address and software, so
// only new ones are looked up.
func TestFederationKnown(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"destinations": [{"destination": "old.example"}, {"destination": "new.invalid", "failure_ts": 1}]}`)
	}))
	defer srv.Close()
	cmd := exec.Command("python3", "-c", adminScript)
	cmd.Stdin = strings.NewReader(`{"op": "federation", "base": "` + srv.URL + `", "token": "t",
		"known": {"old.example": ["192.0.2.7", "Synapse", "1.2.3"]}}`)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	f, err := parseFederation(out)
	if err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	got := map[string]FedServer{}
	for _, s := range f.Servers {
		got[s.Name] = s
	}
	if o := got["old.example"]; o.Addr.String() != "192.0.2.7" || o.Software != "Synapse" || o.Version != "1.2.3" {
		t.Errorf("known server: %+v", o)
	}
	if n, ok := got["new.invalid"]; !ok || n.Addr.IsValid() {
		t.Errorf("new server: %+v (%v): %s", n, ok, out)
	}
}

// A tab set to the admin API never falls back to SSH, nor asks SSH for
// the database's figures; one set to the playbook never asks the API.
func TestAdminVia(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = io.WriteString(w, `{"rooms": [], "total_rooms": 0}`)
	}))
	defer srv.Close()
	old := adminAPIBase
	adminAPIBase = func(*config.Config) string { return srv.URL }
	defer func() { adminAPIBase = old }()
	c := &config.Config{Homeserver: "synapse", APIToken: "tok", Overrides: map[string]string{SynapseAdminAPIVar: "true"}, PlaybookDir: t.TempDir()}
	ctx := context.Background()

	if v := AdminVia(c, "Rooms"); v != "api" || !AdminViaChoice(c) {
		t.Fatalf("set up API: %q", v)
	}
	if _, err := adminCall(ctx, c, &AdminLogin{Via: "api"}, map[string]any{"op": "rooms"}); err != nil || hits != 1 {
		t.Fatalf("rooms over the API: %v, %d requests", err, hits)
	}
	if _, err := adminCall(ctx, c, &AdminLogin{Via: "api"}, map[string]any{"op": "media"}); err == nil || !strings.Contains(err.Error(), "ctrl+t") {
		t.Errorf("an op only SSH does: %v", err)
	}
	gone, cancel := context.WithCancel(ctx)
	cancel() // SSH can't start: only whether the API was asked matters
	if _, err := adminCall(gone, c, &AdminLogin{Via: "ssh"}, map[string]any{"op": "rooms"}); err == nil || hits != 1 {
		t.Errorf("playbook tab asked the API: %v, %d requests", err, hits)
	}
	c.APIToken = ""
	if _, err := adminCall(ctx, c, &AdminLogin{Via: "api"}, map[string]any{"op": "rooms"}); err == nil || !strings.Contains(err.Error(), "press k on Users") {
		t.Errorf("API tab without a token: %v", err)
	}
	if v := AdminVia(c, "Rooms"); v != "ssh" {
		t.Errorf("no token: %q", v)
	}
}

// fedcheck follows the steps to a server and stops at the first that
// fails: here a self-signed certificate, after DNS and the port worked.
func TestFedCheck(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"destination": "x", "failure_ts": 1765000000000}`)
	}))
	defer api.Close()
	them := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	defer them.Close()
	name := strings.TrimPrefix(them.URL, "https://")
	cmd := exec.Command("python3", "-c", adminScript)
	cmd.Stdin = strings.NewReader(`{"op": "fedcheck", "base": "` + api.URL + `", "token": "t", "name": "` + name + `"}`)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	var v struct{ Steps [][3]any }
	_ = json.Unmarshal(out, &v)
	got := ""
	for _, s := range v.Steps {
		got += fmt.Sprint(s[0], "=", s[1], " ")
	}
	if got != "synapse=false dns=true port=true certificate=false " {
		t.Errorf("steps: %s\n%s", got, out)
	}
}

// The reach script counts any HTTP answer as reached, and a closed port
// or a dead name as not.
func TestReachScript(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) }))
	defer srv.Close()
	closed := httptest.NewServer(nil)
	closed.Close()
	rs, err := CheckReach(context.Background(), config.Target{Mode: "local"}, []ReachTarget{
		{Name: "up", URL: srv.URL + "/v2/"}, {Name: "port", URL: "tcp://" + strings.TrimPrefix(srv.URL, "http://")},
		{Name: "closed", URL: "tcp://" + strings.TrimPrefix(closed.URL, "http://")}, {Name: "nowhere", URL: "https://nowhere.invalid/"}})
	if err != nil {
		t.Fatal(err)
	}
	got := ""
	for _, r := range rs {
		got += fmt.Sprint(r.Name, "=", r.OK, " ")
	}
	if got != "up=true port=true closed=false nowhere=false " {
		t.Errorf("%s %+v", got, rs)
	}
}

// A picture comes as the thumbnail's bytes; one whose mxc:// URL isn't
// plain isn't fetched with the admin's token.
func TestAvatar(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	mxc := "mxc://example.org/AbC_1"
	var thumbs []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/_synapse/admin/v2/users/"):
			_ = json.NewEncoder(w).Encode(map[string]string{"avatar_url": mxc})
		case strings.HasPrefix(r.URL.Path, "/_synapse/admin/v1/rooms/"):
			_, _ = io.WriteString(w, `{"avatar": null}`)
		case r.URL.Path == "/_matrix/client/v1/media/thumbnail/example.org/AbC_1":
			thumbs = append(thumbs, r.URL.RawQuery)
			_, _ = io.WriteString(w, "PNGDATA")
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	old := adminAPIBase
	adminAPIBase = func(*config.Config) string { return srv.URL }
	defer func() { adminAPIBase = old }()
	c := &config.Config{Homeserver: "synapse", APIOnly: true, APIToken: "pasted", Overrides: map[string]string{SynapseAdminAPIVar: "true"}}
	ctx := context.Background()
	if img, err := Avatar(ctx, c, &AdminLogin{}, "@a:example.org"); err != nil || string(img) != "PNGDATA" || len(thumbs) != 1 {
		t.Fatalf("%q %v %v", img, err, thumbs)
	}
	if img, err := Avatar(ctx, c, &AdminLogin{}, "!r:example.org"); err != nil || len(img) != 0 {
		t.Fatalf("room without one: %q %v", img, err)
	}
	mxc = "mxc://example.org/../../_synapse/admin/v1/users"
	if img, err := Avatar(ctx, c, &AdminLogin{}, "@a:example.org"); err != nil || len(img) != 0 || len(thumbs) != 1 {
		t.Fatalf("odd URL fetched: %q %v", img, err)
	}
}

// A person's and a room's details: every call at once, the room's state
// cut down on the server, reports matched exactly, and only direct chats
// read from the account data.
func TestDetails(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	answers := map[string]string{
		"/_synapse/admin/v2/users/@a:x.org":                    `{"external_ids": [{"auth_provider": "oidc", "external_id": "42"}], "is_guest": 0, "suspended": true}`,
		"/_synapse/admin/v2/users/@a:x.org/devices":            `{"devices": [{"device_id": "OLD", "last_seen_ts": 1000}, {"device_id": "NEW", "display_name": "Element", "last_seen_ip": "203.0.113.5", "last_seen_ts": 9000}]}`,
		"/_synapse/admin/v1/whois/@a:x.org":                    `{"devices": {"NEW": {"sessions": [{"connections": [{"ip": "203.0.113.5", "last_seen": 9000, "user_agent": "Element"}, {"ip": "198.51.100.1", "last_seen": 5000}]}]}}}`,
		"/_synapse/admin/v1/users/@a:x.org/joined_rooms":       `{"joined_rooms": ["!r:x.org"]}`,
		"/_synapse/admin/v1/users/@a:x.org/accountdata":        `{"account_data": {"global": {"m.direct": {"@b:x.org": ["!dm:x.org"]}, "m.secret_storage.key": {"secret": 1}}}}`,
		"/_synapse/admin/v1/users/@a:x.org/media":              `{"media": [{"upload_name": "cat.png", "media_type": "image/png", "media_length": 2048, "created_ts": 7000}]}`,
		"/_synapse/admin/v1/users/@a:x.org/override_ratelimit": `{}`,
		"/_synapse/admin/v1/users/@a:x.org/pushers":            `{"pushers": [{"app_display_name": "Element", "device_display_name": "Pixel", "kind": "http"}]}`,
		"/_synapse/admin/v1/rooms/!r:x.org":                    `{"topic": "Hi", "join_rules": "invite", "history_visibility": "shared", "version": "10", "room_type": "m.space", "public": true}`,
		"/_synapse/admin/v1/rooms/!r:x.org/state": `{"state": [
			{"type": "m.room.power_levels", "state_key": "", "content": {"users": {"@a:x.org": 100, "@b:y.org": 50, "@c:x.org": 0}}},
			{"type": "m.room.member", "state_key": "@a:x.org", "origin_server_ts": 1000, "content": {"membership": "join"}},
			{"type": "m.room.member", "state_key": "@b:y.org", "origin_server_ts": 3000, "content": {"membership": "join"}},
			{"type": "m.room.member", "state_key": "@d:y.org", "origin_server_ts": 4000, "content": {"membership": "leave"}},
			{"type": "m.space.child", "state_key": "!kid:x.org", "content": {"via": ["x.org"]}},
			{"type": "m.space.child", "state_key": "!gone:x.org", "content": {}}]}`,
		"/_synapse/admin/v1/rooms/!r:x.org/members": `{"members": ["@a:x.org", "@b:y.org", "@a:x.org.evil"]}`,
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_synapse/admin/v1/event_reports" {
			_, _ = io.WriteString(w, `{"event_reports": [{"id": 1, "room_id": "!r:x.org", "user_id": "@a:x.org", "sender": "@b:x.org"},
				{"id": 2, "room_id": "!r:x.org.evil", "user_id": "@a:x.org.evil", "sender": "@a:x.org"}]}`)
			return
		}
		a, ok := answers[r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			a = `{"errcode": "M_NOT_FOUND", "error": "no"}`
		}
		_, _ = io.WriteString(w, a)
	}))
	defer srv.Close()
	old := adminAPIBase
	adminAPIBase = func(*config.Config) string { return srv.URL }
	defer func() { adminAPIBase = old }()
	c := &config.Config{Homeserver: "synapse", Domain: "x.org", APIOnly: true, APIToken: "pasted", Overrides: map[string]string{SynapseAdminAPIVar: "true"}}
	ctx := context.Background()

	u, err := ReadUserDetails(ctx, c, &AdminLogin{}, "@a:x.org")
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(u.External) != "[oidc: 42]" || !u.Suspended || u.Guest || len(u.Sessions) != 2 || u.Sessions[0].ID != "NEW" ||
		len(u.IPs) != 2 || u.IPs[0].IP != "203.0.113.5" || fmt.Sprint(u.Rooms, u.DMs) != "[!r:x.org] [!dm:x.org]" ||
		len(u.Uploads) != 1 || u.Uploads[0].Bytes != 2048 || u.RateLimit != "" || fmt.Sprint(u.Pushers) != "[Element on Pixel]" ||
		len(u.ReportedBy) != 1 || u.ReportedBy[0].ID != 1 || len(u.Reported) != 1 || u.Reported[0].ID != 2 || u.Days != nil {
		t.Errorf("%+v", u)
	}
	r, err := ReadRoomDetails(ctx, c, &AdminLogin{}, "!r:x.org")
	if err != nil {
		t.Fatal(err)
	}
	if r.Topic != "Hi" || r.Type != "m.space" || !r.Directory || fmt.Sprint(r.Children) != "[!kid:x.org]" ||
		fmt.Sprint(r.Inside.Servers) != "[{x.org 1} {y.org 1}]" || fmt.Sprint(r.Inside.Power) != "[{@a:x.org 100} {@b:y.org 50}]" ||
		r.Inside.Changes[0].User != "@d:y.org" || fmt.Sprint(r.Local) != "[@a:x.org]" || len(r.Reports) != 1 || r.Extremities != -1 {
		t.Errorf("%+v", r)
	}
}
