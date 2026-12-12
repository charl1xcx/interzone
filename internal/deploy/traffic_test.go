package deploy

import "testing"

func TestParseTraffic(t *testing.T) {
	nginx := `1765533600.100000 vps matrix-synapse-reverse-proxy-companion[9]: 172.18.0.5 - - [12/Dec/2026:10:00:00 +0000] "GET /_matrix/client/v3/sync?since=s1 HTTP/1.1" 200 12 "-" "Element" "203.0.113.9" "matrix.example.org" "client" "x" "200" "0.1" "0.1"
1765533601.000000 vps matrix-synapse-reverse-proxy-companion[9]: 172.18.0.5 - - [12/Dec/2026:10:00:01 +0000] "PUT /_matrix/federation/v1/send/1 HTTP/1.1" 200 2 "-" "Synapse" "198.51.100.7, 172.18.0.2" "matrix.example.org" "fed" "x" "200" "0.1" "0.1"
1765533602.000000 vps matrix-synapse-reverse-proxy-companion[9]: 172.18.0.5 - - [12/Dec/2026:10:00:02 +0000] "GET /health HTTP/1.1" 200 2 "-" "curl" "-" "-" "-" "-" "-" "-" "-"
-- cursor: s=abc;i=1
== ips
@alice:example.org 203.0.113.9
@bob:example.org ::ffff:203.0.113.9
`
	r := parseTraffic([]byte(nginx))
	if r.Exact || len(r.Hits) != 2 || r.Cursor != "s=abc;i=1" {
		t.Fatalf("nginx: %+v", r)
	}
	if h := r.Hits[0]; h.IP.String() != "203.0.113.9" || h.Fed || h.Who != "" {
		t.Errorf("client hit: %+v", h)
	}
	if h := r.Hits[1]; h.IP.String() != "198.51.100.7" || !h.Fed {
		t.Errorf("federation hit: %+v", h)
	}
	if len(r.Seen) != 2 || r.Seen[1].IP != r.Hits[0].IP {
		t.Errorf("both users behind 203.0.113.9, unmapped: %v", r.Seen)
	}

	exact := `1765533603.000000 vps matrix-synapse[7]: 2026-12-12 10:00:03,123 - synapse.access.http.8008 - 465 - INFO - GET-12 - 203.0.113.9 - 8008 - {@alice:example.org} Processed request: 0.002sec/0.000sec (0.001sec, 0.000sec) (0.000sec/0.001sec/2) 123B 200 "GET /_matrix/client/v3/sync HTTP/1.1" "Element" [0 dbevts]
1765533604.000000 vps matrix-synapse[7]: 2026-12-12 10:00:04,123 - synapse.access.http.8008 - 465 - INFO - PUT-13 - ::ffff:198.51.100.7 - 8008 - {matrix.org} Processed request: 0.002sec 2B 200 "PUT /_matrix/federation/v1/send/1 HTTP/1.1" "Synapse" [0 dbevts]
1765533605.000000 vps matrix-synapse[7]: 2026-12-12 10:00:05,123 - synapse.access.http.8008 - 465 - INFO - GET-14 - 192.0.2.1 - 8008 - {None} Processed request: 0.001sec 2B 200 "GET /_matrix/client/versions HTTP/1.1" "x" [0 dbevts]
` + nginx
	r = parseTraffic([]byte(exact))
	if !r.Exact || len(r.Hits) != 2 {
		t.Fatalf("exact: %+v", r)
	}
	if h := r.Hits[0]; h.Who != "@alice:example.org" || h.Fed {
		t.Errorf("user hit: %+v", h)
	}
	if h := r.Hits[1]; h.Who != "matrix.org" || !h.Fed || h.IP.String() != "198.51.100.7" {
		t.Errorf("server hit: %+v", h)
	}
}

func TestParseHistory(t *testing.T) {
	r := parseHistory([]byte("== exact\n1765533600 1 ::ffff:198.51.100.7 matrix.org 40\n1765532400 0 203.0.113.9 @alice:example.org 12\nbad line\n1765532400 0 nope - 1\n"))
	if !r.Exact || len(r.Hits) != 2 {
		t.Fatalf("%+v", r)
	}
	h := r.Hits[0]
	if h.Who != "@alice:example.org" || h.Fed || h.N != 12 || h.At.Unix() != 1765532400 || !r.Hits[1].Fed || r.Hits[1].IP.String() != "198.51.100.7" {
		t.Errorf("%+v", r.Hits)
	}
}
