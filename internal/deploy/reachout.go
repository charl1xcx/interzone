package deploy

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"interzone/internal/config"
)

// What the server reaches: the sites and services a deploy and the
// homeserver need, and baselines inside and outside Iran, checked from
// the server itself.

// ReachTarget is something to reach: an https:// URL (any HTTP answer
// counts) or tcp://host:port.
type ReachTarget struct {
	Name, Group, URL string
}

// ReachResult is how reaching one went.
type ReachResult struct {
	Name string
	OK   bool
	Ms   int    // how long it took
	Err  string // why not, when not
}

// The groups, in the order shown.
const (
	ReachIran     = "Iran"
	ReachWorld    = "world"
	ReachInstalls = "installs"
	ReachMatrix   = "Matrix"
)

// ReachTargets are what's checked, with peers (server names) the
// federated servers to check too.
func ReachTargets(peers []string) []ReachTarget {
	ts := []ReachTarget{
		{"Aparat", ReachIran, "https://www.aparat.com/"},
		{"Digikala", ReachIran, "https://www.digikala.com/"},
		{"Google", ReachWorld, "https://www.google.com/generate_204"},
		{"Cloudflare", ReachWorld, "https://1.1.1.1/"},
		{"Docker Hub", ReachInstalls, "https://registry-1.docker.io/v2/"},
		{"GitHub", ReachInstalls, "https://github.com/"},
		{"interzone mirror", ReachInstalls, config.SelfHostedMirror + "/"},
		{"IPFS swarm", ReachInstalls, "tcp://infamous.g0th.ir:4001"},
		{"matrix.org", ReachMatrix, "https://matrix-federation.matrix.org/_matrix/federation/v1/version"},
	}
	for _, p := range peers {
		ts = append(ts, ReachTarget{p, ReachMatrix, "https://" + p + "/.well-known/matrix/server"})
	}
	return ts
}

const reachScript = `import json, os, socket, ssl, time, urllib.request, urllib.error
from concurrent.futures import ThreadPoolExecutor
def one(t):
    name, url = t
    start = time.time()
    try:
        if url.startswith("tcp://"):
            host, port = url[6:].rsplit(":", 1)
            socket.create_connection((host, int(port)), timeout=8).close()
        else:
            try:
                urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "interzone"}), timeout=8).close()
            except urllib.error.HTTPError:
                pass  # it answered
        return [name, True, int((time.time() - start) * 1000), ""]
    except Exception as e:
        return [name, False, int((time.time() - start) * 1000), str(getattr(e, "reason", e))[:120]]
with ThreadPoolExecutor(12) as pool:
    print(json.dumps(list(pool.map(one, json.loads(os.environ["IZ_REACH"])))))
`

// CheckReach tries each target from the server, all at once.
func CheckReach(ctx context.Context, t config.Target, targets []ReachTarget) ([]ReachResult, error) {
	var pairs [][2]string
	for _, r := range targets {
		pairs = append(pairs, [2]string{r.Name, r.URL})
	}
	j, _ := json.Marshal(pairs)
	cmd := targetCmd(ctx, t, "IZ_REACH="+shellQuote(string(j))+" python3 -c "+shellQuote(reachScript))
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("%s", lastLine(stderr.String(), err))
	}
	return parseReach(out)
}

func parseReach(out []byte) ([]ReachResult, error) {
	var rows [][4]any
	if err := json.Unmarshal(bytes.TrimSpace(out), &rows); err != nil {
		return nil, fmt.Errorf("unexpected answer: %.200s", strings.TrimSpace(string(out)))
	}
	var rs []ReachResult
	for _, r := range rows {
		name, _ := r[0].(string)
		ok, _ := r[1].(bool)
		ms, _ := r[2].(float64)
		e, _ := r[3].(string)
		rs = append(rs, ReachResult{Printable(name), ok, int(ms), Printable(e)})
	}
	return rs, nil
}
