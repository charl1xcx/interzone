package deploy

import "testing"

func TestParseMedia(t *testing.T) {
	m, err := parseMedia([]byte(`{"local": [4512, 12000000000, 9000000000, 5000000000, 1000000000], "remote": [90000, 31000000000, 25000000000, 22000000000, 9000000000],
		"quarantined": 3, "users": [["@alice:x", 120, 800000000, 1700000000000]], "servers": [["matrix.org", 5000, 9000000000, 1700000000000], ["bad"]], "token": "t"}`))
	if err != nil {
		t.Fatal(err)
	}
	if m.Local.Count != 4512 || m.Remote.Idle90 != 22000000000 || m.Quarantined != 3 {
		t.Errorf("totals: %+v", m)
	}
	if len(m.Users) != 1 || m.Users[0].Bytes != 800000000 || m.Users[0].Last.UnixMilli() != 1700000000000 || len(m.Servers) != 1 {
		t.Errorf("owners: %+v %+v", m.Users, m.Servers)
	}
}
