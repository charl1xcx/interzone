package deploy

import (
	"testing"
	"time"
)

func TestParseFederation(t *testing.T) {
	f, err := parseFederation([]byte(`{"self": "203.0.113.5", "servers": [
		{"name": "ok.example", "addr": "198.51.100.1", "rooms": 3, "users": 7, "software": ["Synapse", "1.120.0"]},
		{"name": "down.example", "addr": "", "failure": 1700000000000, "retry_last": 1700000000000, "retry_interval": 600000}]}`))
	if err != nil {
		t.Fatal(err)
	}
	ok, down := f.Servers[0], f.Servers[1]
	if f.Self.String() != "203.0.113.5" || ok.Addr.String() != "198.51.100.1" || ok.Software != "Synapse" || ok.Users != 7 || down.Addr.IsValid() {
		t.Fatalf("parsed %+v", f)
	}
	at := time.UnixMilli(1700000000000)
	for when, want := range map[time.Time]string{at: "backing off", at.Add(11 * time.Minute): "failing"} {
		if got := down.Status(when); got != want {
			t.Errorf("at %v: %s, want %s", when, got, want)
		}
	}
	if ok.Status(at) != "working" {
		t.Error("a server without failures should be working")
	}
}
