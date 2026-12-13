package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"time"

	"interzone/internal/config"
)

// Report is a message someone reported to this server's admins.
type Report struct {
	ID       int64
	At       time.Time
	Room     string // its ID
	RoomName string
	Event    string
	Reporter string
	Sender   string
	Reason   string
	Score    int // -100 (most offensive) to 0, when the app asked
	Body     string
	Type     string // msgtype or event type, when Body is empty
}

// ListReports returns the reports, newest first, with what each message said.
func ListReports(ctx context.Context, c *config.Config, login *AdminLogin) ([]Report, error) {
	out, err := adminCall(ctx, c, login, map[string]any{"op": "reports"})
	if err != nil {
		return nil, err
	}
	return parseReports(out)
}

func parseReports(out []byte) ([]Report, error) {
	var v struct {
		Reports []struct {
			ID       int64  `json:"id"`
			At       int64  `json:"received_ts"`
			Room     string `json:"room_id"`
			Name     string `json:"name"`
			Alias    string `json:"canonical_alias"`
			Event    string `json:"event_id"`
			Reporter string `json:"user_id"`
			Sender   string `json:"sender"`
			Reason   string `json:"reason"`
			Score    *int   `json:"score"`
			JSON     struct {
				Type    string `json:"type"`
				Content struct {
					MsgType string `json:"msgtype"`
					Body    string `json:"body"`
				} `json:"content"`
			} `json:"event_json"`
		} `json:"reports"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the reports: %w", err)
	}
	var rs []Report
	for _, r := range v.Reports {
		name := r.Name
		if name == "" {
			name = r.Alias
		}
		rep := Report{ID: r.ID, At: msTime(r.At), Room: r.Room, RoomName: Printable(name), Event: r.Event, Reporter: r.Reporter,
			Sender: r.Sender, Reason: Printable(r.Reason), Body: strings.TrimSpace(Printable(r.JSON.Content.Body)), Type: r.JSON.Content.MsgType}
		if rep.Type == "" {
			rep.Type = r.JSON.Type
		}
		if r.Score != nil {
			rep.Score = *r.Score
		}
		rs = append(rs, rep)
	}
	return rs, nil
}

// DismissReport deletes the report, leaving the message alone.
func DismissReport(ctx context.Context, c *config.Config, login *AdminLogin, id int64) error {
	return roomCall(ctx, c, login, "DELETE", fmt.Sprintf("/_synapse/admin/v1/event_reports/%d", id), nil)
}

// RedactUserIn deletes everything a user of this server sent in the room
// (Synapse 1.116 or later); it runs in the background there.
func RedactUserIn(ctx context.Context, c *config.Config, login *AdminLogin, user, room string) error {
	return roomCall(ctx, c, login, "POST", "/_synapse/admin/v1/user/"+url.PathEscape(user)+"/redact", map[string]any{"rooms": []string{room}})
}

// NoticesVar turns on Synapse's server notices, which SendNotice needs.
const NoticesVar = "matrix_synapse_server_notices_enabled"

// NoticesOn is whether Synapse sends server notices.
// A server interzone doesn't deploy is asked: its config can't be changed from here.
func NoticesOn(c *config.Config) bool { return c.APIOnly || c.Overrides[NoticesVar] == "true" }

// SendNotice sends text to each user as a server notice: a message from
// the server, in a room of its own they can't leave or answer in.
func SendNotice(ctx context.Context, c *config.Config, login *AdminLogin, users []string, text string) error {
	var calls []map[string]any
	for _, u := range users {
		calls = append(calls, map[string]any{"method": "POST", "path": "/_synapse/admin/v1/send_server_notice",
			"body": map[string]any{"user_id": u, "content": map[string]any{"msgtype": "m.text", "body": text}}})
	}
	if len(calls) == 0 {
		return nil
	}
	_, err := adminCall(ctx, c, login, map[string]any{"op": "calls", "calls": calls})
	if err != nil && strings.Contains(err.Error(), "not enabled") {
		if c.APIOnly {
			return fmt.Errorf("server notices are off there: set server_notices in its homeserver.yaml")
		}
		return fmt.Errorf("server notices are off: turn them on with m, then Update")
	}
	return err
}

// Session is one of a user's devices, as their server last saw it.
type Session struct {
	ID, Name, IP, Agent string
	LastSeen            time.Time
}

// UserSessions lists a user's devices with where and what from they were last used.
func UserSessions(ctx context.Context, c *config.Config, login *AdminLogin, user string) ([]Session, error) {
	out, err := adminCall(ctx, c, login, map[string]any{"op": "call", "method": "GET", "path": "/_synapse/admin/v2/users/" + url.PathEscape(user) + "/devices"})
	if err != nil {
		return nil, err
	}
	var v struct {
		Result struct {
			Devices []struct {
				ID       string `json:"device_id"`
				Name     string `json:"display_name"`
				IP       string `json:"last_seen_ip"`
				Agent    string `json:"last_seen_user_agent"`
				LastSeen int64  `json:"last_seen_ts"`
			} `json:"devices"`
		} `json:"result"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the sessions: %w", err)
	}
	var ss []Session
	for _, d := range v.Result.Devices {
		ss = append(ss, Session{ID: d.ID, Name: Printable(d.Name), IP: d.IP, Agent: Printable(d.Agent), LastSeen: msTime(d.LastSeen)})
	}
	return ss, nil
}

// DeactivateUsers deactivates every one of users: in one go through the
// admin API, else one at a time.
func DeactivateUsers(ctx context.Context, c *config.Config, login *AdminLogin, users []string) error {
	if UsesMAS(c) || RoomAdmin(c) {
		for _, u := range users {
			if err := UpdateUser(ctx, c, login, u, map[string]any{"deactivated": true}); err != nil {
				return fmt.Errorf("%s: %w", u, err)
			}
		}
		return nil
	}
	var calls []map[string]any
	for _, u := range users {
		calls = append(calls, map[string]any{"method": "PUT", "path": "/_synapse/admin/v2/users/" + url.PathEscape(u), "body": map[string]any{"deactivated": true}})
	}
	if len(calls) == 0 {
		return nil
	}
	_, err := adminCall(ctx, c, login, map[string]any{"op": "calls", "calls": calls})
	return err
}

// DBSize is how big Synapse's database is, and its biggest tables.
type DBSize struct {
	Total  int64
	Tables []DBTable
}

// DBTable is a table's size on disk, indexes included.
type DBTable struct {
	Name  string
	Bytes int64
}

// ReadDBSize asks the database itself, over SSH (Synapse only).
func ReadDBSize(ctx context.Context, c *config.Config, login *AdminLogin) (*DBSize, error) {
	if c.APIOnly {
		return nil, fmt.Errorf("the database's size needs SSH")
	}
	out, e, err := adminOverSSH(ctx, c, login, map[string]any{"op": "db", "parts": []string{"db_size"}}, false)
	if err != nil {
		return nil, err
	}
	if e.Error != "" {
		return nil, fmt.Errorf("%s", e.Error)
	}
	return parseDBSize(out)
}

func parseDBSize(out []byte) (*DBSize, error) {
	var v struct {
		DB struct {
			Size *struct {
				Total  int64    `json:"total"`
				Tables [][2]any `json:"tables"`
			} `json:"db_size"`
		} `json:"db"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("couldn't read the database's size: %w", err)
	}
	if v.DB.Size == nil {
		return nil, fmt.Errorf("couldn't read the database's size")
	}
	d := &DBSize{Total: v.DB.Size.Total}
	for _, t := range v.DB.Size.Tables {
		name, _ := t[0].(string)
		n, _ := t[1].(float64)
		d.Tables = append(d.Tables, DBTable{name, int64(n)})
	}
	return d, nil
}

// Activity is how many messages this server's people sent each day (UTC
// midnight) over the last year, and how many people it has: accounts, and
// those seen in the last 30 days.
type Activity struct {
	Days           map[time.Time]int
	People, Active int
}

// ReadActivity reads the Activity from Synapse's database over SSH.
func ReadActivity(ctx context.Context, c *config.Config, login *AdminLogin) (*Activity, error) {
	if c.APIOnly || c.Homeserver != "synapse" {
		return nil, fmt.Errorf("messages a day come from Synapse's database, over SSH")
	}
	out, e, err := adminOverSSH(ctx, c, login, map[string]any{"op": "db", "parts": []string{"daily", "people"}}, false)
	if err != nil {
		return nil, err
	}
	if e.Error != "" {
		return nil, fmt.Errorf("%s", e.Error)
	}
	return parseActivity(out)
}

func parseActivity(out []byte) (*Activity, error) {
	var v struct {
		DB struct {
			Daily  *map[string]int `json:"daily"`
			People struct {
				All, Active int
			} `json:"people"`
		} `json:"db"`
	}
	if err := json.Unmarshal(out, &v); err != nil || v.DB.Daily == nil {
		return nil, fmt.Errorf("couldn't count the messages a day")
	}
	days := map[time.Time]int{}
	for d, n := range *v.DB.Daily {
		if i, err := strconv.ParseInt(d, 10, 64); err == nil {
			days[time.Unix(i*86400, 0).UTC()] = n
		}
	}
	return &Activity{Days: days, People: v.DB.People.All, Active: v.DB.People.Active}, nil
}
