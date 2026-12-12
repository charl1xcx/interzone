package deploy

import (
	"context"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"interzone/internal/config"
)

// Replies as Continuwuity v26.9's bot sends them.
func TestBotReply(t *testing.T) {
	got, err := botReply("Found 2 local user account(s):\n```\n@admin:cw.test\n@conduit:cw.test\n```")
	if err != nil || strings.Join(lines(got), ",") != "@admin:cw.test,@conduit:cw.test" {
		t.Errorf("users list: %q %v", got, err)
	}
	got, _ = botReply("```\n\"@bob:cw.test\"\n\"@conduit:cw.test\"\n\n```\n\nQuery completed in 33.367µs")
	if strings.Join(lines(got), ",") != "@bob:cw.test,@conduit:cw.test" {
		t.Errorf("raw keys: %q", got)
	}
	if _, err := botReply("Command failed with error:\n```\nUser is not in any rooms.\n```"); err == nil || !strings.Contains(err.Error(), "User is not in any rooms.") {
		t.Errorf("failure: %v", err)
	}
	if safeArg("p w") == nil || safeArg(`a"b`) == nil || safeArg("abc123") != nil {
		t.Error("safeArg")
	}
}

// Against a real Continuwuity: IZ_CW_BASE, IZ_CW_TOKEN (an account in the
// admin room) and IZ_CW_DOMAIN. It creates, changes and deactivates users.
func TestAdminRoomLive(t *testing.T) {
	base, tok, domain := os.Getenv("IZ_CW_BASE"), os.Getenv("IZ_CW_TOKEN"), os.Getenv("IZ_CW_DOMAIN")
	if base == "" {
		t.Skip("set IZ_CW_BASE, IZ_CW_TOKEN and IZ_CW_DOMAIN to try a Continuwuity")
	}
	old := adminAPIBase
	adminAPIBase = func(*config.Config) string { return base }
	defer func() { adminAPIBase = old }()
	c := &config.Config{Homeserver: "continuwuity", Domain: domain, APIToken: tok}
	ctx := context.Background()
	login := &AdminLogin{}
	run := strconv.FormatInt(time.Now().Unix()%1e6, 10) // fresh names each run
	carol, dave := "@carol"+run+":"+domain, "@dave"+run+":"+domain
	if err := UpdateUser(ctx, c, login, carol, map[string]any{"password": "pw-carol-1", "admin": true}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateUser(ctx, c, login, carol, map[string]any{"password": "pw-carol-2", "logout_devices": true}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateUser(ctx, c, login, carol, map[string]any{"admin": false}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateUser(ctx, c, login, dave, map[string]any{"password": "pw-dave-1", "admin": false}); err != nil {
		t.Fatal(err)
	}
	if err := UpdateUser(ctx, c, login, dave, map[string]any{"deactivated": true}); err != nil {
		t.Fatal(err)
	}
	if err := SignOutEverywhere(ctx, c, login, carol); err != nil {
		t.Fatal(err)
	}
	l, err := ListUsers(ctx, c, login)
	if err != nil {
		t.Fatal(err)
	}
	state := map[string]string{}
	for _, u := range l.Users {
		state[u.ID] = map[bool]string{true: "admin", false: ""}[u.Admin] + map[bool]string{true: "dead", false: ""}[u.Deactivated]
	}
	if state[carol] != "" || state[dave] != "dead" || state["@admin:"+domain] != "admin" {
		t.Errorf("users: %v", state)
	}
	if _, bot := state["@conduit:"+domain]; bot || l.Rooms < 1 {
		t.Errorf("bot listed, or no rooms: %v, %d rooms", state, l.Rooms)
	}
	rooms, err := ListRooms(ctx, c, login)
	if err != nil || len(rooms) == 0 {
		t.Fatalf("rooms: %v %v", rooms, err)
	}
	var test Room
	for _, r := range rooms {
		if r.Name == "Test Room" {
			test = r
		}
	}
	if test.ID == "" || test.Local != -1 || len(test.Problems(test.Active)) != 0 {
		b, _ := json.Marshal(rooms)
		t.Fatalf("Test Room: %s", b)
	}
	if err := BlockRoom(ctx, c, login, test.ID, true); err != nil {
		t.Fatal(err)
	}
	rooms, _ = ListRooms(ctx, c, login)
	banned := false
	for _, r := range rooms {
		banned = banned || r.ID == test.ID && r.Blocked
	}
	if err := BlockRoom(ctx, c, login, test.ID, false); err != nil || !banned {
		t.Errorf("ban: listed banned %v, unban %v", banned, err)
	}
	if err := UpdateUser(ctx, c, login, dave, map[string]any{"deactivated": false}); err == nil {
		t.Error("reactivating seemed to work")
	}
}
