package deploy

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"interzone/internal/config"
)

// ── Censorship, as OONI's volunteers measure it ────────────────────
//
// OONI Probe users around the world test whether websites load from their
// network and publish every result. Their API tells, for each of the
// server's hostnames, how often it was tested in the last 30 days from
// each country and how often the test found it blocked (an "anomaly", or
// "confirmed" when a known block page answered). Only the hostname is
// sent to OONI.

// ooniAPI is OONI's aggregation endpoint; tests point it elsewhere.
var ooniAPI = "https://api.ooni.io/api/v1/aggregation"

type ooniRow struct {
	CC        string `json:"probe_cc"`
	Day       string `json:"measurement_start_day"`
	Anomaly   int    `json:"anomaly_count"`
	Confirmed int    `json:"confirmed_count"`
	Count     int    `json:"measurement_count"`
}

// blocked says whether most of the row's tests found the host blocked.
// Fewer than 3 tests say too little.
func (r ooniRow) blocked() bool { return r.Count >= 3 && 2*(r.Anomaly+r.Confirmed) >= r.Count }

func ooniQuery(ctx context.Context, q url.Values) ([]ooniRow, error) {
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second) // OONI takes a few seconds a query
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, "GET", ooniAPI+"?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, fmt.Errorf("OONI answered %s", resp.Status)
	}
	var out struct{ Result []ooniRow }
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Result, nil
}

// censorshipChecks asks OONI about the base domain and the hostname apps
// use: blocked anywhere is a warning, a confirmed block page a failure.
func censorshipChecks(ctx context.Context, c *config.Config) []Finding {
	since := time.Now().AddDate(0, 0, -30).Format("2006-01-02")
	var out []Finding
	for _, host := range slices.Compact([]string{c.Domain, c.ClientHost()}) {
		f := Finding{Group: "Censorship", Name: host}
		// One row a country a day: the days tell when blocking began.
		rows, err := ooniQuery(ctx, url.Values{"domain": {host}, "since": {since}, "axis_x": {"measurement_start_day"}, "axis_y": {"probe_cc"}})
		if err != nil {
			f.Level, f.Detail = Warn, "couldn't ask OONI: "+netReason(err)
			out = append(out, f)
			continue
		}
		sum, first := map[string]ooniRow{}, map[string]string{}
		for _, r := range rows {
			t := sum[r.CC]
			t.CC, t.Anomaly, t.Confirmed, t.Count = r.CC, t.Anomaly+r.Anomaly, t.Confirmed+r.Confirmed, t.Count+r.Count
			sum[r.CC] = t
			if day := r.Day[:min(10, len(r.Day))]; r.blocked() && (first[r.CC] == "" || day < first[r.CC]) {
				first[r.CC] = day
			}
		}
		total := 0
		var where []string
		for _, cc := range slices.Sorted(maps.Keys(sum)) {
			r := sum[cc]
			total += r.Count
			if !r.blocked() {
				continue
			}
			f.Level = max(f.Level, Warn)
			s := fmt.Sprintf("%s: %d of %d tests blocked", cc, r.Anomaly+r.Confirmed, r.Count)
			if r.Confirmed > 0 {
				f.Level = Fail
				s += fmt.Sprintf(" (%d by a block page)", r.Confirmed)
			}
			switch day := first[cc]; {
			case day == since:
				s += ", all 30 days"
			case day != "":
				s += ", since " + day
			}
			where = append(where, s)
		}
		switch {
		case len(where) > 0:
			f.Detail = "blocked in " + strings.Join(where, "; ") + ". Change the address in Manage to give apps a new one."
		case total == 0:
			f.Detail = "OONI has no tests of it from the last 30 days; anyone can add it with OONI Probe's website test"
		default:
			f.Detail = fmt.Sprintf("%d tests in %d countries over 30 days, no sign of blocking", total, len(sum))
		}
		out = append(out, f)
	}
	return out
}
