package deploy

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"testing"
	"time"

	"interzone/internal/config"
)

// The reports op lists the reports and fetches what each message said;
// sessions and notices go through the API as plain calls.
func TestReportsOverAPI(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 isn't installed")
	}
	t.Setenv("no_proxy", "127.0.0.1")
	var posts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/_synapse/admin/v1/event_reports":
			_, _ = io.WriteString(w, `{"event_reports": [{"id": 7, "received_ts": 1765500000000, "room_id": "!r:x", "name": "Lobby",
				"event_id": "$e", "user_id": "@bob:x", "sender": "@spam:x", "reason": "spam", "score": -100}], "total": 1}`)
		case r.URL.Path == "/_synapse/admin/v1/event_reports/7":
			_, _ = io.WriteString(w, `{"id": 7, "event_json": {"type": "m.room.message", "content": {"msgtype": "m.text", "body": "buy crypto\u0007"}}}`)
		case strings.HasSuffix(r.URL.Path, "/devices"):
			_, _ = io.WriteString(w, `{"devices": [{"device_id": "D1", "display_name": "Element", "last_seen_ip": "203.0.113.5", "last_seen_ts": 1765500000000, "last_seen_user_agent": "Element/1.0"}], "total": 1}`)
		case r.Method == "POST":
			b, _ := io.ReadAll(r.Body)
			posts = append(posts, r.URL.Path+" "+string(b))
			_, _ = io.WriteString(w, `{"event_id": "$n"}`)
		default:
			w.WriteHeader(404)
			_, _ = io.WriteString(w, `{"errcode": "M_NOT_FOUND", "error": "no"}`)
		}
	}))
	defer srv.Close()
	old := adminAPIBase
	adminAPIBase = func(*config.Config) string { return srv.URL }
	defer func() { adminAPIBase = old }()
	c := &config.Config{Homeserver: "synapse", APIToken: "pasted", Overrides: map[string]string{SynapseAdminAPIVar: "true"}}
	ctx, login := context.Background(), &AdminLogin{}

	rs, err := ListReports(ctx, c, login)
	if err != nil || len(rs) != 1 {
		t.Fatalf("%v %+v", err, rs)
	}
	if r := rs[0]; r.ID != 7 || r.RoomName != "Lobby" || r.Sender != "@spam:x" || r.Body != "buy crypto" || r.Score != -100 || r.At.IsZero() {
		t.Errorf("report: %+v", r)
	}
	if err := SendNotice(ctx, c, login, []string{"@a:x", "@b:x"}, "down at 22:00"); err != nil || len(posts) != 2 ||
		!strings.Contains(posts[1], `"user_id": "@b:x"`) || !strings.Contains(posts[1], `"body": "down at 22:00"`) {
		t.Errorf("notice: %v %q", err, posts)
	}
}

func TestParseDBSize(t *testing.T) {
	d, err := parseDBSize([]byte(`{"db": {"db_size": {"total": 1000, "tables": [["state_groups_state", 600], ["event_json", 200]]}}}`))
	if err != nil || d.Total != 1000 || len(d.Tables) != 2 || d.Tables[0] != (DBTable{"state_groups_state", 600}) {
		t.Errorf("%v %+v", err, d)
	}
	if _, err := parseDBSize([]byte(`{"db": {"db_size": null}}`)); err == nil {
		t.Error("no size, no error")
	}
}

func TestParseActivity(t *testing.T) {
	a, err := parseActivity([]byte(`{"db": {"daily": {"20798": 2, "20800": 1}, "people": {"all": 40, "active": 12}}}`))
	if err != nil || len(a.Days) != 2 || a.Days[time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)] != 2 || a.People != 40 || a.Active != 12 {
		t.Fatalf("%+v %v", a, err)
	}
	a, err = parseActivity([]byte(`{"db": {"daily": {}, "room_daily": [{"id": "!a:x", "name": "Lobby", "days": {"20798": 7}}, {"id": "!b:x", "name": "", "days": {}}]}}`))
	if err != nil || len(a.Rooms) != 2 || a.Rooms[0].Name != "Lobby" || a.Rooms[0].Days[time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC)] != 7 || a.Rooms[1].ID != "!b:x" {
		t.Fatalf("rooms: %+v %v", a, err)
	}
	if _, err := parseActivity([]byte(`{"db": {}}`)); err == nil {
		t.Fatal("no daily part read as no messages")
	}
}
