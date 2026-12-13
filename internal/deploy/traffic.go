package deploy

import (
	"bufio"
	"bytes"
	"context"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"interzone/internal/config"
)

// Live traffic for the maps, from Synapse's units in journald: Synapse's
// own access log when it's on (each request with the user or server that
// made it), else the nginx in front of it (each request with the client's
// address only; user_ips says whose an address is).

// AccessLogVar and AccessLogValue turn on Synapse's access log alone, as
// a Fine-tune override: the rest of Synapse stays at WARNING.
const (
	AccessLogVar   = "matrix_synapse_additional_loggers"
	AccessLogValue = `[{"name": "synapse.access", "level": "INFO"}]`
)

// Hit is one request to the homeserver.
type Hit struct {
	At  time.Time
	IP  netip.Addr // the client's (or calling server's) address
	Who string     // "@user:domain", a server's name, or "" when unknown
	Fed bool       // from another server
	N   int        // requests it stands for, in a replay's buckets (0 is 1)
}

// TrafficRead is what came since the last read.
type TrafficRead struct {
	Hits   []Hit
	Cursor string // where the next read starts
	Exact  bool   // Synapse's access log is on: Who is known
	// Seen is who used which address in the last week (user_ips), when
	// asked: the newest first, so a user's first address is their latest.
	Seen []UserIP
}

type UserIP struct {
	User string
	IP   netip.Addr
}

var (
	// 2026-12-12 10:00:00,123 - synapse.access.http.8008 - 465 - INFO - GET-12 - 203.0.113.9 - 8008 - {@alice:example.org} Processed request: …
	synapseHit = regexp.MustCompile(`synapse\.access\.http\.\d+ - \d+ - INFO - \S+ - (\S+) - \d+ - \{([^}]*)\} Processed request`)
	// 172.18.0.5 - - [12/Dec/2026:10:00:00 +0000] "GET /_matrix/client/v3/sync HTTP/1.1" 200 12 "-" "Element" "203.0.113.9" …
	nginxHit = regexp.MustCompile(`^(\S+) - \S+ \[[^\]]*\] "\S+ (\S+)[^"]*" \d+ \d+ "[^"]*" "[^"]*" "([^"]*)"`)
)

// ReadTraffic reads the requests since cursor ("" for the last minute),
// and with ips whose each address has been.
func ReadTraffic(ctx context.Context, t config.Target, cursor string, ips bool) (*TrafficRead, error) {
	script := `if [ -n "$IZ_CUR" ]; then set -- --after-cursor="$IZ_CUR"; else set -- --since=-60s; fi
journalctl -q -u 'matrix-synapse*' -o short-unix --show-cursor "$@" 2>/dev/null || journalctl -q -u 'matrix-synapse*' -o short-unix --show-cursor --since=-60s
if [ "$IZ_IPS" = 1 ]; then
  echo '== ips'
  docker exec --env-file=/matrix/postgres/env-postgres-psql matrix-postgres psql -h matrix-postgres -d synapse -AtF ' ' \
    -c "SELECT user_id, ip FROM user_ips WHERE last_seen > (extract(epoch FROM now()) - 7 * 86400) * 1000 GROUP BY 1, 2 ORDER BY max(last_seen) DESC LIMIT 20000" 2>/dev/null
fi`
	pre := "IZ_CUR=" + shellQuote(cursor) + " IZ_IPS=" + map[bool]string{true: "1", false: "0"}[ips] + "\nexport IZ_CUR IZ_IPS\n"
	cmd := targetCmd(ctx, t, asRoot("sh -c "+shellQuote(pre+script)))
	cmd.Stdin = strings.NewReader(t.BecomePass + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s", lastLine(stderr.String(), err))
	}
	return parseTraffic(out), nil
}

func parseTraffic(out []byte) *TrafficRead {
	r := &TrafficRead{}
	var nginx []Hit
	inIPs := false
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "-- cursor: "):
			r.Cursor = strings.TrimPrefix(line, "-- cursor: ")
			continue
		case line == "== ips":
			inIPs, r.Seen = true, []UserIP{}
			continue
		case inIPs:
			user, ip, ok := strings.Cut(line, " ")
			if a, err := netip.ParseAddr(ip); ok && err == nil {
				r.Seen = append(r.Seen, UserIP{user, a.Unmap()})
			}
			continue
		}
		// 1765533600.123456 host matrix-synapse[123]: message
		stamp, rest, _ := strings.Cut(line, " ")
		secs, err := strconv.ParseFloat(stamp, 64)
		if err != nil {
			continue
		}
		at := time.Unix(0, int64(secs*1e9))
		_, msg, ok := strings.Cut(rest, ": ")
		if !ok {
			continue
		}
		if m := synapseHit.FindStringSubmatch(msg); m != nil {
			r.Exact = true
			who, _, _ := strings.Cut(m[2], " ") // "@puppet:x via @bot:x"
			if who == "None" || who == "" {
				continue
			}
			ip, _ := netip.ParseAddr(m[1])
			r.Hits = append(r.Hits, Hit{At: at, IP: ip.Unmap(), Who: who, Fed: !strings.HasPrefix(who, "@")})
			continue
		}
		if m := nginxHit.FindStringSubmatch(msg); m != nil {
			addr := m[1]
			if first, _, _ := strings.Cut(m[3], ","); first != "-" && first != "" {
				addr = strings.TrimSpace(first) // the client, as Traefik forwards it
			}
			ip, err := netip.ParseAddr(addr)
			if err != nil {
				continue
			}
			path := m[2]
			fed := strings.HasPrefix(path, "/_matrix/federation/") || strings.HasPrefix(path, "/_matrix/key/")
			if !fed && !strings.HasPrefix(path, "/_matrix/client/") && !strings.HasPrefix(path, "/_matrix/media/") {
				continue // health checks, well-known, the admin API
			}
			nginx = append(nginx, Hit{At: at, IP: ip.Unmap(), Fed: fed})
		}
	}
	if !r.Exact { // with both, nginx's lines are the same requests again
		r.Hits = nginx
	}
	return r
}

// ReplayBucket is how much of the day a replay's step is.
const ReplayBucket = 10 * time.Minute

// historyScript adds up the last day's requests on the server, per 10
// minutes and sender, by the rules parseTraffic follows: a day of log is
// too much to send. Lines are "bucket fed address who count".
const historyScript = `import re, subprocess
ex_re = re.compile(r"synapse\.access\.http\.\d+ - \d+ - INFO - \S+ - (\S+) - \d+ - \{([^}]*)\} Processed request")
ng_re = re.compile(r'^(\S+) - \S+ \[[^\]]*\] "\S+ (\S+)[^"]*" \d+ \d+ "[^"]*" "[^"]*" "([^"]*)"')
j = subprocess.Popen(["journalctl", "-q", "-u", "matrix-synapse*", "-o", "short-unix", "--since=-24h"], stdout=subprocess.PIPE, text=True, errors="replace")
ex, ng = {}, {}
for line in j.stdout:
    stamp, _, rest = line.partition(" ")
    try:
        b = int(float(stamp)) // 600 * 600
    except ValueError:
        continue
    msg = rest.partition(": ")[2]
    m = ex_re.search(msg)
    if m:
        who = m.group(2).split(" ")[0]
        if who and who != "None":
            k = (b, int(not who.startswith("@")), m.group(1), who)
            ex[k] = ex.get(k, 0) + 1
        continue
    m = ng_re.search(msg)
    if m:
        a = m.group(3).split(",")[0].strip()
        p = m.group(2)
        fed = p.startswith("/_matrix/federation/") or p.startswith("/_matrix/key/")
        if fed or p.startswith("/_matrix/client/") or p.startswith("/_matrix/media/"):
            k = (b, int(fed), a if a not in ("", "-") else m.group(1), "-")
            ng[k] = ng.get(k, 0) + 1
if ex:
    print("== exact")
for (b, f, ip, who), n in (ex or ng).items():
    print(b, f, ip, who, n)
`

// ReadTrafficHistory reads the last day's requests, added up per
// ReplayBucket and sender: each Hit's At is its bucket's start.
func ReadTrafficHistory(ctx context.Context, t config.Target) (*TrafficRead, error) {
	cmd := targetCmd(ctx, t, asRoot("python3 -c "+shellQuote(historyScript)))
	cmd.Stdin = strings.NewReader(t.BecomePass + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s", lastLine(stderr.String(), err))
	}
	return parseHistory(out), nil
}

func parseHistory(out []byte) *TrafficRead {
	r := &TrafficRead{}
	for line := range strings.Lines(string(out)) {
		f := strings.Fields(line)
		if len(f) == 2 && f[1] == "exact" {
			r.Exact = true
		}
		if len(f) != 5 {
			continue
		}
		at, err1 := strconv.ParseInt(f[0], 10, 64)
		n, err2 := strconv.Atoi(f[4])
		ip, err3 := netip.ParseAddr(f[2])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		who := f[3]
		if who == "-" {
			who = ""
		}
		r.Hits = append(r.Hits, Hit{At: time.Unix(at, 0), IP: ip.Unmap(), Who: who, Fed: f[1] == "1", N: n})
	}
	slices.SortFunc(r.Hits, func(a, b Hit) int { return a.At.Compare(b.At) })
	return r
}

// SelfAddrs is where the target is: its address, or its name's.
func SelfAddrs(ctx context.Context, t config.Target, names ...string) []netip.Addr {
	if t.Mode == "ssh" {
		names = append(names, t.Host)
	}
	var out []netip.Addr
	for _, n := range names {
		if len(out) > 0 {
			break
		}
		if a, err := netip.ParseAddr(n); err == nil {
			out = append(out, a)
			continue
		}
		ips, _ := net.DefaultResolver.LookupNetIP(ctx, "ip", n)
		out = append(out, ips...)
	}
	return out
}

// punchScript counts the last week's requests per hour, by
// historyScript's rules. Lines are "hour count".
// shortcut: a week of journal is read each time, a minute or so on a busy
// server; keep running counts on the server if that gets too slow.
const punchScript = `import re, subprocess
ex_re = re.compile(r"synapse\.access\.http\.\d+ - \d+ - INFO - \S+ - (\S+) - \d+ - \{([^}]*)\} Processed request")
ng_re = re.compile(r'^(\S+) - \S+ \[[^\]]*\] "\S+ (\S+)[^"]*" \d+ \d+ "[^"]*" "[^"]*" "([^"]*)"')
j = subprocess.Popen(["journalctl", "-q", "-u", "matrix-synapse*", "-o", "short-unix", "--since=-7d"], stdout=subprocess.PIPE, text=True, errors="replace")
ex, ng = {}, {}
for line in j.stdout:
    stamp, _, rest = line.partition(" ")
    try:
        h = int(float(stamp)) // 3600 * 3600
    except ValueError:
        continue
    msg = rest.partition(": ")[2]
    m = ex_re.search(msg)
    if m:
        who = m.group(2).split(" ")[0]
        if who and who != "None":
            ex[h] = ex.get(h, 0) + 1
        continue
    m = ng_re.search(msg)
    if m:
        p = m.group(2)
        if p.startswith("/_matrix/"):
            ng[h] = ng.get(h, 0) + 1
for h, n in sorted((ex or ng).items()):
    print(h, n)
`

// ReadPunchcard counts the last week's requests to the homeserver per
// hour, from its logs: the hours' starts and counts.
func ReadPunchcard(ctx context.Context, t config.Target) (map[time.Time]int, error) {
	cmd := targetCmd(ctx, t, asRoot("python3 -c "+shellQuote(punchScript)))
	cmd.Stdin = strings.NewReader(t.BecomePass + "\n")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s", lastLine(stderr.String(), err))
	}
	return parsePunchcard(out), nil
}

func parsePunchcard(out []byte) map[time.Time]int {
	hours := map[time.Time]int{}
	for line := range strings.Lines(string(out)) {
		var at int64
		var n int
		if _, err := fmt.Sscan(line, &at, &n); err == nil {
			hours[time.Unix(at, 0)] = n
		}
	}
	return hours
}
