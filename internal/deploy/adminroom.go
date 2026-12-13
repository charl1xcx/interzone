package deploy

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"interzone/internal/config"
	"interzone/internal/logx"
)

// Continuwuity and Conduit have no admin API: they're run with commands in
// their admin room (#admins:domain), answered by their bot
// (@conduit:domain): "!admin users list" on Continuwuity,
// "@conduit:domain: list-local-users" on Conduit. These turn the admin ops
// Users and Rooms use into those commands, and the bot's replies into what
// Synapse's admin script returns, so the rest is the same.

// RoomAdmin is whether the homeserver is administered through its admin room.
func RoomAdmin(c *config.Config) bool {
	return c.Homeserver == "continuwuity" || c.Homeserver == "conduit"
}

type adminRoom struct {
	c       *config.Config
	conduit bool // Conduit's commands, else Continuwuity's
	base    string
	http    *http.Client
	room    string
	since   string
}

func (a *adminRoom) bot() string { return "@conduit:" + a.c.Domain }

// cmd is a command in the server's own words.
func (a *adminRoom) cmd(continuwuity, conduit string) string {
	if a.conduit {
		return conduit
	}
	return continuwuity
}

func (a *adminRoom) call(ctx context.Context, method, path string, body any, out any) error {
	return a.callAs(ctx, a.c.APIToken, method, path, body, out)
}

func (a *adminRoom) callAs(ctx context.Context, token, method, path string, body any, out any) error {
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, a.base+path, rd)
	if err != nil {
		return err
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := a.http.Do(req)
	if err != nil {
		return fmt.Errorf("the homeserver doesn't answer at %s: %w", a.base, err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode != 200 {
		var e struct{ Errcode, Error string }
		_ = json.Unmarshal(b, &e)
		if e.Errcode == "M_UNKNOWN_TOKEN" {
			return fmt.Errorf("the admin token pasted in Users was refused: paste a new one (k in Users)")
		}
		return fmt.Errorf("%s %s: %s", method, strings.SplitN(path, "?", 2)[0], cmpOr(e.Error, resp.Status))
	}
	if out != nil {
		return json.Unmarshal(b, out)
	}
	return nil
}

func cmpOr(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func openAdminRoom(ctx context.Context, c *config.Config) (*adminRoom, error) {
	if c.APIToken == "" {
		return nil, fmt.Errorf("%s is run from its admin room: press k on Users and paste the token of an account in it", hsName(c.Homeserver))
	}
	tr := http.DefaultTransport.(*http.Transport).Clone()
	if c.SSL.Mode == "selfsigned" {
		tr.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}
	a := &adminRoom{c: c, conduit: c.Homeserver == "conduit", base: adminAPIBase(c), http: &http.Client{Transport: logx.Transport(tr), Timeout: 60 * time.Second}}
	var dir struct {
		RoomID string `json:"room_id"`
	}
	if err := a.call(ctx, "GET", "/_matrix/client/v3/directory/room/"+url.PathEscape("#admins:"+c.Domain), nil, &dir); err != nil {
		return nil, err
	}
	a.room = dir.RoomID
	var s struct {
		NextBatch string `json:"next_batch"`
	}
	if err := a.call(ctx, "GET", "/_matrix/client/v3/sync?timeout=0&filter="+url.QueryEscape(a.filter()), nil, &s); err != nil {
		return nil, err
	}
	a.since = s.NextBatch
	return a, nil
}

func (a *adminRoom) filter() string {
	f, _ := json.Marshal(map[string]any{"room": map[string]any{"rooms": []string{a.room}, "timeline": map[string]any{"limit": 50},
		"state": map[string]any{"lazy_load_members": true}}, "presence": map[string]any{"not_types": []string{"*"}}, "account_data": map[string]any{"not_types": []string{"*"}}})
	return string(f)
}

var codeBlock = regexp.MustCompile("(?s)```[a-z]*\n(.*?)```")

// run sends a command and returns the bot's reply: its code block when it
// has one, else the whole of it.
func (a *adminRoom) run(ctx context.Context, cmd string) (string, error) {
	var sent struct {
		EventID string `json:"event_id"`
	}
	txn := "interzone" + strconv.FormatInt(time.Now().UnixNano(), 36)
	prefix := "!admin "
	if a.conduit {
		prefix = a.bot() + ": "
	}
	if err := a.call(ctx, "PUT", "/_matrix/client/v3/rooms/"+url.PathEscape(a.room)+"/send/m.room.message/"+txn,
		map[string]string{"msgtype": "m.text", "body": prefix + cmd}, &sent); err != nil {
		return "", err
	}
	after := false // our command has come by: Conduit's bot answers next, though not as a reply
	deadline := time.Now().Add(2 * time.Minute)
	for time.Now().Before(deadline) {
		var s struct {
			NextBatch string `json:"next_batch"`
			Rooms     struct {
				Join map[string]struct {
					Timeline struct {
						Events []struct {
							Type    string `json:"type"`
							Sender  string `json:"sender"`
							EventID string `json:"event_id"`
							Content struct {
								Body      string `json:"body"`
								RelatesTo struct {
									InReplyTo struct {
										EventID string `json:"event_id"`
									} `json:"m.in_reply_to"`
								} `json:"m.relates_to"`
							} `json:"content"`
						} `json:"events"`
					} `json:"timeline"`
				} `json:"join"`
			} `json:"rooms"`
		}
		if err := a.call(ctx, "GET", "/_matrix/client/v3/sync?timeout=10000&since="+url.QueryEscape(a.since)+"&filter="+url.QueryEscape(a.filter()), nil, &s); err != nil {
			return "", err
		}
		a.since = s.NextBatch
		for _, e := range s.Rooms.Join[a.room].Timeline.Events {
			if e.EventID == sent.EventID {
				after = true
				continue
			}
			if e.Type == "m.room.message" && (e.Content.RelatesTo.InReplyTo.EventID == sent.EventID || after && e.Sender == a.bot()) {
				return botReply(e.Content.Body)
			}
		}
	}
	return "", fmt.Errorf("%s's bot didn't answer %q", hsName(a.c.Homeserver), cmd)
}

// botReply is a reply's code block, or its text; a failed command is an error.
func botReply(body string) (string, error) {
	text := body
	if m := codeBlock.FindStringSubmatch(body); m != nil {
		text = m[1]
	}
	if strings.HasPrefix(body, "Command failed") || strings.HasPrefix(body, "error:") {
		return "", fmt.Errorf("the admin room: %s", strings.TrimSpace(text))
	}
	return text, nil
}

// lines are a reply's non-empty lines, quotes taken off.
func lines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.Trim(strings.TrimSpace(l), `"`); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// safeArg is a word the bot's command line takes as one argument.
func safeArg(s string) error {
	if s == "" || strings.ContainsAny(s, " \t\n\"'`\\") {
		return fmt.Errorf("the admin room's commands can't take %q: no spaces or quotes", s)
	}
	return nil
}

// adminRoomCall does an admin op through the admin room.
func adminRoomCall(ctx context.Context, c *config.Config, req map[string]any) (json.RawMessage, error) {
	a, err := openAdminRoom(ctx, c)
	if err != nil {
		return nil, err
	}
	op, _ := req["op"].(string)
	user, _ := req["user"].(string)
	do := func(cmds ...string) (json.RawMessage, error) {
		for _, cmd := range cmds {
			if _, err := a.run(ctx, cmd); err != nil {
				return nil, err
			}
		}
		return json.RawMessage(`{"ok": true}`), nil
	}
	switch op {
	case "list":
		return a.users(ctx)
	case "rooms":
		return a.rooms(ctx)
	case "logout_all":
		if err := safeArg(user); err != nil {
			return nil, err
		}
		if a.conduit {
			break
		}
		return do("users logout " + user)
	case "update":
		body, _ := req["body"].(map[string]any)
		return a.update(ctx, user, body)
	case "call":
		path, _ := req["path"].(string)
		body, _ := req["body"].(map[string]any)
		if id, ok := strings.CutSuffix(strings.TrimPrefix(path, "/_synapse/admin/v1/rooms/"), "/block"); ok && req["method"] == "PUT" && !a.conduit {
			id, _ = url.PathUnescape(id)
			if body["block"] == true {
				return do("rooms moderation ban-room " + id)
			}
			return do("rooms moderation unban-room " + id)
		}
	}
	return nil, fmt.Errorf("%s's admin room can't do that", hsName(c.Homeserver))
}

func (a *adminRoom) users(ctx context.Context) (json.RawMessage, error) {
	all, err := a.run(ctx, a.cmd("users list", "list-local-users"))
	if err != nil {
		return nil, err
	}
	isDead := map[string]bool{}
	if !a.conduit { // Conduit's list leaves deactivated accounts out
		dead, err := a.run(ctx, "query raw raw-keys userid_deactivated")
		if err != nil {
			return nil, err
		}
		for _, l := range lines(dead) {
			isDead[l] = true
		}
	}
	// Server admins are the admin room's members.
	var members struct {
		Joined map[string]any `json:"joined"`
	}
	if err := a.call(ctx, "GET", "/_matrix/client/v3/rooms/"+url.PathEscape(a.room)+"/joined_members", nil, &members); err != nil {
		return nil, err
	}
	rooms, err := a.roomList(ctx)
	if err != nil {
		return nil, err
	}
	var users []map[string]any
	for _, id := range lines(all) {
		if !strings.HasPrefix(id, "@") || id == a.bot() {
			continue // the reply's heading, or the server's own bot
		}
		_, admin := members.Joined[id]
		users = append(users, map[string]any{"name": id, "admin": admin, "deactivated": isDead[id], "rooms": -1, "devices": -1})
	}
	return json.Marshal(map[string]any{"users": users, "rooms": len(rooms)})
}

// roomList is every room the server knows, a page a command.
func (a *adminRoom) roomList(ctx context.Context) ([]map[string]any, error) {
	var out []map[string]any
	seen := map[string]bool{}
	for page := 1; page <= 100; page++ {
		got, err := a.run(ctx, a.cmd("rooms list --include-empty "+strconv.Itoa(page), "list-rooms")) // banned rooms are empty
		if err != nil {
			if strings.Contains(err.Error(), "No more rooms") {
				break // past the last page
			}
			return nil, err
		}
		n := 0
		for _, l := range lines(got) {
			f := strings.Split(l, "\t")
			if !strings.HasPrefix(f[0], "!") || seen[f[0]] {
				continue
			}
			seen[f[0]] = true
			r := map[string]any{"room_id": f[0], "joined_local_members": -1, "federatable": true}
			for _, x := range f[1:] {
				k, v, _ := strings.Cut(x, ": ")
				switch k {
				case "Members":
					r["joined_members"], _ = strconv.Atoi(v)
				case "Name":
					r["name"] = v
				}
			}
			out = append(out, r)
			n++
		}
		if n == 0 || a.conduit { // Conduit lists them all at once
			break
		}
	}
	return out, nil
}

func (a *adminRoom) rooms(ctx context.Context) (json.RawMessage, error) {
	rooms, err := a.roomList(ctx)
	if err != nil {
		return nil, err
	}
	if a.conduit {
		return json.Marshal(map[string]any{"rooms": rooms}) // Conduit can't ban rooms
	}
	banned, err := a.run(ctx, "rooms moderation list-banned-rooms")
	if err != nil && !strings.Contains(err.Error(), "No rooms are banned") { // an empty list is a failure to the bot
		return nil, err
	}
	isBanned := map[string]bool{}
	for _, l := range lines(banned) {
		isBanned[strings.Fields(l)[0]] = true
	}
	for _, r := range rooms {
		r["blocked"] = isBanned[r["room_id"].(string)]
	}
	return json.Marshal(map[string]any{"rooms": rooms})
}

func (a *adminRoom) update(ctx context.Context, user string, body map[string]any) (json.RawMessage, error) {
	if err := safeArg(user); err != nil {
		return nil, err
	}
	local := strings.TrimPrefix(strings.SplitN(user, ":", 2)[0], "@")
	var cmds []string
	pw, hasPW := body["password"].(string)
	if hasPW {
		if err := safeArg(pw); err != nil {
			return nil, fmt.Errorf("the admin room's commands can't take a password with spaces or quotes")
		}
	}
	if a.conduit {
		switch {
		case hasPW && body["logout_devices"] != nil:
			return nil, fmt.Errorf("Conduit's reset-password picks a password itself; set it in Element instead")
		case hasPW:
			if body["admin"] == true {
				return nil, fmt.Errorf("Conduit can't make admins from its admin room: invite them to #admins:%s", a.c.Domain)
			}
			cmds = append(cmds, "create-user "+local+" "+pw)
		case body["deactivated"] == true:
			cmds = append(cmds, "deactivate-user "+user)
		default:
			return nil, fmt.Errorf("Conduit's admin room can't do that")
		}
	}
	switch {
	case a.conduit:
	case hasPW && body["logout_devices"] != nil:
		reset := "users reset-password "
		if body["logout_devices"] == true {
			reset += "--logout "
		}
		cmds = append(cmds, reset+local+" "+pw)
	case hasPW: // a new account
		cmds = append(cmds, "users create "+local+" "+pw)
		if body["admin"] == true {
			cmds = append(cmds, "users make-user-admin "+user)
		}
	case body["admin"] == true:
		cmds = append(cmds, "users make-user-admin "+user)
	case body["admin"] == false:
		// Server admins are the admin room's members; an admin can't kick another.
		cmds = append(cmds, "users force-leave-room "+user+" "+a.room)
	case body["deactivated"] == true:
		cmds = append(cmds, "users deactivate "+user)
	case body["deactivated"] == false:
		return nil, fmt.Errorf("%s can't reactivate an account", hsName(a.c.Homeserver))
	}
	for _, cmd := range cmds {
		if _, err := a.run(ctx, cmd); err != nil {
			return nil, err
		}
	}
	return json.RawMessage(`{"ok": true}`), nil
}
