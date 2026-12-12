package deploy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"

	"interzone/internal/config"
)

func TestProbeRemote(t *testing.T) {
	t.Setenv("no_proxy", "127.0.0.1")
	admin := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "" && r.Header.Get("Authorization") != "Bearer good":
			w.WriteHeader(401)
			_, _ = io.WriteString(w, `{"errcode": "M_UNKNOWN_TOKEN"}`)
		case r.URL.Path == "/_matrix/client/v3/account/whoami":
			_, _ = io.WriteString(w, `{"user_id": "@root:chat.example"}`)
		case r.URL.Path == "/_matrix/federation/v1/version":
			_, _ = io.WriteString(w, `{"server": {"name": "Synapse", "version": "1.140.0"}}`)
		case r.URL.Path == "/_synapse/admin/v2/users" && !admin:
			w.WriteHeader(403)
		default:
			_, _ = io.WriteString(w, `{}`)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	r, err := ProbeRemote(ctx, srv.URL+"/", "good", false)
	if err != nil || r.Domain != "chat.example" || r.Homeserver != "synapse" || !r.Admin || r.Software != "Synapse 1.140.0" {
		t.Fatalf("%v %+v", err, r)
	}
	admin = false
	if r, _ := ProbeRemote(ctx, srv.URL, "good", false); r.Admin {
		t.Error("a non-admin's token counted as an admin's")
	}
	if _, err := ProbeRemote(ctx, srv.URL, "bad", false); err == nil || !strings.Contains(err.Error(), "refused the token") {
		t.Errorf("bad token: %v", err)
	}
	fed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/_matrix/client/v3/account/whoami":
			_, _ = io.WriteString(w, `{"user_id": "@a:cw.test"}`)
		case "/_continuwuity/server_version":
			_, _ = io.WriteString(w, `{"name": "continuwuity", "version": "26.9.1"}`)
		default:
			w.WriteHeader(403)
		}
	}))
	defer fed.Close()
	if r, err := ProbeRemote(ctx, fed.URL, "good", false); err != nil || r.Homeserver != "continuwuity" {
		t.Errorf("no federation: %v %+v", err, r)
	}
	for name, id := range map[string]string{"conduwuit 0.5": "continuwuity", "Conduit 0.10": "conduit", "Tuwunel 1.4": "tuwunel", "Dendrite": ""} {
		if softwareID(name) != id {
			t.Errorf("%s: %q", name, softwareID(name))
		}
	}
}

// A server reached by its admin API only never falls back to SSH, and
// asks nothing of its database.
func TestAPIOnly(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/_synapse/admin/v1/rooms" {
			_, _ = io.WriteString(w, `{"rooms": [{"room_id": "!a:x", "name": "A", "joined_members": 2}], "total_rooms": 1}`)
			return
		}
		_, _ = io.WriteString(w, `{"block": false}`)
	}))
	c := &config.Config{Homeserver: "synapse", Domain: "x", APIOnly: true, APIBase: srv.URL, APIToken: "t"}
	ctx := context.Background()
	rooms, err := ListRooms(ctx, c, &AdminLogin{})
	if err != nil || len(rooms) != 1 || rooms[0].Name != "A" {
		t.Fatalf("rooms: %v %+v", err, rooms)
	}
	if _, err := ReadMedia(ctx, c, &AdminLogin{}); err == nil || !strings.Contains(err.Error(), "needs SSH") {
		t.Errorf("media went somewhere: %v", err)
	}
	srv.Close()
	if _, err := ListRooms(ctx, c, &AdminLogin{}); err == nil || !strings.Contains(err.Error(), "doesn't answer") {
		t.Errorf("down: %v", err)
	}
	c.APIToken = ""
	if _, err := ListRooms(ctx, c, &AdminLogin{}); err == nil || !strings.Contains(err.Error(), "token") {
		t.Errorf("no token: %v", err)
	}
}
