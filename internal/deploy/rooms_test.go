package deploy

import (
	"testing"
	"time"
)

func TestParseRooms(t *testing.T) {
	out := `{"rooms": [
		{"room_id": "!a:x.org", "name": "Lounge", "canonical_alias": "#lounge:x.org", "joined_members": 12, "joined_local_members": 3,
		 "state_events": 80, "public": true, "encryption": null, "federatable": true, "blocked": true,
		 "created": 1700000000000, "media": [172, 24100000], "data": 900000000, "active": 1700000000000, "pulse": [40, 10]},
		{"room_id": "!b:x.org", "name": null, "canonical_alias": null, "joined_members": 2, "encryption": "m.megolm.v1.aes-sha2",
		 "room_type": "m.space", "children": ["!a:x.org"]}
	], "token": "t"}`
	rooms, err := parseRooms([]byte(out))
	if err != nil || len(rooms) != 2 {
		t.Fatal(rooms, err)
	}
	if r := rooms[0]; r.Title() != "Lounge" || r.Members != 12 || r.Local != 3 || !r.Blocked || r.Encrypted || !r.Public {
		t.Errorf("%+v", r)
	}
	if r := rooms[0]; r.Created.UnixMilli() != 1700000000000 || r.MediaCount != 172 || r.MediaBytes != 24100000 || r.Bytes() != 924100000 {
		t.Errorf("dates and media: %+v", r)
	}
	if rooms[0].Week != 40 || rooms[0].LastWeek != 10 || rooms[1].Week != -1 {
		t.Errorf("pulse: %d/%d, %d", rooms[0].Week, rooms[0].LastWeek, rooms[1].Week)
	}
	if r := rooms[1]; !r.Space() || len(r.Children) != 1 || rooms[0].Space() {
		t.Errorf("space: %+v", r)
	}
	if r := rooms[1]; r.Title() != "!b:x.org" || !r.Encrypted || r.MediaCount != -1 || !r.Created.IsZero() || r.DataBytes != -1 || r.Bytes() != 0 {
		t.Errorf("%+v", r)
	}
}

func TestRoomProblems(t *testing.T) {
	now := time.UnixMilli(1700000000000).AddDate(2, 0, 0)
	rooms, _ := parseRooms([]byte(`{"rooms": [{"room_id": "!a:x", "joined_local_members": 0, "state_events": 20000, "active": 1700000000000},
		{"room_id": "!b:x", "joined_local_members": 0, "blocked": true}, {"room_id": "!c:x", "joined_local_members": 1}]}`))
	if p := rooms[0].Problems(now); len(p) != 3 || p[1] != "quiet for 24 months" {
		t.Errorf("abandoned, quiet and heavy: %q", p)
	}
	if p := rooms[1].Problems(now); len(p) != 0 {
		t.Errorf("a blocked room nobody's in is fine: %q", p)
	}
	if p := rooms[2].Problems(now); len(p) != 0 {
		t.Errorf("unknown activity isn't quiet: %q", p)
	}
}

// A person's first membership says the room they came in by, and who
// invited them, unless they joined it on their own.
func TestFirstRoom(t *testing.T) {
	d, err := parseUserDetails([]byte(`{"db": {"first": ["!a:x", "@alice:x", "invite"]}}`), "@bob:x")
	if err != nil || d.FirstRoom != "!a:x" || d.InvitedBy != "@alice:x" {
		t.Errorf("%+v %v", d, err)
	}
	d, _ = parseUserDetails([]byte(`{"db": {"first": ["!a:x", "@bob:x", "join"]}}`), "@bob:x")
	if d.FirstRoom != "!a:x" || d.InvitedBy != "" {
		t.Errorf("joined alone: %+v", d)
	}
}
